package main

import (
	"net"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/miekg/dns"
)

type wgFake struct {
	dns.ResponseWriter
	from net.Addr
	got  *dns.Msg
}

func (w *wgFake) RemoteAddr() net.Addr      { return w.from }
func (w *wgFake) WriteMsg(m *dns.Msg) error { w.got = m; return nil }
func udpFrom(ip string) net.Addr            { return &net.UDPAddr{IP: net.ParseIP(ip), Port: 5000} }
func wgAsk(f *wgFront, ip string, q *dns.Msg) *dns.Msg {
	w := &wgFake{from: udpFrom(ip)}
	f.ServeDNS(w, q)
	return w.got
}

func TestWgFront(t *testing.T) {
	old := bridgeKey
	bridgeKey = "front-key"
	t.Cleanup(func() { bridgeKey = old })
	s, d := testSite(t)
	app := httptest.NewServer(s.handler())
	defer app.Close()
	f := newWgFront(app.URL)

	if m := wgAsk(f, "10.77.0.7", query("ok.example.org", dns.TypeA)); m == nil || m.Rcode != dns.RcodeRefused {
		t.Fatalf("an address no device has should be refused: %v", m)
	}
	if err := s.store.SetWgIP(d.ID, "10.77.0.7"); err != nil {
		t.Fatal(err)
	}
	_ = s.reload()
	m := wgAsk(f, "10.77.0.7", query("ads.example.net", dns.TypeA))
	if m == nil || len(m.Answer) != 1 || m.Answer[0].(*dns.A).A.String() != "0.0.0.0" {
		t.Errorf("blocked over wg0: %v", m)
	}
	if m := wgAsk(f, "10.77.0.7", query("ok.example.org", dns.TypeA)); m == nil || m.Rcode != dns.RcodeSuccess || len(m.Answer) == 0 {
		t.Errorf("passed over wg0: %v", m)
	}
	if m := wgAsk(f, "10.77.0.8", query("ok.example.org", dns.TypeA)); m == nil || m.Rcode != dns.RcodeRefused {
		t.Errorf("another address: %v", m)
	}
	for _, ip := range []string{"172.18.0.5", "192.168.7.50", "1.2.3.4"} {
		if m := wgAsk(f, ip, query("ok.example.org", dns.TypeA)); m != nil {
			t.Errorf("%s isn't on wg0 and got an answer: %v", ip, m)
		}
	}
	if m := wgAsk(f, "10.77.0.7", query(ddrName, dns.TypeSVCB)); m == nil || len(m.Answer) != 0 {
		t.Errorf("wg0 shouldn't send a device to DoT or DoH: %v", m)
	}
	app.Close()
	start := time.Now()
	if m := wgAsk(f, "10.77.0.7", query("ok.example.org", dns.TypeA)); m == nil || m.Rcode != dns.RcodeServerFailure || time.Since(start) > 3*time.Second {
		t.Errorf("with the app down: %v after %s", m, time.Since(start))
	}
}

func TestWgNeverByEmptyAddress(t *testing.T) {
	s, _ := testSite(t)
	if s.res.onWg("") != nil {
		t.Error("a device with no wg0 address was found by an empty one")
	}
}

func TestWgAddr(t *testing.T) {
	for in, want := range map[string]bool{"": true, "10.77.0.7": true, "10.77.0.1": false, "10.77.0.0": false, "10.78.0.7": false, "192.168.7.50": false, "x": false, "10.77.0.7/32": false} {
		if _, ok := wgAddr(in); ok != want {
			t.Errorf("wgAddr(%q) = %v", in, ok)
		}
	}
	if !wgNet.Contains(netip.MustParseAddr("10.77.0.254")) {
		t.Error("wgNet")
	}
}

func TestUDPSize(t *testing.T) {
	q := new(dns.Msg).SetQuestion("a.example.", dns.TypeA)
	if got := udpSize(q); got != 512 {
		t.Errorf("no EDNS: %d", got)
	}
	q.SetEdns0(4096, false)
	if got := udpSize(q); got != wgUDP {
		t.Errorf("large EDNS: %d", got)
	}
}
