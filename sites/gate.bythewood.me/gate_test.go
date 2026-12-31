package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gate.bythewood.me/web"
)

func testSite(t testing.TB) *site {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "gate.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	seed(store)
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(web.SessionCookie); err == nil && (c.Value == "good" || c.Value == goodSession) {
			_, _ = w.Write([]byte(`{"ok":true}`))
			return
		}
		if c, err := r.Cookie(web.SessionCookie); err == nil && c.Value == "agent" {
			_, _ = w.Write([]byte(`{"ok":true,"method":"connector"}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false}`))
	}))
	t.Cleanup(verify.Close)
	auth := web.NewAuthenticatorAt(verify.URL)
	s, err := newSite(store, OpenGeo(t.TempDir()), auth)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// ask is Caddy's forward_auth call for one request.
func ask(s *site, method, host, uri, ip string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "http://orchard-gate:8000/check", nil)
	r.Host = host
	r.Header.Set("X-Forwarded-Method", method)
	r.Header.Set("X-Forwarded-Uri", uri)
	r.Header.Set("X-Gate-Ip", ip)
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	return w
}

const stranger = "198.51.100.7"

// goodSession is shaped like a session auth hands out, which gate checks
// before it asks.
var goodSession = "good" + strings.Repeat("A", 39)

// The seeded rules carry over what Caddy did, including the clauses that look
// wrong and aren't.
func TestSeededRules(t *testing.T) {
	s := testSite(t)
	cases := []struct {
		host, method, uri string
		want              int
		hdr               []string
	}{
		{"blog.bythewood.me", "GET", "/", 204, nil},
		{"blog.bythewood.me", "GET", "/wp-login.php", 404, nil},
		{"blog.bythewood.me", "GET", "/blog/wp-json/wp/v2/users", 404, nil},
		{"blog.bythewood.me", "GET", "/app/.env", 404, nil},
		{"blog.bythewood.me", "GET", "/.git/config", 404, nil},
		{"blog.bythewood.me", "GET", "/media/images/cover.png", 204, nil},
		{"blog.bythewood.me", "GET", "/media/system/js/core.js", 404, nil},
		{"isaacbythewood.com", "GET", "/code", 204, nil},
		{"repos.bythewood.me", "GET", "/orchard.git/info/refs?service=git-upload-pack", 204, nil},
		{"repos.bythewood.me", "POST", "/orchard.git/git-receive-pack", 204, nil},
		{"repos.bythewood.me", "GET", "/orchard/blob/main/sites/analytics.bythewood.me/.env.example", 204, nil},
		{"repos.bythewood.me", "GET", "/dockerfiles", 204, nil},
		{"repos.bythewood.me", "GET", "/orchard/archive/main.tar.gz", 204, nil},
		{"repos.bythewood.me", "GET", "/.env", 404, nil},
		{"repos.bythewood.me", "GET", "/wp-admin/setup.php", 404, nil},
		{"mcp.bythewood.me", "GET", "/.well-known/oauth-protected-resource", 204, nil},
		{"mcp.bythewood.me", "GET", "/.well-known/security.txt", 404, nil},
		{"auth.bythewood.me", "GET", "/login", 204, []string{"Cf-Ipcountry", "US"}},
		{"auth.bythewood.me", "GET", "/login", 403, []string{"Cf-Ipcountry", "DE"}},
		{"auth.bythewood.me", "GET", "/sessions", 204, []string{"Cf-Ipcountry", "DE"}},
		{"auth.bythewood.me", "GET", "/login", 403, nil},
	}
	for _, c := range cases {
		w := ask(s, c.method, c.host, c.uri, stranger, c.hdr...)
		if w.Code != c.want {
			t.Errorf("%s %s%s = %d, want %d", c.method, c.host, c.uri, w.Code, c.want)
		}
	}
}

func TestOrchardIsNeverChecked(t *testing.T) {
	s := testSite(t)
	for _, ip := range []string{"172.18.0.5", "127.0.0.1", ""} {
		if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", ip); w.Code != 204 {
			t.Errorf("%q got %d", ip, w.Code)
		}
	}
	_ = s.store.SetSetting("self", "203.0.113.10")
	_ = s.reload()
	if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", "203.0.113.10"); w.Code != 204 {
		t.Errorf("the box's own address got %d", w.Code)
	}
}

func TestSignInRateLimit(t *testing.T) {
	s := testSite(t)
	for i := range 12 {
		w := ask(s, "POST", "auth.bythewood.me", "/login", stranger, "Cf-Ipcountry", "US")
		want := 204
		if i >= 10 {
			want = 429
		}
		if w.Code != want {
			t.Fatalf("post %d = %d, want %d", i+1, w.Code, want)
		}
	}
	if w := ask(s, "POST", "auth.bythewood.me", "/login", "198.51.100.8", "Cf-Ipcountry", "US"); w.Code != 204 {
		t.Errorf("another address shares the limit, got %d", w.Code)
	}
}

func TestWatchingCountsOnly(t *testing.T) {
	s := testSite(t)
	r := Rule{Name: "feed", When: "path prefix /feed", Action: actBlock, Status: 403, Watching: true, Pending: true, Author: "claude"}
	if err := s.store.AddRule(&r, "claude"); err != nil {
		t.Fatal(err)
	}
	_ = s.reload()
	if w := ask(s, "GET", "blog.bythewood.me", "/feed.xml", stranger); w.Code != 204 {
		t.Fatalf("a watching rule acted, %d", w.Code)
	}
	p := s.engine.stats.take()
	if c := p.hits[hitKey{r.ID, hourOf(time.Now())}]; c == nil || c.Watched != 1 || c.Hits != 0 {
		t.Fatalf("watch not counted: %+v", c)
	}
	r.Watching = false
	_ = s.store.UpdateRule(&r, "you")
	_ = s.reload()
	if w := ask(s, "GET", "blog.bythewood.me", "/feed.xml", stranger); w.Code != 403 {
		t.Fatalf("turned on, got %d", w.Code)
	}
}

func TestAllowWins(t *testing.T) {
	s := testSite(t)
	r := Rule{Name: "friend", When: "ip is 198.51.100.0/24", Action: actAllow}
	_ = s.store.AddRule(&r, "you")
	_ = s.reload()
	if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger); w.Code != 204 {
		t.Fatalf("allow didn't win, %d", w.Code)
	}
}

func TestBanAfter(t *testing.T) {
	s := testSite(t)
	r, _ := s.store.RuleNamed("scanners")
	r.BanAfter, r.BanFor = 3, time.Hour
	_ = s.store.UpdateRule(&r, "you")
	_ = s.reload()
	for range 3 {
		ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger)
	}
	for range 5 {
		if w := ask(s, "GET", "pond.bythewood.me", "/", stranger); w.Code != 403 {
			t.Fatalf("banned address got %d on another host", w.Code)
		}
	}
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	bans, _ := s.store.Bans()
	if len(bans) != 1 || bans[0].IP.String() != stranger {
		t.Fatalf("ban not kept: %+v", bans)
	}
	ev := s.store.Events(TrafficFilter{Window: time.Hour, Verdict: vBanned}, "", 10, time.Now())
	if len(ev) != 1 || ev[0].Rule != "scanners" {
		t.Fatalf("banned events = %+v, want one from scanners", ev)
	}
}

func TestBanCountsAcrossRules(t *testing.T) {
	s := testSite(t)
	for _, name := range []string{"scanners", "dotfiles"} {
		r, _ := s.store.RuleNamed(name)
		r.BanAfter, r.BanFor = 4, time.Hour
		_ = s.store.UpdateRule(&r, "you")
	}
	_ = s.reload()
	for _, p := range []string{"/wp-login.php", "/.env", "/xmlrpc.php"} {
		ask(s, "GET", "blog.bythewood.me", p, stranger)
	}
	if w := ask(s, "GET", "pond.bythewood.me", "/", stranger); w.Code != 204 {
		t.Fatalf("banned before the limit, %d", w.Code)
	}
	ask(s, "GET", "blog.bythewood.me", "/.git/config", stranger)
	if w := ask(s, "GET", "pond.bythewood.me", "/", stranger); w.Code != 403 {
		t.Fatalf("hits split over two rules didn't ban, %d", w.Code)
	}
}

func TestNoBanOnCloudflare(t *testing.T) {
	s := testSite(t)
	r, _ := s.store.RuleNamed("scanners")
	r.BanAfter, r.BanFor = 1, time.Hour
	now := time.Now()
	for _, asn := range []int{cloudflareASN, 64500} {
		q := &req{IP: netip.MustParseAddr(stranger), ASN: asn}
		s.engine.maybeBan(&r, q, now)
		_, banned := s.engine.bans[banKey(q.IP)]
		if banned != (asn != cloudflareASN) {
			t.Fatalf("asn %d banned = %v", asn, banned)
		}
	}
}

func TestBanCoversTheSlash64(t *testing.T) {
	s := testSite(t)
	r, _ := s.store.RuleNamed("scanners")
	r.BanAfter, r.BanFor = 3, time.Hour
	_ = s.store.UpdateRule(&r, "you")
	_ = s.reload()
	for _, ip := range []string{"2001:db8:1:2::1", "2001:db8:1:2::2", "2001:db8:1:2::3"} {
		ask(s, "GET", "blog.bythewood.me", "/wp-login.php", ip)
	}
	if w := ask(s, "GET", "pond.bythewood.me", "/", "2001:db8:1:2:ffff::9"); w.Code != 403 {
		t.Fatalf("an address in a banned /64 got %d", w.Code)
	}
	if w := ask(s, "GET", "pond.bythewood.me", "/", "2001:db8:1:3::1"); w.Code != 204 {
		t.Fatalf("the next /64 over got %d", w.Code)
	}
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	_ = s.store.Lift(netip.MustParseAddr("2001:db8:1:2::77"))
	s.engine.lift(netip.MustParseAddr("2001:db8:1:2::77"))
	if bans, _ := s.store.Bans(); len(bans) != 0 {
		t.Fatalf("lifting inside the /64 left %+v", bans)
	}
	if w := ask(s, "GET", "pond.bythewood.me", "/", "2001:db8:1:2::1"); w.Code != 204 {
		t.Fatalf("a lifted /64 got %d", w.Code)
	}
}

func TestParseWhen(t *testing.T) {
	bad := []string{"", "colour is red", "path near /x", "path is", "ip is nope", "asn is cloud", "path regex ("}
	for _, w := range bad {
		if _, err := parseWhen(w); err == nil {
			t.Errorf("%q parsed", w)
		}
	}
	good := []string{"path is /x", "not host is a.b\nua contains Bot", "header:X-Thing prefix abc", "asn in AS14061 16509", "ip is 2001:db8::/32 203.0.113.4"}
	for _, w := range good {
		if _, err := parseWhen(w); err != nil {
			t.Errorf("%q: %v", w, err)
		}
	}
}

func TestRegexIgnoresCase(t *testing.T) {
	q := &req{Path: "/Admin", Header: func(string) string { return "" }}
	for when, want := range map[string]bool{
		"path regex ^/admin":      true,
		"path regex (?i)^/admin":  true,
		"path regex (?-i)^/admin": false,
		"path regex (?:^/admin)":  true,
	} {
		conds, err := parseWhen(when)
		if err != nil {
			t.Fatal(err)
		}
		if got := (&Rule{conds: conds}).match(q); got != want {
			t.Errorf("%s matched %v, want %v", when, got, want)
		}
	}
}

func TestUnknownCountryTripsNotCountryOnly(t *testing.T) {
	q := &req{Header: func(string) string { return "" }}
	for when, want := range map[string]bool{
		"not country is US": true,
		"country is US":     false,
		"not asn is 13335":  false,
	} {
		conds, _ := parseWhen(when)
		if got := (&Rule{conds: conds}).match(q); got != want {
			t.Errorf("%s matched %v with nothing known, want %v", when, got, want)
		}
	}
}

func TestChallengeAndSolve(t *testing.T) {
	s := testSite(t)
	r := Rule{Name: "bots", When: "ua contains curl\ncrawler is none", Action: actChallenge}
	_ = s.store.AddRule(&r, "you")
	_ = s.reload()
	w := ask(s, "GET", "repos.bythewood.me", "/explore?page=3", stranger, "User-Agent", "curl/8")
	if w.Code != 403 || !strings.Contains(w.Body.String(), "/__gate/pow.js") {
		t.Fatalf("no challenge page, %d", w.Code)
	}
	body := w.Body.String()
	i := strings.Index(body, `name="seed" value="`) + len(`name="seed" value="`)
	seed := body[i : i+strings.Index(body[i:], `"`)]
	nonce := work(seed)
	form := url.Values{"seed": {seed}, "nonce": {nonce}, "back": {"/explore?page=3"}}
	sr := httptest.NewRequest(http.MethodPost, "http://repos.bythewood.me/__gate/solve", strings.NewReader(form.Encode()))
	sr.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sr.Header.Set("User-Agent", "curl/8")
	sr.Header.Set("X-Gate-Ip", stranger)
	sw := httptest.NewRecorder()
	s.handler().ServeHTTP(sw, sr)
	if sw.Code != 303 || sw.Header().Get("Location") != "/explore?page=3" {
		t.Fatalf("solve = %d %s %s", sw.Code, sw.Header().Get("Location"), sw.Body.String())
	}
	cookie := sw.Result().Cookies()[0]
	w = ask(s, "GET", "repos.bythewood.me", "/explore?page=4", stranger, "User-Agent", "curl/8", "Cookie", cookie.Name+"="+cookie.Value)
	if w.Code != 204 {
		t.Fatalf("a solved pass was refused, %d", w.Code)
	}
	w = ask(s, "GET", "repos.bythewood.me", "/", "198.51.100.200", "User-Agent", "curl/8", "Cookie", cookie.Name+"="+cookie.Value)
	if w.Code != 204 {
		t.Fatalf("a pass didn't cover its own /24, %d", w.Code)
	}
	w = ask(s, "GET", "repos.bythewood.me", "/", "203.0.113.7", "User-Agent", "curl/8", "Cookie", cookie.Name+"="+cookie.Value)
	if w.Code != 403 {
		t.Fatalf("a pass worked from another network, %d", w.Code)
	}
	if cookie.Domain != "bythewood.me" {
		t.Fatalf("pass cookie domain %q", cookie.Domain)
	}
	w = ask(s, "GET", "blog.bythewood.me", "/", stranger, "User-Agent", "curl/8", "Cookie", cookie.Name+"="+cookie.Value)
	if w.Code != 204 {
		t.Fatalf("a pass from repos didn't cover blog, %d", w.Code)
	}
	w = ask(s, "GET", "isaacbythewood.com", "/", stranger, "User-Agent", "curl/8", "Cookie", cookie.Name+"="+cookie.Value)
	if w.Code != 403 {
		t.Fatalf("a pass for bythewood.me worked on isaacbythewood.com, %d", w.Code)
	}
	ip := netip.MustParseAddr(stranger)
	if s.engine.seedOK(seed, "isaacbythewood.com", ip, "curl/8", time.Now()) {
		t.Fatal("a seed for bythewood.me checked out on isaacbythewood.com")
	}
	if s.engine.seedOK(seed, "bythewood.me", netip.MustParseAddr("203.0.113.7"), "curl/8", time.Now()) {
		t.Fatal("a seed checked out from another network")
	}
	if s.engine.seedOK(seed, "bythewood.me", ip, "curl/9", time.Now()) {
		t.Fatal("a seed checked out for another user agent")
	}
	sw = httptest.NewRecorder()
	sr = httptest.NewRequest(http.MethodPost, "http://repos.bythewood.me/__gate/solve", strings.NewReader(form.Encode()))
	sr.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sr.Header.Set("User-Agent", "curl/8")
	sr.Header.Set("X-Gate-Ip", stranger)
	s.handler().ServeHTTP(sw, sr)
	if sw.Code != 400 {
		t.Fatalf("a spent seed was redeemed again, %d", sw.Code)
	}
}

// Every page renders against a database with something in it, since a
// template naming a field that doesn't exist only fails when it runs.
func TestPagesRender(t *testing.T) {
	s := testSite(t)
	r := Rule{Name: "feed-hammer", When: "ua contains python-requests\npath prefix /feed", Action: actBlock, Status: 403, Watching: true, Pending: true, Author: "claude", Note: "from a test"}
	_ = s.store.AddRule(&r, "claude")
	_ = s.reload()
	for _, uri := range []string{"/wp-login.php", "/feed", "/.env"} {
		ask(s, "GET", "blog.bythewood.me", uri, stranger, "User-Agent", "python-requests/2")
	}
	ip, _ := netip.ParseAddr("203.0.113.9")
	s.engine.addBan(Ban{IP: ip, Until: time.Now().Add(time.Hour), Rule: "by hand", Created: time.Now()})
	_ = s.store.AddBan(Ban{IP: ip, Until: time.Now().Add(time.Hour), Rule: "by hand", Created: time.Now()})
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	pages := []string{"/", "/rules", "/rules?range=7d", "/rules/new", "/rules/1", "/rules/" + strconv.FormatInt(r.ID, 10), "/traffic",
		"/traffic?asn=14061&host=blog.bythewood.me", "/traffic?ip=" + stranger, "/traffic?path=/.env&range=1h", "/bans", "/settings", "/docs", "/nope"}
	for _, p := range pages {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, p, nil)
		s.signedInHandler().ServeHTTP(w, req)
		if w.Code >= 500 || (w.Code != 200 && w.Code != 404) {
			t.Errorf("%s = %d", p, w.Code)
		}
		if strings.Contains(w.Body.String(), "ZgotmplZ") || strings.Contains(w.Body.String(), "<no value>") {
			t.Errorf("%s rendered a bad value", p)
		}
	}
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "checked first") {
		t.Errorf("landing = %d", w.Code)
	}
}

func TestProposeAPI(t *testing.T) {
	s := testSite(t)
	body := `{"name":"cloud-crawl","when":"asn is 14061\nhost is repos.bythewood.me","then":"challenge","note":"crawling explore"}`
	w := httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/propose", strings.NewReader(body)))
	if w.Code != 200 {
		t.Fatalf("propose = %d %s", w.Code, w.Body.String())
	}
	r, err := s.store.RuleNamed("cloud-crawl")
	if err != nil || !r.Watching || !r.Pending || r.Author != "claude" || r.Expires.IsZero() {
		t.Fatalf("proposal stored wrong: %+v %v", r, err)
	}
	w = httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/propose", strings.NewReader(`{"name":"x y","when":"path is /","then":"block"}`)))
	if w.Code != 400 {
		t.Fatalf("a bad name was taken, %d", w.Code)
	}
	for _, p := range []string{"/api/report", "/api/report?range=7d", "/api/traffic?asn=14061", "/api/traffic?rule=scanners"} {
		w = httptest.NewRecorder()
		s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != 200 || !strings.HasPrefix(w.Body.String(), "# gate") {
			t.Errorf("%s = %d", p, w.Code)
		}
	}
}

func (s *site) signedInHandler() http.Handler {
	h := s.handler()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: web.SessionCookie, Value: "good"})
		h.ServeHTTP(w, r)
	})
}

// A connector's session reads and proposes, and nothing else it posts lands.
func TestConnectorWritesOnlyThroughTheAPI(t *testing.T) {
	s := testSite(t)
	send := func(method, path, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: web.SessionCookie, Value: "agent"})
		w := httptest.NewRecorder()
		s.handler().ServeHTTP(w, r)
		return w.Code
	}
	if c := send(http.MethodGet, "/api/report", ""); c != 200 {
		t.Errorf("connector GET /api/report = %d", c)
	}
	if c := send(http.MethodPost, "/api/propose", `{"name":"by-agent","when":"asn is 14061","then":"challenge"}`); c != 200 {
		t.Errorf("connector propose = %d", c)
	}
	if c := send(http.MethodPost, "/settings", "mode=off"); c != http.StatusSeeOther {
		t.Errorf("connector POST /settings = %d, want a redirect to sign in", c)
	}
	if c := send(http.MethodPost, "/bans", "ip=203.0.113.9"); c != http.StatusSeeOther {
		t.Errorf("connector POST /bans = %d, want a redirect to sign in", c)
	}
}

func TestSignedInSkipsRules(t *testing.T) {
	s := testSite(t)
	if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger, "Cookie", web.SessionCookie+"="+goodSession); w.Code != 204 {
		t.Fatalf("signed in got %d", w.Code)
	}
	stale := strings.Repeat("s", 43)
	for range 2 {
		if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger, "Cookie", web.SessionCookie+"="+stale); w.Code != 404 {
			t.Fatalf("a dead session got %d", w.Code)
		}
	}
	if !s.engine.refusedSessions.has(sha256.Sum256([]byte("GET "+stale)), time.Now()) {
		t.Fatal("a session auth refused wasn't remembered")
	}
	if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger, "Cookie", web.SessionCookie+"=x"); w.Code != 404 {
		t.Fatalf("a junk cookie got %d", w.Code)
	}
}

// Rotating random cookies from one address must not cost auth a lookup each,
// so once one is refused the next isn't asked about, even a good one.
func TestRefusedAddressIsNotAskedAgain(t *testing.T) {
	s := testSite(t)
	if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger, "Cookie", web.SessionCookie+"="+strings.Repeat("r", 43)); w.Code != 404 {
		t.Fatalf("a dead session got %d", w.Code)
	}
	if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger, "Cookie", web.SessionCookie+"="+goodSession); w.Code != 404 {
		t.Fatalf("auth was asked again for the same address, got %d", w.Code)
	}
	if w := ask(s, "GET", "blog.bythewood.me", "/wp-login.php", "192.0.2.44", "Cookie", web.SessionCookie+"="+goodSession); w.Code != 204 {
		t.Fatalf("another address with a good session got %d", w.Code)
	}
}

func TestCrawlers(t *testing.T) {
	c := NewCrawlers()
	c.ranges["google"] = []netip.Prefix{netip.MustParsePrefix("66.249.64.0/27")}
	c.ranges["anthropic"] = []netip.Prefix{netip.MustParsePrefix("216.73.216.0/22")}
	ctx := context.Background()
	cases := []struct {
		ip, ua string
		asn    int
		want   string
	}{
		{"66.249.64.5", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", 15169, "google"},
		{"10.9.9.9", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", 396982, "fake"},
		{"31.13.24.5", "meta-externalagent/1.1", 32934, "meta"},
		{"203.0.113.4", "facebookexternalhit/1.1", 64500, "fake"},
		{"203.0.113.4", "Slackbot-LinkExpanding 1.0 (+https://api.slack.com/robots)", 64500, "preview"},
		{"203.0.113.4", "Mozilla/5.0 (X11; Linux x86_64) Firefox/140.0", 64500, "none"},
		{"203.0.113.4", "Claude-User (claude-code/2.1.337; +https://support.anthropic.com/)", 64500, "none"},
		{"10.9.9.9", "Googlebot/2.1 claude-code/1", 396982, "fake"},
		{"203.0.113.4", "Mozilla/5.0 (compatible; Claude-User/1.0; +Claude-User@anthropic.com)", 64500, "fake"},
	}
	for _, x := range cases {
		if got := c.Classify(ctx, netip.MustParseAddr(x.ip), x.ua, x.asn); got != x.want {
			t.Errorf("%s %q = %s, want %s", x.ip, x.ua, got, x.want)
		}
	}
	if m := prefixField.FindAllStringSubmatch(`{"prefixes":[{"ipv4Prefix":"1.2.3.0/24"},{"ipv6Prefix":"2001:db8::/32"}]} ipv4Prefix\": \"3.81.245.78\"`, -1); len(m) != 3 || m[2][1] != "3.81.245.78" {
		t.Errorf("prefixes parsed as %v", m)
	}
}

func TestPassCoversTheSite(t *testing.T) {
	if siteOf("repos.bythewood.me") != "bythewood.me" || siteOf("www.isaacbythewood.com") != "isaacbythewood.com" || siteOf("bythewood.me") != "bythewood.me" {
		t.Fatal("siteOf")
	}
}

func work(seed string) string {
	for n := 0; ; n++ {
		sum := sha256.Sum256([]byte(seed + strconv.Itoa(n)))
		if strings.HasPrefix(hex.EncodeToString(sum[:]), strings.Repeat("0", powZeros)) {
			return strconv.Itoa(n)
		}
	}
}

func mustAddr(s string) netip.Addr { return netip.MustParseAddr(s) }

func TestAPIEdit(t *testing.T) {
	s := testSite(t)
	post := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/edit", strings.NewReader(body)))
		return w
	}
	if w := post(`{"name":"scanners","why":"x","ban_after":20}`); w.Code != 403 {
		t.Fatalf("an agent started a rule banning, %d", w.Code)
	}
	r, _ := s.store.RuleNamed("scanners")
	r.BanAfter, r.BanFor = 20, 24*time.Hour
	_ = s.store.UpdateRule(&r, "you")
	if w := post(`{"name":"scanners","why":"repeat probers","ban_after":10}`); w.Code != 200 || !strings.Contains(w.Body.String(), "waiting on Isaac") {
		t.Fatalf("edit = %d %s", w.Code, w.Body.String())
	}
	if r, _ = s.store.RuleNamed("scanners"); r.BanAfter != 20 {
		t.Fatalf("a held edit went live: %+v", r)
	}
	held, _ := s.store.HeldChanges()
	if len(held) != 1 || held[0].Why != "repeat probers" {
		t.Fatalf("held = %+v", held)
	}
	if c, _, _ := s.store.Changes(1); len(c) != 1 || c[0].Who != "claude" || !strings.Contains(c[0].What, "waiting on you") {
		t.Fatalf("hold not logged: %+v", c)
	}
	w := httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, fmt.Sprintf("/held/%d/apply", held[0].ID), nil))
	if w.Code != 303 {
		t.Fatalf("apply = %d %s", w.Code, w.Body.String())
	}
	if r, _ = s.store.RuleNamed("scanners"); r.BanAfter != 10 || r.Watching {
		t.Fatalf("applied edit stored wrong: %+v", r)
	}
	if c, _, _ := s.store.Changes(1); len(c) != 1 || !strings.Contains(c[0].What, "why: repeat probers, applied by you") || c[0].Before == "" {
		t.Fatalf("apply not logged: %+v", c)
	}
	for body, code := range map[string]int{
		`{"name":"scanners","ban_after":5}`:                           400,
		`{"name":"nope","why":"x","ban_after":5}`:                     404,
		`{"name":"claude-connector","why":"x","watching":true}`:       403,
		`{"name":"scanners","why":"x","then":"allow"}`:                403,
		`{"name":"sign-in-rate","why":"x","then":"block"}`:            403,
		`{"name":"scanners","why":"x","when":"bad line here at all"}`: 400,
	} {
		if w := post(body); w.Code != code {
			t.Errorf("%s = %d, want %d %s", body, w.Code, code, w.Body.String())
		}
	}
	w = httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/propose", strings.NewReader(`{"name":"cloud-crawl","when":"asn is 14061","then":"challenge","note":"x"}`)))
	if w := post(`{"name":"cloud-crawl","why":"x","watching":false}`); w.Code != 403 {
		t.Errorf("a proposal was turned on, %d", w.Code)
	}
	if w := post(`{"name":"cloud-crawl","why":"x","when":"asn is 14061\nnot path prefix /feed"}`); w.Code != 200 || strings.Contains(w.Body.String(), "waiting") {
		t.Errorf("a proposal's condition couldn't be narrowed at once, %d %s", w.Code, w.Body.String())
	}
	if w := post(`{"name":"cloud-crawl","why":"x","when":"asn is 14061 16509"}`); w.Code != 403 {
		t.Errorf("a proposal's condition was widened, %d %s", w.Code, w.Body.String())
	}
}

// A held edit made against a rule that changed since is dropped, not applied.
func TestHeldGoesStale(t *testing.T) {
	s := testSite(t)
	body := `{"name":"scanners","why":"x","watching":true}`
	w := httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/edit", strings.NewReader(body)))
	held, _ := s.store.HeldChanges()
	if len(held) != 1 {
		t.Fatalf("held = %+v %s", held, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), fmt.Sprintf("/held/%d/apply", held[0].ID)) || !strings.Contains(w.Body.String(), "only watching") {
		t.Fatalf("overview doesn't offer the held edit, %d", w.Code)
	}
	r, _ := s.store.RuleNamed("scanners")
	r.Note = "changed by hand"
	_ = s.store.UpdateRule(&r, "you")
	w = httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, fmt.Sprintf("/held/%d/apply", held[0].ID), nil))
	if r, _ = s.store.RuleNamed("scanners"); r.Watching {
		t.Fatal("a stale held edit was applied")
	}
	if held, _ = s.store.HeldChanges(); len(held) != 0 {
		t.Fatalf("a stale held edit stayed: %+v", held)
	}
}

// An agent's edit can only make a rule refuse less, and on a rule that's
// enforcing it waits for Isaac.
func TestAPIEditOnlyNarrows(t *testing.T) {
	s := testSite(t)
	post := func(v map[string]any) *httptest.ResponseRecorder {
		v["why"] = "x"
		body, _ := json.Marshal(v)
		w := httptest.NewRecorder()
		s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/edit", bytes.NewReader(body)))
		return w
	}
	scanners, _ := s.store.RuleNamed("scanners")
	scanners.BanAfter, scanners.BanFor = 20, 24*time.Hour
	_ = s.store.UpdateRule(&scanners, "you")
	bots := Rule{Name: "bots", When: "ua contains curl", Action: actChallenge, BanAfter: 50, BanFor: time.Hour}
	_ = s.store.AddRule(&bots, "you")
	for _, c := range []struct {
		why  string
		edit map[string]any
		code int
	}{
		{"swap the condition", map[string]any{"name": "scanners", "when": "host is isaacbythewood.com"}, 403},
		{"drop a line", map[string]any{"name": "dotfiles", "when": "path prefix /."}, 403},
		{"change a value", map[string]any{"name": "sign-in-us", "when": "host is auth.bythewood.me\npath is /login"}, 403},
		{"enforce", map[string]any{"name": "scanners", "watching": false}, 403},
		{"change the action", map[string]any{"name": "sign-in-rate", "then": "block"}, 403},
		{"lower a rate", map[string]any{"name": "sign-in-rate", "rate": 5}, 403},
		{"ban after one hit", map[string]any{"name": "scanners", "ban_after": 1}, 403},
		{"ban for a year", map[string]any{"name": "scanners", "ban_after": 5, "ban_hours": 8760}, 403},
		{"start banning", map[string]any{"name": "sign-in-us", "ban_after": 5}, 403},
		{"ban on a challenge", map[string]any{"name": "bots", "ban_after": 60}, 403},
		{"the whole attack", map[string]any{"name": "scanners", "when": "host is isaacbythewood.com", "watching": false, "ban_after": 1, "ban_hours": 8760}, 403},
		{"add a line", map[string]any{"name": "scanners", "when": scanners.When + "\nnot host is repos.bythewood.me"}, 200},
		{"raise a rate", map[string]any{"name": "sign-in-rate", "rate": 20}, 200},
		{"ban after three", map[string]any{"name": "scanners", "ban_after": 3, "ban_hours": 24}, 200},
		{"ban later", map[string]any{"name": "scanners", "ban_after": 50}, 200},
		{"stop banning", map[string]any{"name": "scanners", "ban_after": 0}, 200},
		{"watch", map[string]any{"name": "scanners", "watching": true}, 200},
	} {
		if w := post(c.edit); w.Code != c.code {
			t.Errorf("%s = %d, want %d %s", c.why, w.Code, c.code, w.Body.String())
		}
	}
	r, _ := s.store.RuleNamed("scanners")
	if r.Watching || r.BanAfter != 20 || r.When != scanners.When {
		t.Fatalf("a held edit changed scanners: %+v", r)
	}
	if held, _ := s.store.HeldChanges(); len(held) != 6 {
		t.Fatalf("%d edits held, want 6", len(held))
	}

	// A ban Isaac set longer than a day stays his, and an agent can't ban
	// sooner under it.
	r.BanAfter, r.BanFor = 10, 8760*time.Hour
	if err := s.store.UpdateRuleWhy(&r, "isaac", "test"); err != nil {
		t.Fatal(err)
	}
	if w := post(map[string]any{"name": "scanners", "ban_after": 5}); w.Code != 403 {
		t.Errorf("banned sooner under a year long ban, %d", w.Code)
	}
	if w := post(map[string]any{"name": "scanners", "note": "still a year"}); w.Code != 200 || strings.Contains(w.Body.String(), "waiting") {
		t.Errorf("a note edit wasn't applied at once, %d %s", w.Code, w.Body.String())
	}
	if r, _ = s.store.RuleNamed("scanners"); r.Note != "still a year" {
		t.Errorf("note = %q", r.Note)
	}
}

func TestPutBack(t *testing.T) {
	s := testSite(t)
	for range 3 {
		ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger)
	}
	s.engine.stats.ban(Ban{IP: netip.MustParseAddr(stranger), Until: time.Now().Add(time.Hour), Rule: "scanners", Created: time.Now()})
	s.engine.stats.putBack(s.engine.stats.take())
	ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger)
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	if d := s.store.Day(time.Hour, time.Now()); d.Blocked != 4 {
		t.Fatalf("blocked = %d after a put back, want 4", d.Blocked)
	}
	if bans, _ := s.store.Bans(); len(bans) != 1 {
		t.Fatalf("a put back ban was lost: %+v", bans)
	}
}

func TestReverseLooksUpOnce(t *testing.T) {
	c := NewCrawlers()
	var calls atomic.Int32
	c.resolve = func(ctx context.Context, ip netip.Addr) rdnsAnswer {
		calls.Add(1)
		time.Sleep(50 * time.Millisecond)
		return rdnsAnswer{at: time.Now(), keep: rdnsRetry}
	}
	ip := netip.MustParseAddr("203.0.113.5")
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.reverse(context.Background(), ip)
		}()
	}
	wg.Wait()
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d lookups for one address, want 1", n)
	}
	c.rdns[ip] = rdnsAnswer{at: time.Now().Add(-rdnsRetry), keep: rdnsRetry}
	c.reverse(context.Background(), ip)
	if n := calls.Load(); n != 2 {
		t.Fatalf("a failed lookup wasn't tried again, %d", n)
	}
}

func TestReverseEvictsOldest(t *testing.T) {
	c := NewCrawlers()
	now := time.Now()
	for i := range maxRDNS {
		a := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
		c.rdns[a] = rdnsAnswer{at: now.Add(time.Duration(i) * time.Millisecond), keep: rdnsKeep}
	}
	last := maxRDNS - 1
	newest := netip.AddrFrom4([4]byte{10, byte(last >> 16), byte(last >> 8), byte(last)})
	c.evict()
	if len(c.rdns) >= maxRDNS || len(c.rdns) < maxRDNS-2*rdnsEvicted {
		t.Fatalf("%d answers left", len(c.rdns))
	}
	if _, ok := c.rdns[newest]; !ok {
		t.Fatal("the newest answer was evicted")
	}
}

func TestFilteredTotals(t *testing.T) {
	s := testSite(t)
	for range 3 {
		ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger)
	}
	for range 5 {
		ask(s, "GET", "blog.bythewood.me", "/", "203.0.113.50")
	}
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if d := s.filteredDay(TrafficFilter{Rule: "scanners", Window: time.Hour}, now); d.From != "rule" || d.Checked != 3 || d.Blocked != 3 {
		t.Fatalf("rule day = %+v", d)
	}
	if d := s.filteredDay(TrafficFilter{IP: stranger, Window: time.Hour}, now); d.From != "events" || d.Blocked != 3 {
		t.Fatalf("address day = %+v", d)
	}
	if d := s.filteredDay(TrafficFilter{Host: "blog.bythewood.me", Window: time.Hour}, now); d.Checked != 8 {
		t.Fatalf("host day = %+v", d)
	}
}

func TestMatchedCountsEveryEnforcingRule(t *testing.T) {
	s := testSite(t)
	later := Rule{Name: "later", When: "path contains wp-login", Action: actBlock, Status: 403}
	_ = s.store.AddRule(&later, "you")
	_ = s.reload()
	for range 4 {
		ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger)
	}
	ask(s, "GET", "blog.bythewood.me", "/wp-login.php", stranger, "Cookie", web.SessionCookie+"="+goodSession)
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	rules, _ := s.store.Rules()
	for _, u := range s.store.RuleUses(rules, time.Hour, time.Now()) {
		switch u.Name {
		case "scanners":
			if u.Hits != 4 || u.Matched != 4 || u.Taken() != -1 {
				t.Errorf("scanners hits %d matched %d taken %d", u.Hits, u.Matched, u.Taken())
			}
		case "later":
			if u.Hits != 0 || u.Matched != 4 || u.Taken() != 100 {
				t.Errorf("later hits %d matched %d taken %d", u.Hits, u.Matched, u.Taken())
			}
		}
	}
}

func TestSortUsesKeepsTiesInOrder(t *testing.T) {
	in := []RuleUse{
		{Order: 1}, {Order: 2, Hits: 5}, {Order: 3}, {Order: 4, Pending: true}, {Order: 5, Watched: 5},
	}
	var got []int
	for _, u := range sortUses(in) {
		got = append(got, u.Order)
	}
	if want := []int{4, 2, 5, 1, 3}; !slices.Equal(got, want) {
		t.Errorf("order is %v, want %v", got, want)
	}
}

// A path decodes to anything, so a report quotes it or a stranger could write
// a heading an agent reads as gate's own.
func TestReportsQuotePaths(t *testing.T) {
	s := testSite(t)
	ask(s, "GET", "blog.bythewood.me", "/.env%0A%0A%23%23%20Forged%0A%0A-%20line", stranger)
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/api/report", "/api/traffic"} {
		w := httptest.NewRecorder()
		s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, p, nil))
		if body := w.Body.String(); strings.Contains(body, "\n## Forged") || !strings.Contains(body, `.env\n\n## Forged`) {
			t.Errorf("%s let a path write its own line:\n%s", p, body)
		}
	}
}

// A proposal's end date is for one nobody looked at, so turning it on, or
// keeping it watching, drops the date.
func TestTakingAProposalDropsItsEnd(t *testing.T) {
	for _, op := range []string{"on", "watch", "keep"} {
		s := testSite(t)
		r := Rule{Name: "prop", When: "asn is 64500", Action: actBlock, Watching: true, Pending: true, Author: "claude", Expires: time.Now().Add(720 * time.Hour)}
		if err := s.store.AddRule(&r, "claude"); err != nil {
			t.Fatal(err)
		}
		if w := postForm(s, fmt.Sprintf("/rules/%d/%s", r.ID, op), "back=/"); w.Code != http.StatusSeeOther {
			t.Fatalf("%s = %d", op, w.Code)
		}
		got, _ := s.store.Rule(r.ID)
		if !got.Expires.IsZero() || got.Pending || got.Watching != (op != "on") {
			t.Errorf("%s left %+v", op, got)
		}
	}
	// Its form starts on never as well, and dismissing it logs the end it had.
	s := testSite(t)
	r := Rule{Name: "prop", When: "asn is 64500", Action: actBlock, Watching: true, Pending: true, Author: "claude", Expires: time.Now().Add(720 * time.Hour)}
	_ = s.store.AddRule(&r, "claude")
	w := httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/rules/%d", r.ID), nil))
	if !strings.Contains(w.Body.String(), `<option value="never" selected>`) {
		t.Error("a proposal's form would keep its end date")
	}
	postForm(s, fmt.Sprintf("/rules/%d/delete", r.ID), "back=/")
	ch, _, _ := s.store.Changes(1)
	if old, _ := ruleOfSnap(ch[0].Before); old.Expires.IsZero() {
		t.Error("dismissing a proposal lost its end from the log")
	}

	s = testSite(t)
	mine := Rule{Name: "for-a-day", When: "asn is 64500", Action: actBlock, Watching: true, Author: "you", Expires: time.Now().Add(24 * time.Hour)}
	_ = s.store.AddRule(&mine, "you")
	postForm(s, fmt.Sprintf("/rules/%d/on", mine.ID), "back=/")
	if got, _ := s.store.Rule(mine.ID); got.Expires.IsZero() {
		t.Error("turning on a rule of your own dropped the end you gave it")
	}
}

func postForm(s *site, path, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	s.signedInHandler().ServeHTTP(w, r)
	return w
}

// Banning the address you're on would keep you off auth once your session ends.
func TestNoBanOnYourOwnAddress(t *testing.T) {
	s := testSite(t)
	for me, ip := range map[string]string{stranger: stranger, "2001:db8:1:2::9": "2001:db8:1:2::1"} {
		w := postForm(s, "/bans", "hours=24&ip="+url.QueryEscape(ip), "Cf-Connecting-Ip", me)
		if !strings.HasPrefix(w.Header().Get("Location"), "/bans?error=") {
			t.Errorf("banned %s from %s", ip, me)
		}
	}
	postForm(s, "/bans", "hours=24&ip=203.0.113.9", "Cf-Connecting-Ip", stranger)
	if bans, _ := s.store.Bans(); len(bans) != 1 || bans[0].IP.String() != "203.0.113.9" {
		t.Errorf("bans = %+v", bans)
	}
}

func TestRefusedFilter(t *testing.T) {
	s := testSite(t)
	w := Rule{Name: "only-watching", When: "path is /", Action: actBlock, Watching: true}
	_ = s.store.AddRule(&w, "you")
	_ = s.reload()
	for i := range 30 {
		if i == 20 {
			s.engine.addBan(Ban{IP: mustAddr(stranger), Until: time.Now().Add(time.Hour), Rule: "by hand", Created: time.Now()})
		}
		ask(s, "GET", "blog.bythewood.me", "/.env", stranger)
	}
	ask(s, "GET", "blog.bythewood.me", "/", "203.0.113.50")
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	f := TrafficFilter{Verdict: "refused", Window: 24 * time.Hour}
	if d := s.filteredDay(f, now); d.Blocked != 20 || d.Banned != 10 || d.Checked != 30 {
		t.Errorf("refused day = %+v", d)
	}
	if g := s.store.Groups("host", f, "", 5, now); len(g) != 1 || g[0].Total != 30 {
		t.Errorf("refused hosts = %+v", g)
	}
	for _, e := range s.store.Events(f, "", 50, now) {
		if e.Watch {
			t.Errorf("a watched request counted as refused: %+v", e)
		}
	}
}

// Counts are by the clock hour, so an hour's view just past one still has to
// show what came in ten minutes ago.
func TestHourViewSpansTheTurn(t *testing.T) {
	s := testSite(t)
	now := time.Date(2026, 12, 31, 21, 2, 0, 0, time.UTC)
	for _, q := range []string{
		`INSERT INTO traffic (hour, host, asn, country, verdict, n) VALUES (?, 'h', 1, 'US', 'block', 500)`,
		`INSERT INTO hits (rule, hour, hits) VALUES (1, ?, 500)`} {
		if _, err := s.store.db.Exec(q, hourOf(now.Add(-10*time.Minute))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.store.db.Exec(`INSERT INTO events (at, ip, asn, country, host, method, path, ua, rule, verdict, watch)
		VALUES (?, '203.0.113.9', 1, 'US', 'h', 'GET', '/', '', 'x', 'block', 0)`, now.Add(-61*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if d := s.store.Day(time.Hour, now); d.Blocked != 500 {
		t.Errorf("the hour's day = %+v", d)
	}
	if u := s.store.RuleUses([]Rule{{ID: 1}}, time.Hour, now); u[0].Hits != 500 {
		t.Errorf("the hour's hits = %d", u[0].Hits)
	}
	if e := s.store.Events(TrafficFilter{Window: time.Hour}, "", 5, now); len(e) != 1 {
		t.Errorf("events start later than the counts, got %d", len(e))
	}
	if got := spanName(time.Hour, now); got != "since 20:00 UTC" {
		t.Errorf("span = %q", got)
	}
}

// Right after a start no list has loaded, and a real crawler can't read as a
// fake one until its ranges are in.
func TestCrawlerListsRetry(t *testing.T) {
	var up atomic.Bool
	var asked atomic.Int32
	lists := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/steady" {
			asked.Add(1)
		} else if !up.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"prefixes":[{"ipv4Prefix":"203.0.113.0/24"}]}`))
	}))
	defer lists.Close()
	was := crawlers
	defer func() { crawlers = was }()
	crawlers = []crawler{
		{name: "steady", ua: regexp.MustCompile(`steadybot`), lists: []string{lists.URL + "/steady"}},
		{name: "flaky", ua: regexp.MustCompile(`flakybot`), lists: []string{lists.URL + "/flaky"}},
	}
	c := NewCrawlers()
	is := func(ip, ua, want string) {
		t.Helper()
		if got := c.Classify(context.Background(), mustAddr(ip), ua, 64500); got != want {
			t.Errorf("%s from %s = %q, want %q", ua, ip, got, want)
		}
	}
	is("203.0.113.4", "steadybot", "")
	c.refresh()
	if m, _ := c.Missing(); !slices.Equal(m, []string{"flaky"}) {
		t.Fatalf("missing = %v", m)
	}
	is("203.0.113.4", "steadybot", "steady")
	is(stranger, "steadybot", "fake")
	is("203.0.113.4", "flakybot", "")
	up.Store(true)
	c.refreshFor(100*time.Millisecond, time.Millisecond)
	is("203.0.113.4", "flakybot", "flaky")
	is(stranger, "flakybot", "fake")
	if m, _ := c.Missing(); len(m) != 0 || asked.Load() != 2 {
		t.Errorf("missing %v after %d fetches of the list that was fine", m, asked.Load())
	}
}

// Without Cf-Connecting-Ip every visitor arrives as the tunnel's own address,
// which can't skip the rules and can't be banned or limited either.
func TestVisitorsWithoutAnAddress(t *testing.T) {
	s := testSite(t)
	bans := Rule{Name: "bans", When: "path is /trap", Action: actBlock, BanAfter: 2}
	limit := Rule{Name: "slow", When: "path is /slow", Action: actLimit, Rate: 1}
	for _, r := range []*Rule{&bans, &limit} {
		if err := s.store.AddRule(r, "you"); err != nil {
			t.Fatal(err)
		}
	}
	_ = s.reload()
	const tunnel = "172.18.0.4"
	get := func(uri string, hdr ...string) int {
		return ask(s, "GET", "blog.bythewood.me", uri, tunnel, hdr...).Code
	}
	if c := get("/.env"); c != 204 {
		t.Errorf("orchard's own request got %d", c)
	}
	for range 4 {
		if c := get("/trap", "Cf-Ray", "8f1-IAD"); c != 403 {
			t.Errorf("a visitor without an address skipped the rule, %d", c)
		}
		if c := get("/slow", "Cf-Ray", "8f1-IAD"); c != 204 {
			t.Errorf("a shared address was limited, %d", c)
		}
	}
	if c := get("/", "Cf-Ray", "8f1-IAD"); c != 204 {
		t.Errorf("the tunnel's address was banned, %d", c)
	}
	if len(s.engine.bans) != 0 {
		t.Errorf("bans = %v", s.engine.bans)
	}
}

func TestLookup(t *testing.T) {
	s := testSite(t)
	for in, want := range map[string]string{
		"203.0.113.9":                           "/traffic?ip=203.0.113.9",
		" 2001:DB8::1 ":                         "/traffic?ip=2001%3Adb8%3A%3A1",
		"AS14061":                               "/traffic?asn=14061",
		"14061":                                 "/traffic?asn=14061",
		"us":                                    "/traffic?country=US",
		"scanners":                              "/traffic?rule=scanners",
		"Blog.bythewood.me":                     "/traffic?host=blog.bythewood.me",
		"https://blog.bythewood.me/":            "/traffic?host=blog.bythewood.me",
		"blog.bythewood.me/.env":                "/traffic?host=blog.bythewood.me&path=%2F.env",
		"/.env":                                 "/traffic?path=%2F.env",
		"https://blog.bythewood.me/a%20b?x=1#y": "/traffic?host=blog.bythewood.me&path=%2Fa+b",
		"/" + strings.Repeat("z", 400):          "/traffic?path=%2F" + strings.Repeat("z", maxPath-1),
	} {
		w := httptest.NewRecorder()
		s.signedInHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/traffic?find="+url.QueryEscape(in), nil))
		if got := w.Header().Get("Location"); w.Code != http.StatusSeeOther || got != want {
			t.Errorf("%q = %d %s, want %s", in, w.Code, got, want)
		}
	}
}

// The hourly counts don't know an address, rule or path, so a filter on one
// ranks the sampled requests and doesn't show everyone's.
func TestSampledFilterNarrowsEveryPanel(t *testing.T) {
	s := testSite(t)
	w := Rule{Name: "only-watching", When: "path is /", Action: actBlock, Watching: true}
	_ = s.store.AddRule(&w, "you")
	_ = s.reload()
	for range 3 {
		ask(s, "GET", "blog.bythewood.me", "/.env", stranger)
	}
	ask(s, "GET", "blog.bythewood.me", "/", stranger)
	for range 9 {
		ask(s, "GET", "repos.bythewood.me", "/.git/config", "203.0.113.50")
	}
	if err := s.store.Flush(s.engine.stats.take()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, c := range []struct {
		f              TrafficFilter
		host           string
		total, refused int
	}{
		{TrafficFilter{IP: stranger, Window: 24 * time.Hour}, "blog.bythewood.me", 4, 3},
		{TrafficFilter{Path: "/.env", Window: 24 * time.Hour}, "blog.bythewood.me", 3, 3},
		{TrafficFilter{Rule: "only-watching", Window: 24 * time.Hour}, "blog.bythewood.me", 1, 0},
	} {
		g := s.store.Groups("host", c.f, "", 5, now)
		if len(g) != 1 || g[0].Key != c.host || g[0].Total != c.total || g[0].Refused != c.refused {
			t.Errorf("%+v hosts = %+v", c.f, g)
		}
	}
	if d := s.filteredDay(TrafficFilter{Path: "/.env", Window: 24 * time.Hour}, now); d.From != "events" || d.Blocked != 3 {
		t.Errorf("path day = %+v", d)
	}
	if g := s.store.TopPaths(TrafficFilter{Window: 24 * time.Hour}, 1, now); len(g) != 1 || g[0].Host != "repos.bythewood.me" || g[0].Key != "/.git/config" {
		t.Errorf("top path = %+v", g)
	}
}

func TestTimesRound(t *testing.T) {
	for d, want := range map[time.Duration]string{
		24*time.Hour - time.Second:     "24h",
		100 * time.Minute:              "2h",
		30*24*time.Hour - time.Second:  "30d",
		45*time.Minute + 5*time.Second: "46m",
	} {
		if got := until(time.Now().Add(d)); got != want {
			t.Errorf("until %s = %s, want %s", d, got, want)
		}
	}
	if got := agoHour(time.Now().Truncate(time.Hour)); got != "this hour" {
		t.Errorf("the current hour reads %q", got)
	}
}

// A script from another host has no business on a page that can turn gate off.
func TestCollectorStaysSignedOut(t *testing.T) {
	s := testSite(t)
	for _, c := range []struct {
		h    http.Handler
		want bool
	}{{s.signedInHandler(), false}, {s.handler(), true}} {
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/docs", nil))
		if got := strings.Contains(w.Body.String(), "collector.js"); got != c.want {
			t.Errorf("collector on the page = %v, want %v", got, c.want)
		}
	}
}
