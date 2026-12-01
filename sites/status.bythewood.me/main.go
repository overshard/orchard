// status.bythewood.me is single-operator uptime monitoring. An in-process
// scheduler probes every tracked URL, audits it with Audit and crawls it
// for SEO, the handlers mostly render what the scheduler wrote.
package main

import (
	"context"
	"database/sql"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"status.bythewood.me/suite"
	"status.bythewood.me/web"
)

// Templates are source and ship in the binary unconditionally, the Vite bundle
// is build output and ships only in a release build.
//
//go:embed templates
var templateFS embed.FS

const listenAddr = ":8000"

func dir(env, fallback string) string {
	if v := os.Getenv(env); v != "" {
		return v
	}
	return fallback
}

// style-src keeps 'unsafe-inline' for Bootstrap's style attributes. script-src
// doesn't, since the chart data blocks are JSON and never run.
func csp() string {
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self' https://analytics.bythewood.me/static/collector.js",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data:",
		"font-src 'self'",
		"connect-src 'self' https://analytics.bythewood.me https://pond.bythewood.me",
		"base-uri 'self'",
		"form-action 'self'",
		"frame-ancestors 'self'",
	}, "; ")
}

type site struct {
	renderer *web.Renderer
	db       *sql.DB
	dist     fs.FS
	assets   *web.Assets
	typst    *Typst

	auth      *web.Authenticator
	realUsers *realUsersReader

	baseScript  string
	baseStyles  []string
	pagesScript string
	pagesStyles []string
	propsScript string
	propsStyles []string
}

// Shared with the tests, which parse them for real, since a page listed here
// with no file behind it fails at boot and not at build.
var (
	layoutTemplates = []string{"base.html", "partials.html", "suite.html"}
	pageTemplates   = []string{
		"home.html",
		"properties.html", "property.html", "notfound.html",
	}
)

func main() {
	if err := realMain(); err != nil {
		slog.Error("exiting", slog.Any("err", err))
		os.Exit(1)
	}
}

// realMain returns instead of exiting so the deferred closes and the log
// shipper's flush run on every path out.
func realMain() error {
	web.SetupLogging()

	previewKind := flag.String("preview-alert", "",
		"print the ntfy notification for 'down' or 'recovery' and exit")
	// The container HEALTHCHECK runs this, since a scratch image has no shell.
	healthcheck := flag.Bool("healthcheck", false, "probe a running server on this host and exit")
	flag.Parse()

	if *healthcheck {
		if err := web.HealthCheck("http://127.0.0.1:8000/healthz", 3*time.Second); err != nil {
			return fmt.Errorf("healthcheck: %w", err)
		}
		return nil
	}

	// Tees onto the stdout handler instead of replacing it, and sits after the
	// healthcheck branch so a HEALTHCHECK never starts a queue it can't flush.
	shipper := web.ShipLogs("status", web.HTTPSink())
	defer shipper.Close()

	if *previewKind != "" {
		if err := previewAlert(*previewKind); err != nil {
			return err
		}
		return nil
	}

	dataDir := dir("SITE_DATA", "data")
	db, err := openDB(dataDir + "/db.sqlite3")
	if err != nil {
		return err
	}
	defer db.Close()

	dist := distFS()

	assets, err := web.LoadAssets(dist)
	if err != nil {
		return err
	}

	templates, err := fs.Sub(templateFS, "templates")
	if err != nil {
		return err
	}

	renderer, err := web.NewRenderer(suite.With(templates), suite.FuncsWith(templateFuncs), layoutTemplates, pageTemplates)
	if err != nil {
		return err
	}

	s := &site{
		renderer:    renderer,
		db:          db,
		dist:        dist,
		assets:      assets,
		typst:       NewTypst(),
		auth:        web.NewAuthenticator(),
		realUsers:   newRealUsersReader(),
		baseScript:  assets.Script("static_src/base/index.js"),
		baseStyles:  assets.Styles("static_src/base/index.js"),
		pagesScript: assets.Script("static_src/pages/index.js"),
		pagesStyles: assets.Styles("static_src/pages/index.js"),
		propsScript: assets.Script("static_src/properties/index.js"),
		propsStyles: assets.Styles("static_src/properties/index.js"),
	}

	// The scheduler stops with the process, so a deploy does not kill a crawl
	// halfway and leave the row wedged for the watchdog to find.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	alertCtx, endAlerts := context.WithCancel(context.Background())
	defer endAlerts()
	notifier := NewNotifier(alertCtx)
	scheduler := NewScheduler(db, notifier)
	if err := scheduler.ResetOnBoot(ctx); err != nil {
		return fmt.Errorf("reset wedged states: %w", err)
	}
	scheduler.Start(ctx)
	// Before the db closes, and the alerts last, since a job that is finishing
	// can still raise one.
	defer func() {
		stop()
		scheduler.Wait()
		// An alert gets a few seconds to go out, then its retries give up so a
		// deploy isn't held for the full retry schedule.
		t := time.AfterFunc(5*time.Second, endAlerts)
		notifier.Wait()
		t.Stop()
	}()

	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", s.home)

	// Signing in happens on auth.bythewood.me. This stays so an old bookmark
	// and the "access dashboard" button both land somewhere useful.
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, web.LoginURL(r), http.StatusSeeOther)
	})

	mux.HandleFunc("GET /properties", s.auth.RequireAuth(s.properties))
	mux.HandleFunc("POST /properties", s.auth.RequireAuth(s.propertyCreate))
	mux.HandleFunc("POST /properties/{id}/delete", s.auth.RequireAuth(s.propertyDelete))
	mux.HandleFunc("POST /properties/{id}/public", s.auth.RequireAuthJSON(s.propertyPublic))

	// Reachable without a session for a public property, the handler does that
	// check itself, because it needs the property row to know.
	mux.HandleFunc("GET /properties/{id}/status", s.propertyStatus)
	mux.HandleFunc("POST /properties/{id}/recrawl", s.auth.RequireAuthJSON(s.propertyRecrawl))
	mux.HandleFunc("POST /properties/{id}/rerun-audit", s.auth.RequireAuthJSON(s.propertyRerunAudit))

	// A wrong method on an existing route should be 405 with Allow. The mux only
	// does that when nothing else matches, and "GET /" below always matches.
	for path, allow := range map[string]string{
		"/properties/{id}/delete":      "POST",
		"/properties/{id}/public":      "POST",
		"/properties/{id}/recrawl":     "POST",
		"/properties/{id}/rerun-audit": "POST",
	} {
		mux.HandleFunc("GET "+path, methodNotAllowed(allow))
	}

	mux.HandleFunc("GET /robots.txt", robots)
	mux.HandleFunc("GET /sitemap.xml", sitemap)

	mux.Handle("GET /static/", web.Static(dist, assets))
	mux.Handle("GET /suite/state", suite.StateHandler(s.auth.Authenticated, s.suiteState))
	mux.Handle("GET /favicon.svg", suite.Favicon("status"))
	mux.Handle("GET /favicon.ico", suite.Favicon("status"))
	mux.Handle("GET /suite/", suite.Handler())

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		// EdgeCache fills in the site policy when a handler sets no Cache-Control,
		// and the edge would answer a liveness check out of cache long after this
		// process stopped serving.
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("ok\n"))
	})

	// Registered as "/" instead of "/{id}" so every unmatched path, however many
	// segments deep, gets the templated 404.
	mux.HandleFunc("GET /", s.dashboardOrNotFound)

	handler := web.Chain(mux,
		web.Recovered,
		web.Logged,
		web.SecurityHeaders(csp()),
		web.SameOrigin(),
	)

	slog.Info("status serving", slog.Any("base_url", baseURL))
	return web.Serve(listenAddr, handler)
}

func methodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allow)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// dashboardOrNotFound routes a bare "/<uuid>" to a dashboard and everything
// else to a 404.
func (s *site) dashboardOrNotFound(w http.ResponseWriter, r *http.Request) {
	slug := strings.Trim(r.URL.Path, "/")
	if id, err := uuid.Parse(slug); err == nil && !strings.Contains(slug, "/") {
		s.dashboard(w, r, id)
		return
	}
	if rest, ok := strings.CutSuffix(slug, "/summary.json"); ok {
		if id, err := uuid.Parse(rest); err == nil && !strings.Contains(rest, "/") {
			s.summary(w, r, id)
			return
		}
	}
	s.notFound(w, r)
}

func (s *site) notFound(w http.ResponseWriter, r *http.Request) {
	data := s.page(r, "404", "That page does not exist.")
	s.renderer.Render(w, http.StatusNotFound, "notfound.html", data)
}

// page builds the half of PageData every template needs.
func (s *site) page(r *http.Request, title, description string) PageData {
	return PageData{
		Title:         title,
		Description:   description,
		Path:          r.URL.Path,
		Canonical:     baseURL + r.URL.Path,
		AnalyticsID:   analyticsID,
		Authenticated: s.auth.Authenticated(r),
		Year:          time.Now().Year(),
		BaseURL:       baseURL,
		SourceURL:     sourceURL,
		OGImage:       baseURL + "/static/og/card.png",
		JSONLD:        pageGraph(title, description, baseURL+r.URL.Path),
		SiteName:      siteName,
		AuthorName:    authorName,
		Script:        s.baseScript,
		Styles:        s.baseStyles,
		Suite:         s.chrome(r),
	}
}
