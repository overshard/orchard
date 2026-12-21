package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"browser.bythewood.me/web"
)

// signin asks auth about the session on a request. web.Authenticator lets a
// connector's session read, and reading here is driving a signed in browser,
// so this page asks for itself and only takes a person's session.
type signin struct {
	client *http.Client
	verify string
}

func newSignin(verify string) *signin {
	return &signin{
		client: &http.Client{
			Timeout: 3 * time.Second,
			// The answer is the status code, and a redirect isn't one.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		verify: verify,
	}
}

// person reports whether the request carries a live session that a person
// opened. Every failure is a no, auth being unreachable included.
func (s *signin) person(r *http.Request) bool {
	c, err := r.Cookie(web.SessionCookie)
	if err != nil || c.Value == "" {
		return false
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, s.verify, nil)
	if err != nil {
		return false
	}
	req.AddCookie(&http.Cookie{Name: web.SessionCookie, Value: c.Value})
	resp, err := s.client.Do(req)
	if err != nil {
		if r.Context().Err() == nil {
			slog.Error("verifying a session failed",
				slog.String("component", "auth"), slog.Any("err", err))
		}
		return false
	}
	defer resp.Body.Close()

	var body struct {
		OK     bool   `json:"ok"`
		Method string `json:"method"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body); err != nil {
		return false
	}
	return resp.StatusCode == http.StatusOK && body.OK && body.Method != "connector"
}
