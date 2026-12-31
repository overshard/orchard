package main

import (
	"net/http"
	"net/url"

	"dns.bythewood.me/web"
)

// noReply throws an answer away, for asking RequireSudo without letting it write.
type noReply struct{ h http.Header }

func (n noReply) Header() http.Header         { return n.h }
func (n noReply) Write(b []byte) (int, error) { return len(b), nil }
func (n noReply) WriteHeader(int)             {}

// recent says whether this browser signed in lately. A token is a way in for
// as long as it lives, so it's only shown then, and never to a connector.
func (s *site) recent(r *http.Request) bool {
	ok := false
	s.auth.RequireSudo(func(http.ResponseWriter, *http.Request) { ok = true })(noReply{http.Header{}}, r)
	return ok
}

// againURL has a live session sign in once more and come back to path. Without
// again=1 auth sends a live session straight back here.
func againURL(path string) string {
	return web.LogoutURL() + "login?again=1&next=" + url.QueryEscape(baseURL+path)
}

// requireRecent sends a session that's too old to sign in again and on to back.
func (s *site) requireRecent(back func(*http.Request) string, next http.HandlerFunc) http.HandlerFunc {
	return s.auth.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		if !s.recent(r) {
			http.Redirect(w, r, againURL(back(r)), http.StatusSeeOther)
			return
		}
		next(w, r)
	})
}
