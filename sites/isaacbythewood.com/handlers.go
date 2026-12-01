package main

import (
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"isaacbythewood.com/web"
)

// PageData is everything base.html and one page template need.
type PageData struct {
	Title       string
	Description string
	Canonical   string
	ThemeColor  string

	OGImage string
	JSONLD  template.JS
	Page    string
	Num     string
	Label   string
	Next    NavPage

	Script   string
	Styles   []string
	NavPages []NavPage
	TopLinks []TopLink

	// This site's own source, status and analytics, for the menu.
	Self       Health
	Readings   []Reading
	SelfSource string

	HeroSrc    string
	HeroSrcset template.Srcset
	PlateSrc   string

	Latest     *LatestPost
	Featured   []TileView
	Rest       []TileView
	Tape       []TapeLine
	Stats      CodeStats
	Archived   []ProjectView
	Pours      []PourView
	Generative []Generative

	Resume    *Resume
	ResumePDF string
}

type TileView struct {
	Site
	Health Health
}

// TapeLine is one row of the commit tape, the latest commit under one site.
type TapeLine struct {
	SHA, Where, Message, Age string
	when                     time.Time
	more                     int
}

type CodeStats struct {
	Sites, Commits int
}

type ProjectView struct {
	Project
	URL string
}

// PourView carries a whole size ladder instead of one path so a phone
// rendering a card at 380px doesn't download the widest scan.
type PourView struct {
	Pour
	Plate       string
	CardSrc     string // fallback for browsers without srcset
	CardSrcset  template.Srcset
	LightboxSrc string
	ZoomSrc     string
	Meta        PourMeta
}

type site struct {
	renderer *web.Renderer
	commits  *CommitCache
	probes   *ProbeCache
	latest   *LatestCache
	stats    *StatsCache
	pourMeta map[string]PourMeta
	// Resolves Next.js era /_next/image requests onto the built files.
	nextImages *nextImageIndex
	script     string
	styles     []string
	cv         Resume
}

func (s *site) page(name, title, description string) PageData {
	fullTitle := siteTitle
	switch {
	case name == "index":
		fullTitle = siteTitle + " · " + title
	case title != "":
		fullTitle = title + " · " + siteTitle
	}
	if description == "" {
		description = siteDesc
	}

	href := "/" + name
	if name == "index" {
		href = "/"
	}
	num, label := "000", strings.ToUpper(title)
	next := navPages[0]
	for i, p := range navPages {
		if p.Href == href {
			num, label = p.Num, strings.ToUpper(p.Title)
			next = navPages[(i+1)%len(navPages)]
		}
	}

	canonical := baseURL
	var crumbs []NavPage
	if href != "/" {
		canonical = baseURL + href
		for _, p := range navPages {
			if p.Href == href {
				crumbs = append(crumbs, p)
			}
		}
	}

	return PageData{
		Title:       fullTitle,
		Description: description,
		Canonical:   canonical,
		ThemeColor:  themeColor,
		Page:        name,
		Num:         num,
		Label:       label,
		Next:        next,
		Script:      s.script,
		Styles:      s.styles,
		NavPages:    navPages,
		TopLinks:    topLinks,
		Self:        s.probes.Health("isaacbythewood.com"),
		Readings:    s.stats.Readings(),
		SelfSource:  reposURL + "/tree/main/sites/isaacbythewood.com",
		HeroSrc:     heroURL(),
		OGImage:     baseURL + "/static/og/card.png",
		JSONLD:      pageGraph(fullTitle, description, canonical, crumbs),
	}
}

func (s *site) home(w http.ResponseWriter, r *http.Request) {
	// "/" matches everything, so an unmatched path lands here and would answer
	// 200. An explicit check also covers rendering the 404 page.
	if r.URL.Path != "/" {
		s.notFound(w, r)
		return
	}

	data := s.page("index", "Senior Solutions Architect", "")
	if post, ok := s.latest.Get(); ok {
		data.Latest = &post
	}
	// Full-bleed 100vw, so it's the one image with a HeroWidth candidate.
	card := images.CardWidths[len(images.CardWidths)-1]
	data.HeroSrcset = template.Srcset(fmt.Sprintf("%s %dw, %s %dw, %s %dw",
		pourURL(images.Hero, card), card,
		heroURL(), images.LightboxWidth,
		pourURL(images.Hero, images.HeroWidth), images.HeroWidth))
	s.renderer.Render(w, http.StatusOK, "index.html", data)
}

func (s *site) about(w http.ResponseWriter, r *http.Request) {
	data := s.page("about", "About", "A brief professional history of myself.")
	data.Resume = &s.cv
	data.ResumePDF = resumePDF
	data.PlateSrc = pourURL("003", images.CardWidths[len(images.CardWidths)-1])
	s.renderer.Render(w, http.StatusOK, "about.html", data)
}

func (s *site) code(w http.ResponseWriter, r *http.Request) {
	data := s.page("code", "Code", "Fifteen sites on one small server, what each one does and how.")

	byName := map[string]TileView{}
	for _, site := range sites {
		h := s.probes.Edge()
		if site.Visit != "" {
			h = s.probes.Health(site.Name)
			data.Stats.Sites++
		}
		byName[site.Name] = TileView{Site: site, Health: h}
	}
	for _, name := range featured {
		data.Featured = append(data.Featured, byName[name])
	}
	for _, site := range sites {
		if !slices.Contains(featured, site.Name) {
			data.Rest = append(data.Rest, byName[site.Name])
		}
	}

	data.Tape = s.tape(time.Now())
	if len(data.Tape) > 8 {
		data.Tape = data.Tape[:8]
	}
	data.Stats.Commits = s.commits.Total()
	for _, project := range projects {
		data.Archived = append(data.Archived, ProjectView{
			Project: project,
			URL:     "https://github.com/" + githubUser + "/" + project.Slug,
		})
	}

	s.renderer.Render(w, http.StatusOK, "code.html", data)
}

// tape is the latest commit under each site, newest first, with a commit
// that touched several sites shown once.
func (s *site) tape(now time.Time) []TapeLine {
	var lines []TapeLine
	seen := map[string]int{}
	for _, site := range sites {
		c, ok := s.commits.Get(site.SourcePath())
		if !ok {
			continue
		}
		if i, dup := seen[c.SHA]; dup {
			lines[i].more++
			continue
		}
		seen[c.SHA] = len(lines)
		when, err := time.Parse(time.RFC3339, c.Date)
		if err != nil {
			continue
		}
		lines = append(lines, TapeLine{SHA: c.SHA, Where: site.SourcePath(), Message: c.Message, Age: age(now.Sub(when)), when: when})
	}
	for i := range lines {
		if lines[i].more > 0 {
			lines[i].Where += fmt.Sprintf(" +%d", lines[i].more)
		}
	}
	slices.SortStableFunc(lines, func(a, b TapeLine) int { return b.when.Compare(a.when) })
	return lines
}

func age(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(1, int(d.Minutes())))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func (s *site) art(w http.ResponseWriter, r *http.Request) {
	data := s.page("art", "Art", "Seven acrylic pours and three canvases that draw themselves.")

	data.Pours = make([]PourView, 0, len(pours))
	for _, pour := range pours {
		data.Pours = append(data.Pours, PourView{
			Pour:        pour,
			Plate:       plateNumeral(pour.Number),
			CardSrc:     pourURL(pour.Number, images.CardWidths[0]),
			CardSrcset:  pourSrcset(pour.Number, images.CardWidths...),
			LightboxSrc: pourURL(pour.Number, images.LightboxWidth),
			ZoomSrc:     pourURL(pour.Number, images.ZoomWidth),
			Meta:        s.pourMeta[pour.Number],
		})
	}
	data.Generative = generative

	s.renderer.Render(w, http.StatusOK, "art.html", data)
}

func (s *site) contact(w http.ResponseWriter, r *http.Request) {
	data := s.page("contact", "Contact", "How to get in contact with me.")
	data.PlateSrc = pourURL("004", images.CardWidths[0])
	s.renderer.Render(w, http.StatusOK, "contact.html", data)
}

func (s *site) notFound(w http.ResponseWriter, r *http.Request) {
	data := s.page("notfound", "Not found", "That page does not exist.")
	// A 404 has no URL of its own to name as canonical.
	data.Canonical = ""
	s.renderer.Render(w, http.StatusNotFound, "notfound.html", data)
}

func redirectTo(target string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusMovedPermanently)
	}
}

func (s *site) robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nDisallow:\n\nSitemap: %s/sitemap.xml\n", baseURL)
}

func (s *site) sitemap(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` + "\n")
	for _, page := range navPages {
		loc := baseURL
		if page.Href != "/" {
			loc += page.Href
		}
		fmt.Fprintf(&b, "  <url><loc>%s</loc></url>\n", loc)
	}
	fmt.Fprintf(&b, "  <url><loc>%s/resume</loc></url>\n", baseURL)
	b.WriteString("</urlset>\n")

	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write([]byte(b.String()))
}

func (s *site) manifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/manifest+json")
	fmt.Fprintf(w, `{
  "name": %q,
  "short_name": %q,
  "background_color": %q,
  "display": "standalone",
  "scope": "/",
  "start_url": "/",
  "icons": [
    {
      "src": "/static/images/favicon.png",
      "type": "image/png",
      "sizes": "512x512"
    }
  ],
  "theme_color": %q
}
`, siteTitle, siteTitle, themeColor, themeColor)
}

// Thousands get a comma, the way the counter renders them once it lands.
func (c CodeStats) CommitsText() string {
	n := strconv.Itoa(c.Commits)
	for i := len(n) - 3; i > 0; i -= 3 {
		n = n[:i] + "," + n[i:]
	}
	return n
}
