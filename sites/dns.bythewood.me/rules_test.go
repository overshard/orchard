package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestCheckPageOwnsUpToMyAllow(t *testing.T) {
	s, _ := testSite(t)
	_ = s.store.PutRuleFor("cname.example.com", "allow", "", 0, "")
	_ = s.store.PutRuleFor("quiet.example", "allow", "", 0, "")
	_ = s.reload()
	for name, want := range map[string]string{
		"quiet.example":     "My rule allows <code>quiet.example</code>",
		"cname.example.com": "my rule for <code>cname.example.com</code> lets it by",
	} {
		body := as(s, "good", http.MethodGet, "/check?domain="+name).Body.String()
		if strings.Contains(body, "no rule of mine has it") || !strings.Contains(body, want) || !strings.Contains(body, "Remove my allow") {
			t.Errorf("%s: the page should name my allow", name)
		}
	}
}

func TestMineCoversAnsweredAndPausedRows(t *testing.T) {
	s, d := testSite(t)
	_ = s.store.PutRuleFor("example.org", "allow", "", 0, "")
	_ = s.store.PutRuleFor("a.example.org", "block", "", 0, "")
	_ = s.store.PutRuleFor("fine.example", "block", "keep me", 0, "")
	_ = s.reload()
	if v := s.res.decide(d, "a.example.org"); v.Status != "pass" {
		t.Fatalf("an allow on the parent should win, so a Block button there does nothing: %+v", v)
	}
	rs := s.res.rules.Load()
	if got := rs.mine(Lookup{Name: "b.example.org", Status: "pass", Device: d.ID}); got.Domain != "example.org" {
		t.Errorf("an answered name I allow should offer that rule, got %q", got.Domain)
	}
	if got := rs.mine(Lookup{Name: "fine.example", Status: "allow", Reason: "rule fine.example while paused", Device: d.ID}); got.Domain != "fine.example" || got.Action != "block" {
		t.Errorf("a paused block should offer that rule, got %+v", got)
	}
	if got := rs.mine(Lookup{Name: "ok.example.net", Status: "pass", Device: d.ID}); got.ID != 0 {
		t.Errorf("a name with no rule got %+v", got)
	}
}
