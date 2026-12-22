package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"browser.bythewood.me/web"
)

// stand starts a fake KasmVNC and a fake auth that answers with method for
// the cookie "good", and returns the site in front of them.
func stand(t *testing.T, method string) *site {
	t.Helper()
	vnc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("the session cookie reached KasmVNC")
		}
		_, _ = w.Write([]byte("viewer"))
	}))
	t.Cleanup(vnc.Close)
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(web.SessionCookie)
		if err != nil || c.Value != "good" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"ok":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"method":"` + method + `"}`))
	}))
	t.Cleanup(auth.Close)
	s, err := newSite(vnc.URL, auth.URL)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func get(s *site, path, cookie string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: web.SessionCookie, Value: cookie})
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	return w
}

func TestSignedOutGoesToLogin(t *testing.T) {
	w := get(stand(t, "code"), "/", "")
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "https://auth.bythewood.me/login") {
		t.Fatalf("got %d to %q", w.Code, w.Header().Get("Location"))
	}
}

func TestSignedInReachesViewer(t *testing.T) {
	w := get(stand(t, "code"), "/vnc.html", "good")
	if w.Code != http.StatusOK || w.Body.String() != "viewer" {
		t.Fatalf("got %d %q", w.Code, w.Body.String())
	}
}

func TestConnectorIsRefused(t *testing.T) {
	if w := get(stand(t, "connector"), "/", "good"); w.Code != http.StatusSeeOther {
		t.Fatalf("a connector's session got %d", w.Code)
	}
}

func TestSignedOutWebsocketGetsNoRedirect(t *testing.T) {
	w := get(stand(t, "code"), "/websockify", "", "Upgrade", "websocket")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", w.Code)
	}
}

func TestOtherOriginIsRefused(t *testing.T) {
	s := stand(t, "code")
	if w := get(s, "/websockify", "good", "Origin", "https://evil.example"); w.Code != http.StatusForbidden {
		t.Fatalf("another origin got %d", w.Code)
	}
	if w := get(s, "/websockify", "good", "Origin", baseURL); w.Code != http.StatusOK {
		t.Fatalf("its own origin got %d", w.Code)
	}
}

func TestHealthzNeedsNoSession(t *testing.T) {
	if w := get(stand(t, "code"), "/healthz", ""); w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
}

func TestPhoneGetsTheKeyboardButton(t *testing.T) {
	s := stand(t, "code")
	phone := "Mozilla/5.0 (Android 15; Mobile; rv:162.0) Gecko/162.0 Firefox/162.0"
	w := get(s, "/", "good", "User-Agent", phone)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/?virtual_keyboard_visible=true" {
		t.Fatalf("a phone got %d to %q", w.Code, w.Header().Get("Location"))
	}
	if w := get(s, "/?virtual_keyboard_visible=true", "good", "User-Agent", phone); w.Code != http.StatusOK {
		t.Fatalf("a phone with the setting got %d", w.Code)
	}
	if w := get(s, "/", "good", "User-Agent", "Mozilla/5.0 (Windows NT 10.0) Firefox/162.0"); w.Code != http.StatusOK {
		t.Fatalf("a desktop got %d", w.Code)
	}
}
