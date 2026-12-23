// browser.bythewood.me is the door in front of a Brave that runs in its own
// container. KasmVNC shows that browser to a signed in person, and this page
// checks the session on every request before passing it through.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"

	"browser.bythewood.me/web"
)

const listenAddr = ":8000"

type site struct {
	signin *signin
	vnc    http.Handler
}

func main() {
	web.SetupLogging()

	healthcheck := flag.Bool("healthcheck", false, "probe a running server on this host and exit")
	probe := flag.String("probe", "", "GET this url and exit 0 on a 200, for Brave's container")
	flag.Parse()
	if *healthcheck || *probe != "" {
		target := "http://127.0.0.1:8000/healthz"
		if *probe != "" {
			target = *probe
		}
		if err := web.HealthCheck(target, 3*time.Second); err != nil {
			slog.Info(fmt.Sprintf("healthcheck: %v", err))
			os.Exit(1)
		}
		return
	}

	shipper := web.ShipLogs(selfSource, web.HTTPSink())
	defer shipper.Close()

	s, err := newSite(vncURL, authVerifyURL)
	if err != nil {
		slog.Error("startup failed", slog.Any("err", err))
		os.Exit(1)
	}

	slog.Info(fmt.Sprintf("%s serving %s", selfSource, baseURL))
	if err := web.Serve(listenAddr, s.handler()); err != nil {
		slog.Error("startup failed", slog.Any("err", err))
		os.Exit(1)
	}
}

func newSite(vnc, verify string) (*site, error) {
	target, err := url.Parse(vnc)
	if err != nil {
		return nil, err
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(target)
			// KasmVNC has no use for the session, and a page in Brave can't
			// ask it for one this way.
			p.Out.Header.Del("Cookie")
			p.Out.Header.Del("Authorization")
		},
		// The viewer streams, so nothing waits in a buffer.
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			http.Error(w, "The browser isn't running.", http.StatusBadGateway)
		},
	}
	return &site{signin: newSignin(verify), vnc: proxy}, nil
}

// handler wires every route. It is a method so the tests drive the real mux.
func (s *site) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /robots.txt", robots)
	mux.HandleFunc("/", s.gated)

	return web.Chain(mux,
		web.Recovered,
		web.Logged,
		web.SecurityHeaders(""),
		web.SameOrigin(),
	)
}

// gated passes a signed in person's request to KasmVNC.
func (s *site) gated(w http.ResponseWriter, r *http.Request) {
	// A websocket is a GET, so SameOrigin lets another site's page open one.
	if o := r.Header.Get("Origin"); o != "" && o != baseURL {
		http.Error(w, "cross origin request refused", http.StatusForbidden)
		return
	}
	if !s.signin.person(r) {
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.Error(w, "not signed in", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, web.LoginURL(r), http.StatusSeeOther)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/" {
		q := r.URL.Query()
		if addViewerSettings(q, onPhone(r)) {
			http.Redirect(w, r, "/?"+q.Encode(), http.StatusSeeOther)
			return
		}
	}
	s.vnc.ServeHTTP(w, r)
}

// The viewer reads its settings from the address. The keyboard button opens a
// phone's own keyboard and is off by default. Seamless clipboard is on by
// default and sends whatever was last copied on the device to Brave.
const (
	keyboardSetting  = "virtual_keyboard_visible"
	clipboardSetting = "clipboard_seamless"
)

// addViewerSettings fills in the settings the address leaves out and says
// whether there were any.
func addViewerSettings(q url.Values, phone bool) bool {
	missing := false
	if !q.Has(clipboardSetting) {
		q.Set(clipboardSetting, "false")
		missing = true
	}
	if phone && !q.Has(keyboardSetting) {
		q.Set(keyboardSetting, "true")
		missing = true
	}
	return missing
}

func onPhone(r *http.Request) bool {
	ua := r.UserAgent()
	return strings.Contains(ua, "Android") || strings.Contains(ua, "Mobile")
}

func robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("User-agent: *\nDisallow: /\n"))
}

func healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("ok\n"))
}
