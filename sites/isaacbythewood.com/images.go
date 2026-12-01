package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"os"
	"strconv"
	"strings"
)

// images.json is read here and by frontend/scripts/images.js, which generates
// the files, so the page can't reference a width that was never built.
//
//go:embed images.json
var imagesJSON []byte

type imageSpec struct {
	Format        string         `json:"format"`
	Hero          string         `json:"hero"`
	CardWidths    []int          `json:"cardWidths"`
	LightboxWidth int            `json:"lightboxWidth"`
	HeroWidth     int            `json:"heroWidth"`
	ZoomWidth     int            `json:"zoomWidth"`
	Quality       map[string]int `json:"quality"`
	Avatar        struct {
		Width   int `json:"width"`
		Quality int `json:"quality"`
	} `json:"avatar"`
}

var images = loadImageSpec()

func loadImageSpec() imageSpec {
	var s imageSpec
	if err := json.Unmarshal(imagesJSON, &s); err != nil {
		slog.Error("parse images.json", slog.Any("err", err))
		os.Exit(1)
	}
	if s.Format == "" || len(s.CardWidths) == 0 {
		slog.Error("images.json is missing format or cardWidths")
		os.Exit(1)
	}
	// Every width the templates can ask for needs a quality, since the
	// generator reads the same map and would skip it silently.
	for _, w := range append(append([]int{}, s.CardWidths...), s.LightboxWidth, s.HeroWidth, s.ZoomWidth) {
		if _, ok := s.Quality[strconv.Itoa(w)]; !ok {
			slog.Error("images.json: no quality for width", slog.Any("width", w))
			os.Exit(1)
		}
	}
	return s
}

func pourURL(number string, width int) string {
	return fmt.Sprintf("/static/images/art/acrylic-pours/%s-%d.%s", number, width, images.Format)
}

// pourSrcset builds the candidate list. template.Srcset keeps html/template
// from mangling the comma-separated descriptors.
func pourSrcset(number string, widths ...int) template.Srcset {
	parts := make([]string, 0, len(widths))
	for _, w := range widths {
		parts = append(parts, fmt.Sprintf("%s %dw", pourURL(number, w), w))
	}
	return template.Srcset(strings.Join(parts, ", "))
}

// heroURL is the hero at the lightbox width, encoded at the hero's lower
// quality since the home page shows it under a dark layer.
func heroURL() string {
	return fmt.Sprintf("/static/images/art/acrylic-pours/%s-hero-%d.%s", images.Hero, images.LightboxWidth, images.Format)
}

func avatarURL() string {
	return fmt.Sprintf("/static/images/avatar.%s", images.Format)
}

// Swatch is one colour in a pour's key, with the share of the pour it covers.
type Swatch struct {
	Hex   string  `json:"hex"`
	Share float64 `json:"share"`
}

// PourMeta is what the image step measured from each scan.
type PourMeta struct {
	W       int      `json:"w"`
	H       int      `json:"h"`
	Palette []Swatch `json:"palette"`
}

// loadPourMeta reads pours.json from the build. A missing file only costs the
// colour keys and scan sizes, so it's logged instead of stopping the site.
func loadPourMeta(dist fs.FS) map[string]PourMeta {
	meta := map[string]PourMeta{}
	b, err := fs.ReadFile(dist, "images/art/acrylic-pours/pours.json")
	if err == nil {
		err = json.Unmarshal(b, &meta)
	}
	if err != nil {
		slog.Info("pour metadata", slog.Any("err", err))
	}
	return meta
}
