// analytics.bythewood.me: self-hosted, single-operator website analytics. An
// embedded collector script writes events into SQLite, and a dashboard renders
// them as metric tiles, charts, a world map and downloadable reports.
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
	"strings"
	"sync"
	"time"

	"analytics.bythewood.me/ntfy"
	"analytics.bythewood.me/suite"
	"analytics.bythewood.me/web"
	"github.com/google/uuid"
)

// Templates are source and always ship in the binary, the Vite bundle and the
// topojson are build output and only ship in a release build.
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
// doesn't need it, so keep inline script and on* handlers out of templates.
func csp() string {
	return strings.Join([]string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self' 'unsafe-inline'",
		"img-src 'self' data:",
		"font-src 'self'",
		"connect-src 'self' https://pond.bythewood.me",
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
	geoip    *GeoIP
	ua       *UAParser
	typst    *Typst

	auth         *web.Authenticator
	collects     *limiter
	propCollects *limiter
	baseScript   string
	baseStyles   []string
	pagesScript  string
	pagesStyles  []string
	propsScript  string
	propsStyles  []string
}

// Shared with the tests, which parse them for real, since a page listed here
// with no file behind it only fails at boot and never at build.
var (
	layoutTemplates = []string{"base.html", "partials.html", "suite.html"}
	pageTemplates   = []string{
		"home.html", "documentation.html",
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

	seed := flag.Bool("seed", false, "fill a Seed Test property with realistic fake events, then exit")
	seedSessions := flag.Int("seed-sessions", 500, "sessions to generate in -seed mode")
	seedDays := flag.Int("seed-days", 60, "days to spread -seed sessions over")
	// The container HEALTHCHECK runs this since a FROM scratch image has no
	// shell for a check to call, so the binary probes itself.
	healthcheck := flag.Bool("healthcheck", false, "probe a running server on this host and exit")
	flag.Parse()

	if *healthcheck {
		if err := web.HealthCheck("http://127.0.0.1:8000/healthz", 3*time.Second); err != nil {
			return fmt.Errorf("healthcheck: %w", err)
		}
		return nil
	}

	// After the healthcheck branch so a HEALTHCHECK doesn't start a log queue
	// it will never flush.
	shipper := web.ShipLogs("analytics", web.HTTPSink())
	defer shipper.Close()

	dataDir := dir("SITE_DATA", "data")
	db, err := openDB(dataDir + "/db.sqlite3")
	if err != nil {
		return err
	}
	defer db.Close()

	ctx := context.Background()

	if *seed {
		if err := runSeed(ctx, db, *seedSessions, *seedDays); err != nil {
			return fmt.Errorf("seed: %w", err)
		}
		return nil
	}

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

	geoipPath := dataDir + "/db.mmdb"
	s := &site{
		renderer:     renderer,
		db:           db,
		dist:         dist,
		assets:       assets,
		geoip:        LoadGeoIP(geoipPath),
		ua:           NewUAParser(),
		typst:        NewTypst(),
		auth:         web.NewAuthenticator(),
		collects:     newClientLimiter(),
		propCollects: newPropertyLimiter(),
		baseScript:   assets.Script("static_src/base/index.js"),
		baseStyles:   assets.Styles("static_src/base/index.js"),
		pagesScript:  assets.Script("static_src/pages/index.js"),
		pagesStyles:  assets.Styles("static_src/pages/index.js"),
		propsScript:  assets.Script("static_src/properties/index.js"),
		propsStyles:  assets.Styles("static_src/properties/index.js"),
	}

	// Best effort in the background, since the download is large and failing
	// only costs country enrichment until the next boot.
	go func() {
		fresh, err := EnsureGeoIPDB(geoipPath)
		switch {
		case err != nil:
			slog.Info("geoip refresh skipped", slog.Any("err", err))
		case fresh:
			s.geoip.Reload()
		}
	}()

	// Cancelled on shutdown so a sweep stops between chunks instead of holding
	// the write lock while everything else drains, then waited on so the db is
	// not closed under it.
	sweepCtx, stopSweeping := context.WithCancel(context.Background())
	var sweeping sync.WaitGroup
	defer sweeping.Wait()
	defer stopSweeping()
	sweeping.Go(func() { NewSweeper(db).Run(sweepCtx) })
	if push := ntfy.New(surgeTopic, os.Getenv("NTFY_TOKEN")); push.Configured() {
		sweeping.Go(func() { NewSurgeWatcher(db, push).Run(sweepCtx) })
	} else {
		slog.Warn("no NTFY_TOKEN, traffic surges won't be pushed")
	}

	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /documentation", s.documentation)

	// Signing in happens on auth.bythewood.me. This stays so an old bookmark
	// and the "access dashboard" button both land somewhere useful.
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, web.LoginURL(r), http.StatusSeeOther)
	})

	mux.HandleFunc("GET /properties", s.auth.RequireAuth(s.properties))
	mux.HandleFunc("POST /properties", s.auth.RequireAuth(s.propertyCreate))
	mux.HandleFunc("POST /properties/{id}/delete", s.auth.RequireAuth(s.propertyDelete))
	mux.HandleFunc("POST /properties/{id}/cards", s.auth.RequireAuth(s.propertyCards))
	mux.HandleFunc("POST /properties/{id}/public", s.auth.RequireAuth(s.propertyPublic))
	mux.HandleFunc("POST /properties/{id}/goals", s.auth.RequireAuth(s.propertyGoals))

	// /collect/ is an alias for embeds that hardcoded the trailing slash, those
	// snippets live in other people's HTML.
	for _, path := range []string{"/collect", "/collect/"} {
		mux.HandleFunc("POST "+path, s.collect)
		mux.HandleFunc("OPTIONS "+path, s.collectOptions)
	}
	mux.HandleFunc("GET /static/collector.js", s.collectorScript)
	mux.HandleFunc("GET /bridge/vitals", s.bridgeVitals)

	// The mux only answers 405 by itself when nothing else matches, and the
	// "GET /" catch-all below matches every GET path there is.
	for path, allow := range map[string]string{
		"/collect":                "OPTIONS, POST",
		"/collect/":               "OPTIONS, POST",
		"/properties/{id}/delete": "POST",
		"/properties/{id}/cards":  "POST",
		"/properties/{id}/public": "POST",
		"/properties/{id}/goals":  "POST",
	} {
		mux.HandleFunc("GET "+path, methodNotAllowed(allow))
	}

	mux.HandleFunc("GET /robots.txt", robots)
	mux.HandleFunc("GET /sitemap.xml", sitemap)

	mux.Handle("GET /static/", web.Static(dist, assets))
	mux.Handle("GET /suite/state", suite.StateHandler(s.auth.Authenticated, s.suiteState))
	mux.Handle("GET /favicon.svg", suite.Favicon("analytics"))
	mux.Handle("GET /favicon.ico", suite.Favicon("analytics"))
	mux.Handle("GET /suite/", suite.Handler())

	// Per-country admin-1 topojson, generated at image build, so the filenames
	// are stable and cacheable for a year.
	mux.Handle("GET /static_maps/", http.StripPrefix("/static_maps/",
		cacheControl("public, max-age=31536000, immutable",
			web.NoDirs(http.FileServer(http.FS(mapsFS()))))))

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		// EdgeCache fills in the site policy when a handler sets no
		// Cache-Control, and the edge would then answer a liveness check out
		// of cache long after this process stopped serving.
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("ok\n"))
	})

	// Registered as "/" and not "/{id}", which would claim every one-segment
	// path and leave nothing to 404.
	mux.HandleFunc("GET /", s.dashboardOrNotFound)

	handler := web.Chain(mux,
		web.Recovered,
		web.Logged,
		web.SecurityHeaders(csp()),
		// The collector is posted to from every tracked site.
		web.SameOrigin("/collect", "/collect/"),
	)

	slog.Info("analytics serving", slog.Any("base_url", baseURL), slog.Any("property", analyticsID))
	return web.Serve(listenAddr, handler)
}

func methodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allow)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func cacheControl(value string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", value)
		next.ServeHTTP(w, r)
	})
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
		Authenticated: s.auth.Authenticated(r),
		Year:          time.Now().Year(),
		BaseURL:       baseURL,
		SourceURL:     sourceURL,
		SiteName:      siteName,
		AuthorName:    authorName,
		OGImage:       baseURL + "/static/og/card.png",
		JSONLD:        pageGraph(title, description, baseURL+r.URL.Path),
		Script:        s.baseScript,
		Styles:        s.baseStyles,
		Suite:         s.chrome(r),

		// The collector posts to whatever origin served the page, so an empty
		// server works in dev and in production alike.
		CollectorID:     analyticsID,
		CollectorServer: "",
	}
}
