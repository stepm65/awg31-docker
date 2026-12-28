package policy

import (
	"context"
	"strings"
	"testing"
	"time"

	"awg31/internal/store"
)

func TestTickFollowsScheduleAndDeviceTerm(t *testing.T) {
	e, _, _, st := env(t, "PROXY 203.0.113.0/24\n", "direct")
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.Local)
	e.Now = func() time.Time { return now }
	fired := 0
	e.OnTime = func() { fired++ }
	_ = st.Update(func(s *store.State) error {
		s.Schedule = []store.Slot{{Days: "all", From: "09:00", To: "10:00", What: "all"}, {Days: "all", From: "10:00", To: "11:00", What: store.SlotPause}}
		s.Devices = []store.Device{{ID: "d1", Name: "TV", Addr: "192.168.1.10", Kind: "tv", Mode: store.DeviceVPN, Until: now.Add(30 * time.Minute)}}
		return nil
	})
	_ = e.Reload()
	if e.Tick() || len(e.DeviceAddrs()) != 1 {
		t.Fatal("до срока ничего не меняется")
	}
	plan := func() string {
		_ = e.Apply(context.Background())
		a, _, by := e.MatchDomain("site.example")
		on, _ := e.Paused()
		return string(a) + " " + by + map[bool]string{true: " paused"}[on]
	}
	now = now.Add(31 * time.Minute)
	if !e.Tick() || len(e.DeviceAddrs()) != 0 || st.Snapshot().Devices[0].Mode != "" || !st.Snapshot().Devices[0].Until.IsZero() {
		t.Fatalf("срок режима кончился: %+v", st.Snapshot().Devices)
	}
	if got := plan(); got != "DIRECT default" {
		t.Fatal(got)
	}
	now = time.Date(2026, 12, 28, 9, 0, 0, 0, time.Local)
	if !e.Tick() || e.Tick() || plan() != "PROXY default" {
		t.Fatal("по расписанию — весь трафик: " + plan())
	}
	now = now.Add(time.Hour)
	if !e.Tick() || plan() != "PROXY default paused" && plan() != "DIRECT default paused" {
		t.Fatal("по расписанию — пауза: " + plan())
	}
	if _, until := e.Paused(); until.Hour() != 11 {
		t.Fatal("конец паузы: ", until)
	}
	now = now.Add(time.Hour)
	if !e.Tick() || plan() != "DIRECT default" || fired != 4 {
		t.Fatal("после расписания: "+plan(), fired)
	}
	if st.Snapshot().Policy.Rules != "PROXY 203.0.113.0/24\n" {
		t.Fatal("расписание переписало правила")
	}
}

func TestHints(t *testing.T) {
	text := strings.Join([]string{
		"#@ Все сайты", "PROXY geosite:youtube", "PROXY domain:example.com", "", // 1
		"#@ Повтор", "PROXY full:youtu.be", "PROXY domain:shop.example.com", "", // 5
		"#@ Не дойдёт", "DIRECT domain:m.youtube.com", "", // 9
		"#@ Частично", "PROXY domain:example.com", "PROXY domain:other.example", "", // 12
		"#@ Без туннеля", "PROXY@old domain:forum.example", "", // 16
		"#@ Только ТВ", "DIRECT domain:example.com src=@tv", "", // 19
		"#@ Категория", "PROXY geosite:youtube", "", // 22
		"#@ Сети", "DIRECT 77.88.8.0/24", "", // 25
		"#@ Выключено", "#~ PROXY domain:example.com",
	}, "\n")
	e, _, _, _ := env(t, text, "direct")
	got := []string{}
	for _, h := range e.Hints(text, func(n string) bool { return n != "old" }) {
		got = append(got, h.Kind+" "+h.Name+" <- "+h.Other+" "+h.Target)
	}
	want := "dup Повтор <- Все сайты |dead Не дойдёт <- Все сайты |gone Без туннеля <-  old|dup Категория <- Все сайты "
	if s := strings.Join(got, "|"); s != want {
		t.Fatalf("\n%s\nвместо\n%s", s, want)
	}
	// домен с поддоменами не повторяет правило для одного имени
	if h := e.Hints("PROXY full:a.example\nPROXY domain:a.example\n", func(string) bool { return true }); len(h) != 0 {
		t.Fatalf("%+v", h)
	}
}
