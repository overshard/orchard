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

// againURL is the shared sign in again link, coming back to path in place of
// the page asked for.
func againURL(r *http.Request, path string) string {
	back := r.WithContext(r.Context())
	if u, err := url.Parse(path); err == nil {
		back.URL = u
	}
	return web.AgainURL(back)
}
