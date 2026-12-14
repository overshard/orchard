package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

// SiteDot is one entry in the footer's ls, State is up, down or unknown.
type SiteDot struct {
	Name  string
	Href  string
	State string
}

type footerSite struct {
	Name      string
	Host      string
	Container string
}

var footerSites = []footerSite{
	{"blog", "blog.bythewood.me", ""},
	{"portfolio", "isaacbythewood.com", "orchard-isaacbythewood"},
	{"pond", "pond.bythewood.me", "orchard-pond"},
	{"dash", "dash.bythewood.me", "orchard-dash"},
	{"status", "status.bythewood.me", "orchard-status"},
	{"analytics", "analytics.bythewood.me", "orchard-analytics"},
	{"repos", "repos.bythewood.me", "orchard-repos"},
	{"logging", "logging.bythewood.me", "orchard-logging"},
	{"cron", "cron.bythewood.me", "orchard-cron"},
	{"llm", "llm.bythewood.me", "orchard-llm"},
	{"dns", "dns.bythewood.me", "orchard-dns"},
	{"gate", "gate.bythewood.me", "orchard-gate"},
}

const uptimeEvery = 2 * time.Minute

var uptimeClient = &http.Client{
	Timeout:       3 * time.Second,
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type uptime struct {
	mu   sync.RWMutex
	dots []SiteDot
}

func newUptime() *uptime {
	u := &uptime{}
	for _, fs := range footerSites {
		state := "unknown"
		if fs.Container == "" {
			state = "up"
		}
		u.dots = append(u.dots, SiteDot{Name: fs.Name, Href: "https://" + fs.Host + "/", State: state})
	}
	return u
}

// Dots is nil safe so a test can build a site without starting the prober.
func (u *uptime) Dots() []SiteDot {
	if u == nil {
		return nil
	}
	u.mu.RLock()
	defer u.mu.RUnlock()
	return u.dots
}

func (u *uptime) run(ctx context.Context) {
	u.check(ctx)
	t := time.NewTicker(uptimeEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			u.check(ctx)
		}
	}
}

func (u *uptime) check(ctx context.Context) {
	dots := make([]SiteDot, len(footerSites))
	var wg sync.WaitGroup
	for i, fs := range footerSites {
		dots[i] = SiteDot{Name: fs.Name, Href: "https://" + fs.Host + "/", State: "up"}
		if fs.Container == "" {
			continue
		}
		wg.Go(func() {
			dots[i].State = probeHealth(ctx, "http://"+fs.Container+":8000/healthz")
		})
	}
	wg.Wait()

	u.mu.Lock()
	u.dots = dots
	u.mu.Unlock()
}

// probeHealth asks over the Docker bridge, since the public /healthz can come
// out of Cloudflare's cache after the origin stops. Outside the container the
// names don't resolve, so a dev run reads unknown instead of down.
func probeHealth(ctx context.Context, url string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "unknown"
	}
	req.Header.Set("User-Agent", "blog.bythewood.me footer")
	resp, err := uptimeClient.Do(req)
	if err != nil {
		if _, ok := errors.AsType[*net.DNSError](err); ok {
			return "unknown"
		}
		return "down"
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "down"
	}
	return "up"
}
