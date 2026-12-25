package geo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Базы большие (до сотни мегабайт), а связь с их серверами бывает медленной и обрывается. Поэтому
// файл качается одним потоком, который сам переподключается: просит у сервера остаток (Range) и
// отдаёт разборщику байты дальше, как будто обрыва не было. Если напрямую не получается или идёт
// слишком медленно, следующая попытка идёт через поднятый туннель.

// Route — запасной путь скачивания: туннель Name и его dialer.
type Route struct {
	Name string
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// tuning — сроки скачивания (в тестах короче).
type tuning struct {
	idle     time.Duration   // столько без единого байта — соединение считается оборванным
	window   time.Duration   // за столько проверяется скорость
	slow     int64           // меньше стольких байт за window — пробуем другой путь
	waits    []time.Duration // паузы между попытками подряд без новых данных
	retries  []time.Duration // через сколько повторить скачивание, которое не удалось
	progress int64           // столько новых байт — счёт попыток начинается заново
}

var tune = tuning{idle: 30 * time.Second, window: 30 * time.Second, slow: 600 << 10, progress: 256 << 10,
	waits:   []time.Duration{time.Second, 2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second},
	retries: []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 30 * time.Minute}}

// errRestart — продолжить с места обрыва нельзя, файл надо качать сначала.
var errRestart = errors.New("связь оборвалась, а продолжить с этого места сервер не даёт")

// statusError — сервер ответил, но не файлом.
type statusError int

func (e statusError) Error() string { return fmt.Sprintf("ответ %d", int(e)) }

// download — чтение файла по сети с продолжением после обрыва.
type download struct {
	ctx    context.Context
	url    string
	direct *http.Client
	other  func() *http.Client // клиент через туннель; nil — туннеля нет
	via    bool                // сейчас идём через туннель
	pinned bool                // путь выбран по скорости: больше не меняем
	note   func(got, total int64)

	body   io.ReadCloser
	cancel context.CancelFunc
	timer  *time.Timer
	got    int64 // отдано разборщику
	total  int64 // полный размер; -1 — неизвестен
	etag   string
	first  error // последняя ошибка прямого пути: она понятнее ошибки туннеля
	failed error // отказ окончательный: bufio после ошибки читает ещё раз
	fails  int
	mark   int64 // got, с которого считаются неудачи подряд

	winAt  time.Time
	winGot int64

	gate   gate // очередь: качает один файл
	inside bool
	since  time.Time // когда подошла очередь
	lim    limiter
}

// enter и leave — занять и освободить очередь.
func (d *download) enter() error {
	if d.gate == nil || d.inside {
		return nil
	}
	if err := d.gate.enter(d.ctx); err != nil {
		return err
	}
	d.inside, d.since = true, time.Now()
	return nil
}

func (d *download) leave() {
	if d.inside {
		d.gate.leave()
		d.inside = false
	}
}

// yield отдаёт очередь другому файлу и возвращается, когда она снова подойдёт. Срок «нет данных»
// на это время останавливается: молчит не сервер, а мы.
func (d *download) yield(wait time.Duration) error {
	turn := d.gate != nil && time.Since(d.since) >= pacing.turn
	if wait <= 0 && !turn {
		return nil
	}
	d.timer.Stop()
	from := time.Now()
	if wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-d.ctx.Done():
			t.Stop()
			return d.ctx.Err()
		case <-t.C:
		}
	}
	if turn {
		d.leave()
		if err := d.enter(); err != nil {
			return err
		}
		if time.Since(from)-wait > 100*time.Millisecond { // ждали: за это время накопились данные
			d.lim = limiter{}
		}
	}
	d.winAt = d.winAt.Add(time.Since(from)) // паузы скорость сервера не портят
	d.timer.Reset(tune.idle)
	return nil
}

func (d *download) close() {
	if d.timer != nil {
		d.timer.Stop()
	}
	if d.cancel != nil {
		d.cancel()
	}
	if d.body != nil {
		_ = d.body.Close()
	}
	d.body, d.cancel, d.timer = nil, nil, nil
}

// connect открывает соединение с того места, до которого файл уже прочитан.
func (d *download) connect() error {
	d.close()
	d.leave() // пока сервер не ответил, очередь не занимаем: молчащий никого не держит
	client := d.direct
	if d.via {
		if client = d.other(); client == nil {
			d.via, client = false, d.direct
		}
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.cancel, d.timer = cancel, time.AfterFunc(tune.idle, cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.url, nil)
	if err != nil {
		return err
	}
	// Без сжатия: место обрыва считается в байтах самого файла.
	req.Header.Set("Accept-Encoding", "identity")
	if d.got > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(d.got, 10)+"-")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	d.body = resp.Body
	d.timer.Stop()
	if err := d.enter(); err != nil {
		return err
	}
	d.timer.Reset(tune.idle)
	d.lim = limiter{}
	etag := strings.TrimPrefix(resp.Header.Get("ETag"), "W/")
	switch {
	case d.got == 0 && resp.StatusCode == http.StatusOK:
		d.etag, d.total = etag, resp.ContentLength
	case d.got == 0:
		return statusError(resp.StatusCode)
	case resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		return errRestart
	case resp.StatusCode == http.StatusPartialContent:
		from, total := contentRange(resp.Header.Get("Content-Range"))
		if from != d.got || total != d.total || etag != d.etag {
			return errRestart // за это время файл на сервере сменился
		}
	case resp.StatusCode == http.StatusOK:
		// Сервер продолжать не умеет: тот же файл читаем с начала и пропускаем прочитанное.
		if d.etag == "" || etag != d.etag || resp.ContentLength != d.total {
			return errRestart
		}
		if err := d.skip(d.got); err != nil {
			return err
		}
	default:
		return statusError(resp.StatusCode)
	}
	d.timer.Reset(tune.idle)
	d.winAt, d.winGot = time.Now(), d.got
	d.note(d.got, d.total)
	return nil
}

func (d *download) skip(n int64) error {
	buf := make([]byte, 32<<10)
	for n > 0 {
		k, err := d.body.Read(buf[:min(n, int64(len(buf)))])
		n -= int64(k)
		if n > 0 && err != nil {
			return err
		}
		d.timer.Reset(tune.idle)
	}
	return nil
}

// contentRange разбирает «bytes 100-199/1000».
func contentRange(v string) (from, total int64) {
	r, size, ok := strings.Cut(strings.TrimPrefix(v, "bytes "), "/")
	a, _, ok2 := strings.Cut(r, "-")
	if !ok || !ok2 {
		return -1, -1
	}
	from, err1 := strconv.ParseInt(a, 10, 64)
	total, err2 := strconv.ParseInt(size, 10, 64)
	if err1 != nil || err2 != nil {
		return -1, -1
	}
	return from, total
}

// again решает, что делать после ошибки: пауза и другой путь (nil) или отказ.
func (d *download) again(err error) error {
	d.close()
	d.leave() // пока ждём повтора, пусть качают другие
	if e := d.ctx.Err(); e != nil {
		return err
	}
	if errors.Is(err, errRestart) || (isRefused(err) && !d.via) {
		return err
	}
	if !d.via {
		d.first = err
	}
	var st statusError
	if errors.As(err, &st) && !d.via { // сервер доступен: помочь может только другой путь
		if d.fails > 0 || d.other == nil || d.other() == nil {
			return err
		}
		d.via = true
		d.fails++
		return nil
	}
	if d.got-d.mark >= tune.progress {
		d.fails = 0
	}
	d.mark = d.got
	if d.fails >= len(tune.waits) {
		if d.first != nil {
			return d.first
		}
		return err
	}
	wait := time.NewTimer(tune.waits[d.fails])
	defer wait.Stop()
	d.fails++
	d.pinned = false
	d.via = !d.via && d.other != nil && d.other() != nil
	select {
	case <-d.ctx.Done():
		return err
	case <-wait.C:
		return nil
	}
}

func (d *download) Read(p []byte) (n int, err error) {
	if d.failed != nil {
		return 0, d.failed
	}
	if n, err = d.read(p); err != nil {
		d.failed = err
	}
	return n, err
}

func (d *download) read(p []byte) (int, error) {
	for {
		if d.body == nil {
			if err := d.connect(); err != nil {
				if err := d.again(err); err != nil {
					return 0, err
				}
				continue
			}
		}
		n, err := d.body.Read(p)
		d.got += int64(n)
		if n > 0 {
			d.timer.Reset(tune.idle)
			d.note(d.got, d.total)
			if err == nil && !d.pinned && time.Since(d.winAt) >= tune.window {
				slow := d.got-d.winGot < tune.slow
				d.winAt, d.winGot = time.Now(), d.got
				if slow && !d.via && d.other != nil && d.other() != nil {
					d.via, d.pinned = true, true
					d.close() // следующий Read продолжит через туннель
				}
			}
			if err == nil && d.body != nil {
				if werr := d.yield(d.lim.took(n, time.Now())); werr != nil {
					err = werr
					d.close()
				}
			}
			return n, nil // ошибка, если была, вернётся следующим чтением
		}
		if err == nil {
			continue
		}
		if err == io.EOF && (d.total < 0 || d.got >= d.total) {
			return 0, io.EOF
		}
		if d.total < 0 || d.etag == "" {
			err = errRestart
		}
		if err := d.again(err); err != nil {
			return 0, err
		}
	}
}

// explain превращает сетевую ошибку в понятную строку: что случилось и на каком месте.
func (d *download) explain(err error) error {
	var st statusError
	var dns *net.DNSError
	var ue *url.Error
	var op *net.OpError
	host := ""
	if u, e := url.Parse(d.url); e == nil {
		host = u.Hostname()
	}
	switch {
	case errors.As(err, &st), errors.Is(err, errRestart):
		return err
	case isRefused(err):
		if errors.As(err, &ue) {
			return ue.Err
		}
		return err
	case d.got > 0 && d.total > 0:
		return fmt.Errorf("связь оборвалась на %d из %d МБ", d.got>>20, (d.total+1<<19)>>20)
	case errors.As(err, &dns):
		return fmt.Errorf("DNS не ответил, где находится %s", dns.Name)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("сервер %s не отвечает", host)
	case errors.As(err, &op), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("нет связи с сервером %s", host)
	case errors.As(err, &ue):
		return ue.Err // без полной ссылки
	}
	return err
}
