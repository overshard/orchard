package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"dns.bythewood.me/web"
)

func as(s *site, cookie, method, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.AddCookie(&http.Cookie{Name: web.SessionCookie, Value: cookie})
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	return w
}

func TestTokenNeedsARecentSignIn(t *testing.T) {
	s, d := testSite(t)
	page := "/devices/" + itoa(d.ID)
	_ = s.store.Seen(d.ID, time.Now(), "dot", "203.0.113.9")
	_ = s.reload()
	if w := as(s, "good", http.MethodGet, page); strings.Contains(w.Body.String(), d.Token) || !strings.Contains(w.Body.String(), page+"?setup=1") {
		t.Error("a device in use should link to its setup instead of leading with it")
	}
	if w := as(s, "good", http.MethodGet, page+"?setup=1"); !strings.Contains(w.Body.String(), d.Token) {
		t.Error("a recent sign in should see the token")
	}
	for _, who := range []string{"old", "agent"} {
		for _, path := range []string{page, page + "?setup=1", page + "/profile", "/devices", "/", "/log", "/api/report"} {
			w := as(s, who, http.MethodGet, path)
			if strings.Contains(w.Body.String(), d.Token) {
				t.Errorf("%s saw the token on %s", who, path)
			}
			if strings.HasSuffix(path, "/profile") {
				if w.Code == 200 {
					t.Errorf("%s got the profile", who)
				}
			} else if w.Code != 200 {
				t.Errorf("%s on %s: %d", who, path, w.Code)
			}
		}
	}
	if body := as(s, "old", http.MethodGet, page).Body.String(); !strings.Contains(body, "again=1&amp;next=https%3A%2F%2Fexample.com%2Fdevices%2F"+itoa(d.ID)+"%3Fsetup%3D1") {
		t.Error("signing in again should come back to the setup")
	}
	for _, path := range []string{"/devices", page + "/rotate"} {
		if w := as(s, "old", http.MethodPost, path); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "again=1") {
			t.Errorf("an old sign in posting to %s: %d", path, w.Code)
		}
	}
	if now, _ := s.store.Device(d.ID); now.Token != d.Token {
		t.Error("an old sign in rotated the token")
	}
	if ds, _ := s.store.Devices(); len(ds) != 1 {
		t.Error("an old sign in added a device")
	}
}

func TestEveryPageShowsItsToast(t *testing.T) {
	s, d := testSite(t)
	for _, path := range []string{"/", "/log", "/lists", "/devices", "/devices/" + itoa(d.ID), "/check"} {
		if body := as(s, "good", http.MethodGet, path+"?toast=Allowed+x").Body.String(); !strings.Contains(body, "<span data-toast hidden>Allowed x</span>") {
			t.Errorf("%s drops its toast", path)
		}
	}
}
