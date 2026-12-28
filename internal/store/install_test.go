package store

import "testing"

func TestInstallList(t *testing.T) {
	link := func(list string) State { return State{Router: &Router{Mode: RouterAddressList, AddressList: list}} }

	if got := (State{InstallList: "vpn-sites"}).RouterSettings().AddressList; got != "vpn-sites" {
		t.Fatalf("новая установка: %q", got)
	}
	// обновление с версии, которая имя не знала
	s := link("awg31")
	if old := s.SetInstallList("vpn-sites"); old != "awg31" || s.Router.AddressList != "vpn-sites" {
		t.Fatalf("%q %q", old, s.Router.AddressList)
	}
	// тот же ответ меню при следующем запуске ничего не меняет, даже если человек вписал другое
	s.Router.AddressList = "awg31"
	if old := s.SetInstallList("vpn-sites"); old != "" || s.Router.AddressList != "awg31" {
		t.Fatalf("%q %q", old, s.Router.AddressList)
	}
	// вписанное руками остаётся и при смене имени в меню
	s = link("mine")
	if old := s.SetInstallList("vpn-sites"); old != "" || s.Router.AddressList != "mine" {
		t.Fatalf("%q %q", old, s.Router.AddressList)
	}
	// обратно к обычному имени
	s = link("vpn-sites")
	s.InstallList = "vpn-sites"
	if old := s.SetInstallList("awg31"); old != "vpn-sites" || s.Router.AddressList != "awg31" || s.InstallList != "" {
		t.Fatalf("%q %+v", old, s)
	}
	// копия с роутера, где имена обычные, на роутер со своими; и наоборот
	c := link("awg31")
	c.AdoptInstall(State{InstallList: "vpn-sites"})
	d := link("vpn-sites")
	d.InstallList = "vpn-sites"
	d.AdoptInstall(State{})
	if c.Router.AddressList != "vpn-sites" || c.InstallList != "vpn-sites" || d.Router.AddressList != "awg31" || d.InstallList != "" {
		t.Fatalf("%+v %+v", c, d)
	}
}
