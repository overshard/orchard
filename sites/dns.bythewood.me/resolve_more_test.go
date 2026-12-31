package main

import (
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
)

func TestBlockedHTTPSHasSOA(t *testing.T) {
	req := new(dns.Msg)
	req.SetQuestion("tracker.example.", dns.TypeHTTPS)
	m := blocked(req, "pro")
	if len(m.Answer) != 0 || len(m.Ns) != 1 {
		t.Fatalf("want NODATA with an SOA, got %v", m)
	}
	if soa := m.Ns[0].(*dns.SOA); soa.Minttl != blockTTL {
		t.Fatalf("minttl %d", soa.Minttl)
	}
}

func TestPadToBlock(t *testing.T) {
	req := new(dns.Msg)
	req.SetQuestion("example.com.", dns.TypeA)
	req.SetEdns0(1232, false)
	req.IsEdns0().Option = append(req.IsEdns0().Option, &dns.EDNS0_PADDING{})
	resp := blocked(req, "pro")
	pad(req, resp)
	out, err := resp.Pack()
	if err != nil {
		t.Fatal(err)
	}
	if len(out)%468 != 0 {
		t.Fatalf("padded to %d", len(out))
	}
	plain := new(dns.Msg)
	plain.SetQuestion("example.com.", dns.TypeA)
	r2 := blocked(plain, "pro")
	pad(plain, r2)
	if r2.IsEdns0() != nil {
		t.Fatal("padded a query that didn't ask")
	}
}

func TestDesignateNamesTheDevice(t *testing.T) {
	req := new(dns.Msg)
	req.SetQuestion(ddrName+".", dns.TypeSVCB)
	m := designate(req, &Device{Token: "abcdefghijklmnop"})
	if len(m.Answer) != 2 {
		t.Fatalf("got %v", m.Answer)
	}
	if got := m.Answer[0].(*dns.SVCB).Target; got != "abcdefghijklmnop."+dotZone+"." {
		t.Fatalf("dot target %s", got)
	}
}

func TestSafeBack(t *testing.T) {
	for in, want := range map[string]string{
		"/log?status=blocked": "/log?status=blocked",
		"//evil.com":          "/lists",
		"/\\evil.com":         "/lists",
		"https://evil.com":    "/lists",
		"log":                 "/lists",
	} {
		if got := safeBack(in, "/lists"); got != want {
			t.Errorf("safeBack(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDeviceRulesAndRewrites(t *testing.T) {
	s, d := testSite(t)
	other, _ := s.store.AddDevice("laptop", "computer")
	_ = s.store.PutRuleFor("tracker.example", "allow", "", 0, "")
	_ = s.store.PutRuleFor("tracker.example", "block", "", d.ID, "")
	_ = s.store.PutRuleFor("nas.home.example", "rewrite", "", 0, "192.168.1.20")
	_ = s.reload()
	if v := s.res.decide(s.res.device(d.Token), "tracker.example"); v.Status != "deny" {
		t.Errorf("the device's own block wins for it: %+v", v)
	}
	if v := s.res.decide(s.res.device(other.Token), "tracker.example"); v.Status != "allow" {
		t.Errorf("every device's allow holds for the rest: %+v", v)
	}
	req := new(dns.Msg)
	req.SetQuestion("nas.home.example.", dns.TypeA)
	m := s.res.Answer(s.res.device(d.Token), req, "dot", "")
	if len(m.Answer) != 1 || m.Answer[0].(*dns.A).A.String() != "192.168.1.20" {
		t.Errorf("rewrite answered %v", m.Answer)
	}
}

func TestSafeSearchOnlyWhenOn(t *testing.T) {
	s, d := testSite(t)
	if v := s.res.decide(d, "www.google.com"); v.Status == "rewrite" {
		t.Fatal("safe search is off by default")
	}
	_ = s.store.UpdateDevice(d.ID, d.Name, d.Kind, nil, true)
	_ = s.reload()
	if v := s.res.decide(s.res.device(d.Token), "www.google.com"); v.Status != "rewrite" || v.Target != "forcesafesearch.google.com" {
		t.Fatalf("got %+v", v)
	}
}

func TestNewNetsNeedASettledDevice(t *testing.T) {
	now := time.Now()
	ds := []*Device{{ID: 1}, {ID: 2}}
	all := []Net{
		{Device: 1, ASN: "64500", First: now.Add(-72 * time.Hour)},
		{Device: 1, ASN: "64501", First: now.Add(-time.Hour)},
		{Device: 2, ASN: "64502", First: now.Add(-time.Hour)},
	}
	got := newNets(all, ds, now)
	if len(got) != 1 || got[0].ASN != "64501" {
		t.Fatalf("got %+v", got)
	}
}

func TestDropPrivate(t *testing.T) {
	m := new(dns.Msg)
	for _, s := range []string{
		"evil.example. 60 IN A 192.168.1.1",
		"evil.example. 60 IN A 93.184.216.34",
		"evil.example. 60 IN A 100.64.0.9",
		"evil.example. 60 IN A 0.0.0.0",
		"evil.example. 60 IN AAAA fd00::1",
		"evil.example. 60 IN AAAA fc00::1",
		"evil.example. 60 IN AAAA ::1",
		"evil.example. 60 IN AAAA ::",
		"evil.example. 60 IN AAAA ::ffff:10.0.0.1",
		"evil.example. 60 IN AAAA 2606:4700::1",
	} {
		rr, err := dns.NewRR(s)
		if err != nil {
			t.Fatal(err)
		}
		m.Answer = append(m.Answer, rr)
	}
	dropPrivate(m)
	if len(m.Answer) != 2 {
		t.Fatalf("kept %v", m.Answer)
	}
}

func TestPausedDeviceLogsWouldBlock(t *testing.T) {
	s, d := testSite(t)
	if err := s.store.PauseDevice(d.ID, time.Now().Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	_ = s.reload()
	d = s.res.device(d.Token)
	if v := s.res.decide(d, "ads.example.net"); v.Status != "allow" || v.Reason != "pro while paused" {
		t.Fatalf("paused: %+v", v)
	}
	_ = s.store.PauseDevice(d.ID, time.Time{})
	_ = s.reload()
	if v := s.res.decide(s.res.device(d.Token), "ads.example.net"); v.Status != "block" {
		t.Fatalf("resumed: %+v", v)
	}
}

func TestRuleExpires(t *testing.T) {
	s, d := testSite(t)
	if err := s.store.PutRuleUntil("ads.example.net", "allow", "", 0, "", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = s.reload()
	if v := s.res.decide(d, "ads.example.net"); v.Status != "allow" {
		t.Fatalf("live allow: %+v", v)
	}
	_ = s.store.PutRuleUntil("ads.example.net", "allow", "", 0, "", time.Now().Add(-time.Second))
	_ = s.reload()
	if v := s.res.decide(d, "ads.example.net"); v.Status != "block" {
		t.Fatalf("expired allow still applies: %+v", v)
	}
	s.store.Sweep(time.Now())
	var n int
	_ = s.store.db.QueryRow(`SELECT COUNT(*) FROM rules`).Scan(&n)
	if n != 0 {
		t.Errorf("sweep left %d expired rules", n)
	}
}

// The two copies of the ranges have to agree, or a fallback lookup would let
// through what unbound drops.
func TestRebindNetsMatchUnbound(t *testing.T) {
	conf, err := os.ReadFile("unbound/unbound.conf")
	if err != nil {
		t.Fatal(err)
	}
	var want []netip.Prefix
	for _, line := range strings.Split(string(conf), "\n") {
		if n, ok := strings.CutPrefix(strings.TrimSpace(line), "private-address: "); ok {
			want = append(want, netip.MustParsePrefix(n))
		}
	}
	if !slices.Equal(rebindNets, want) {
		t.Fatalf("resolve.go has %v, unbound.conf has %v", rebindNets, want)
	}
}

func TestAllowCoversWhatANamePointsAt(t *testing.T) {
	s, d := testSite(t)
	ask := func() (*dns.Msg, Lookup) {
		var l Lookup
		req := query("cname.example.com", dns.TypeA)
		return s.res.answer(d, req, "cname.example.com", &l), l
	}
	if _, l := ask(); l.Status != "block" || l.Via != "t.tracker.example" {
		t.Fatalf("a listed CNAME target blocks: %+v", l)
	}
	if v, in := s.res.Explain("cname.example.com"); v.Status != "block" || v.Via != "t.tracker.example" || len(in) != 1 {
		t.Errorf("the check page should follow the CNAME: %+v %v", v, in)
	}

	_ = s.store.PutRuleFor("cname.example.com", "allow", "", 0, "")
	_ = s.reload()
	m, l := ask()
	if len(m.Answer) != 2 || l.Status != "allow" || l.Reason != "pro" {
		t.Errorf("my allow covers the target too: %+v %v", l, m.Answer)
	}
	if v, _ := s.res.Explain("cname.example.com"); v.Status == "block" {
		t.Errorf("the check page should see my allow: %+v", v)
	}

	_ = s.store.PutRuleFor("t.tracker.example", "block", "", 0, "")
	_ = s.reload()
	if _, l := ask(); l.Status != "deny" || l.Reason != "rule t.tracker.example" {
		t.Errorf("my own block on the target still holds: %+v", l)
	}
}

func TestMineFindsTheRuleBehindARow(t *testing.T) {
	s, d := testSite(t)
	_ = s.store.PutRuleFor("fine.example", "block", "keep me", 0, "")
	_ = s.store.PutRuleFor("tracker.example", "allow", "", d.ID, "")
	_ = s.reload()
	rs := s.res.rules.Load()
	for _, c := range []struct {
		l    Lookup
		want string
	}{
		{Lookup{Name: "a.fine.example", Status: "deny", Device: d.ID}, "fine.example"},
		{Lookup{Name: "shop.example", Via: "t.tracker.example", Status: "allow", Device: d.ID}, "tracker.example"},
		{Lookup{Name: "t.tracker.example", Status: "allow", Device: d.ID + 1}, ""},
		{Lookup{Name: "ads.example.net", Status: "block", Device: d.ID}, ""},
	} {
		if got := rs.mine(c.l); got.Domain != c.want {
			t.Errorf("%s %s: got %q, want %q", c.l.Name, c.l.Status, got.Domain, c.want)
		}
	}
}

func TestJustBlockedGroupsRepeats(t *testing.T) {
	s, d := testSite(t)
	now := time.Now()
	at := func(i int) time.Time { return now.Add(time.Duration(i-10) * time.Second) }
	_ = s.store.Insert([]Lookup{
		{At: at(1), Device: d.ID, Name: "ads.example.net", Status: "block", Reason: "pro"},
		{At: at(2), Device: d.ID, Name: "ads.example.net", Status: "block", Reason: "pro"},
		{At: at(3), Device: d.ID, Name: "mine.example", Status: "deny", Reason: "rule mine.example"},
		{At: at(4), Device: d.ID, Name: "t.tracker.example", Status: "block", Reason: "pro"},
		{At: at(5), Device: d.ID, Name: "ads.example.net", Status: "block", Reason: "tif"},
	})
	ls, err := s.store.Grouped(Filter{Status: "block", Since: now.Add(-time.Minute), Limit: 10})
	if err != nil || len(ls) != 2 {
		t.Fatalf("want two rows, got %d %v", len(ls), err)
	}
	if l := ls[0]; l.Name != "ads.example.net" || l.N != 3 || l.Reason != "tif" || !l.At.Equal(time.UnixMilli(at(5).UnixMilli())) {
		t.Errorf("a repeat should be one row, the newest: %+v", l)
	}
	if body := as(s, "good", "GET", "/").Body.String(); !strings.Contains(body, "1 more by my own rules") {
		t.Error("the overview should count what my own rules blocked")
	}
}
