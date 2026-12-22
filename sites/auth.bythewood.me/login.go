package main

import (
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"auth.bythewood.me/suite"
)

// defaultNext is where a login with nowhere particular to go ends up.
const defaultNext = "/account"

// safeNext keeps the post-login redirect on a relative path or an https
// bythewood.me host. "//x" is protocol-relative, some browsers follow "/\x"
// off-site, and browsers strip tabs and newlines so "/\t/x" arrives as "//x".
func safeNext(next string) string {
	if next == "" || strings.ContainsFunc(next, func(r rune) bool {
		return r < 0x20 || r == 0x7f || r == '\\'
	}) {
		return defaultNext
	}
	if strings.HasPrefix(next, "/") {
		if strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
			return defaultNext
		}
		return next
	}

	u, err := url.Parse(next)
	if err != nil || u.Scheme != "https" {
		return defaultNext
	}
	host := u.Hostname()
	if host == "bythewood.me" || strings.HasSuffix(host, ".bythewood.me") {
		return next
	}
	return defaultNext
}

// landing is the public page. It says what this is and nothing about who runs
// it that the repository does not already say.
func (s *site) landing(w http.ResponseWriter, r *http.Request) {
	if _, err := lookupSession(s.db, r); err == nil {
		http.Redirect(w, r, defaultNext, http.StatusSeeOther)
		return
	}
	data := s.page(r, "one sign in for every tool", "One account for every tool, with a six digit code pushed to your phone.")
	data.Footer = suite.Footer{Tool: "auth", About: "The front door to the other tools, one account and a code pushed to my phone.",
		Source: sourceURL, Author: authorName, Year: data.Year, Pages: []suite.Tab{{Name: "Home", Href: "/"}, {Name: "Sign in", Href: "/login"}}}
	s.renderer.Render(w, http.StatusOK, "home.html", data)
}

func (s *site) loginForm(w http.ResponseWriter, r *http.Request) {
	// again=1 is requireSudo asking a live session to sign in once more, which
	// would loop straight back to it without this.
	if _, err := lookupSession(s.db, r); err == nil && r.URL.Query().Get("again") == "" {
		http.Redirect(w, r, safeNext(r.URL.Query().Get("next")), http.StatusSeeOther)
		return
	}
	if cameFromOutside(r) {
		reloadLogin(w, r)
		return
	}
	data := s.page(r, "Sign in", "")
	data.Next = r.URL.Query().Get("next")
	s.renderer.Render(w, http.StatusOK, "login.html", data)
}

// cameFromOutside reports a login with no session cookie that another site or
// app opened, a tapped notification say. The browser holds a SameSite=Strict
// cookie back on those, so a missing one doesn't mean signed out yet.
func cameFromOutside(r *http.Request) bool {
	if _, err := r.Cookie(sessionCookie); err == nil || r.URL.Query().Has("hop") {
		return false
	}
	from := r.Header.Get("Sec-Fetch-Site")
	return from == "cross-site" || from == "none"
}

// reloadLogin loads the login again from a page of our own, which makes it a
// same-site request that carries the cookie. A redirect wouldn't, since it
// still counts as coming from the first site, and hop stops it going round.
func reloadLogin(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("hop", "1")
	to := html.EscapeString("/login?" + q.Encode())
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = fmt.Fprintf(w, `<!doctype html><html lang="en"><head><title>Sign in</title>`+
		`<meta name="color-scheme" content="dark"><meta http-equiv="refresh" content="0; url=%s"></head>`+
		`<body><a href="%s">Continue</a></body></html>`, to, to)
}

// loginSubmit takes the username and pushes a code. A wrong username isn't
// hidden since it's in this public repo, and the per account ceiling and the
// one outstanding code rule in otp.go bound the abuse.
func (s *site) loginSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	next := r.PostFormValue("next")

	user, err := loadUser(s.db)
	if err != nil {
		s.uninitialized(w, r)
		return
	}

	audit(s.db, r, evCodeRequested, "")

	supplied := strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
	if supplied != user.Username {
		time.Sleep(failedDelay)
		s.loginError(w, r, next, "No code could be sent for that name.", http.StatusUnauthorized)
		return
	}

	if !s.notifier.client.Configured() {
		s.loginError(w, r, next,
			"Codes cannot be delivered right now. Use a recovery code instead.", http.StatusServiceUnavailable)
		return
	}

	known := knownDevice(s.db, r)
	code, browser, err := startLogin(s.db, r, known)
	switch {
	case errors.Is(err, errOutstanding):
		// A code is already on its way, so send them to the form to type it
		// instead of publishing a second.
		s.codePage(w, r, next, "A code was already sent. Check your phone.", http.StatusOK)
		return
	case errors.Is(err, errLockedOut):
		s.loginError(w, r, next,
			"Too many wrong codes today. Use a recovery code.", http.StatusTooManyRequests)
		return
	case errors.Is(err, errCeiling):
		audit(s.db, r, evCeilingHit, "")
		s.loginError(w, r, next,
			"Too many codes have been sent in the last hour. Use a recovery code.", http.StatusTooManyRequests)
		return
	case err != nil:
		s.fail(w, r, "starting a login", err)
		return
	}

	if err := s.notifier.client.Publish(r.Context(), codeMessage(code, requestContext(r))); err != nil {
		s.fail(w, r, "publishing a login code", err)
		return
	}
	// Only after ntfy accepted it, so a failed publish does not spend one of
	// the hour's five.
	_ = recordSend(s.db, known)
	audit(s.db, r, evCodeSent, "")

	writePendingCookie(w, browser)
	s.codePage(w, r, next, "", http.StatusOK)
}

// codeSubmit checks the six digits against the outstanding row for this browser.
func (s *site) codeSubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	next := r.PostFormValue("next")

	code := strings.TrimSpace(r.PostFormValue("code"))
	known := knownDevice(s.db, r)
	err := finishLogin(s.db, r, code, known)
	switch {
	case errors.Is(err, errNoPending):
		audit(s.db, r, evCodeExpired, "")
		clearPendingCookie(w)
		s.loginError(w, r, next, "That code has expired. Start again.", http.StatusUnauthorized)
		return
	case errors.Is(err, errLockedOut):
		clearPendingCookie(w)
		s.loginError(w, r, next,
			"Too many wrong codes today. Use a recovery code.", http.StatusTooManyRequests)
		return
	case errors.Is(err, errBadCode):
		time.Sleep(failedDelay)
		audit(s.db, r, evCodeFailed, "")
		if n, _ := failuresInWindow(s.db, known); n == dailyFailures {
			s.notifier.background(lockoutMessage(requestContext(r)))
		}
		s.codePage(w, r, next, "That code is not right.", http.StatusUnauthorized)
		return
	case err != nil:
		s.fail(w, r, "checking a login code", err)
		return
	}

	clearPendingCookie(w)
	s.openSession(w, r, next, "a code", methodCode)
}

// recoveryForm and recoverySubmit are the break-glass, since ntfy is behind the
// same tunnel as the sites this gates and a bad tunnel would otherwise lock the
// operator out of logging and status right when they're needed.
func (s *site) recoveryForm(w http.ResponseWriter, r *http.Request) {
	data := s.page(r, "Recovery code", "")
	data.Next = r.URL.Query().Get("next")
	s.renderer.Render(w, http.StatusOK, "recovery.html", data)
}

func (s *site) recoverySubmit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	next := r.PostFormValue("next")

	remaining, err := useRecoveryCode(s.db, r.PostFormValue("code"))
	if errors.Is(err, errBadRecovery) {
		time.Sleep(failedDelay)
		audit(s.db, r, evRecoveryFailed, "")
		s.recoveryError(w, r, next, "That recovery code is not valid.", http.StatusUnauthorized)
		return
	}
	if err != nil {
		s.fail(w, r, "spending a recovery code", err)
		return
	}

	audit(s.db, r, evRecoveryUsed, "")
	// Queues on ntfy and lands when it comes back, which is the case a recovery
	// code is for.
	s.notifier.background(recoveryMessage(requestContext(r), remaining))

	s.openSession(w, r, next, "a recovery code", methodRecovery)
}

// openSession is the one place a session is created, so the alert and the audit
// record cannot drift apart from the cookie.
func (s *site) openSession(w http.ResponseWriter, r *http.Request, next, how, method string) {
	old, oldErr := lookupSession(s.db, r)
	value, err := newSession(s.db, r, method)
	if err != nil {
		s.fail(w, r, "opening a session", err)
		return
	}
	// Signing in again for sudo replaces this browser's cookie, so the old row
	// would otherwise stay live with nothing holding it.
	if oldErr == nil {
		_ = revokeSession(s.db, old.ID)
	}
	writeSessionCookie(w, value)
	if err := writeDeviceCookie(s.db, w); err != nil {
		slog.Warn("could not mark a known device", slog.String("error", err.Error()))
	}
	audit(s.db, r, evLogin, how)
	s.notifier.background(sessionMessage(requestContext(r), how))

	http.Redirect(w, r, safeNext(next), http.StatusSeeOther)
}

func (s *site) logout(w http.ResponseWriter, r *http.Request) {
	if l, err := lookupSession(s.db, r); err == nil {
		_ = revokeSession(s.db, l.ID)
	}
	clearSessionCookie(w)
	audit(s.db, r, evLogout, "")
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// codeForm is the page somebody lands on if they reload the code step, or come
// back to the tab after reading the notification.
func (s *site) codeForm(w http.ResponseWriter, r *http.Request) {
	if _, err := lookupSession(s.db, r); err == nil {
		http.Redirect(w, r, defaultNext, http.StatusSeeOther)
		return
	}
	if pendingBrowser(r) == "" {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return
	}
	s.codePage(w, r, r.URL.Query().Get("next"), "", http.StatusOK)
}
