package main

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
)

// whoami hands a visitor what Cloudflare already knows about them, for the
// readout on the home page. It must never be cached, or one visitor's
// address would be served to the next.
func (s *site) whoami(w http.ResponseWriter, r *http.Request) {
	h := func(k string) string { return strings.TrimSpace(r.Header.Get(k)) }
	out := map[string]string{
		"ip":      maskIP(h("Cf-Connecting-Ip")),
		"country": h("Cf-Ipcountry"),
		"city":    h("Cf-Ipcity"),
		"region":  h("Cf-Region"),
		"tz":      h("Cf-Timezone"),
		"lat":     roundCoord(h("Cf-Iplatitude")),
		"lon":     roundCoord(h("Cf-Iplongitude")),
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

// maskIP keeps the network half and drops the rest, so the readout feels
// like a partial lock and a screenshot of it identifies nobody.
func maskIP(raw string) string {
	ip, err := netip.ParseAddr(raw)
	if err != nil {
		return ""
	}
	if ip.Is4() {
		b := ip.As4()
		return strconv.Itoa(int(b[0])) + "." + strconv.Itoa(int(b[1])) + ".x.x"
	}
	parts := strings.Split(ip.StringExpanded(), ":")
	return parts[0] + ":" + parts[1] + ":x:x"
}

// roundCoord keeps one decimal, which is about a city and no closer.
func roundCoord(raw string) string {
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(f, 'f', 1, 64)
}
