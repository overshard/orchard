package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestLoadSitemapFollowsIndex(t *testing.T) {
	mux := http.NewServeMux()
	var origin string
	mux.HandleFunc("/sitemap.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <sitemap><loc>` + origin + `/pages.xml</loc></sitemap>
</sitemapindex>`))
	})
	mux.HandleFunc("/pages.xml", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>` + origin + `/a?x=1&amp;y=2</loc></url>
  <url><loc><![CDATA[` + origin + `/sitemap-guide]]></loc></url>
</urlset>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	origin = srv.URL

	got := loadSitemap(context.Background(), srv.Client(), origin, "")
	want := []string{origin + "/a?x=1&y=2", origin + "/sitemap-guide"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSitemapRootWithoutSlashCountsAsListed(t *testing.T) {
	ctx := &checkCtx{
		htmlPages:   []*Page{{URL: "https://example.com/", IsHTML: true, HTML: &ParsedHTML{}}},
		sitemapURLs: []string{"https://example.com"},
	}
	if got := checkPagesMissingFromSitemap(ctx); len(got) != 0 {
		t.Fatalf("root reported missing: %+v", got)
	}
}
