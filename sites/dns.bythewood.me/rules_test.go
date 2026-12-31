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
