package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/miekg/dns"
)

// The wg0 front answers plain DNS for my devices on the private WireGuard
// network. It needs no token or TLS, since WireGuard encrypts the lookup and
// only lets a device send from its own address, so the address says which
// device is asking. compose publishes it on the VPS's wg0 address alone.
const (
	wgListen = ":8053"
	// wgUDP is the most that fits one packet inside wg0's MTU of 1220.
	wgUDP      = 1180
	wgInflight = 256
)

var wgNet = netip.MustParsePrefix("10.77.0.0/24")

type wgFront struct {
	appURL string
	http   *http.Client
	sem    chan struct{}
}

func newWgFront(app string) *wgFront {
	return &wgFront{
		appURL: app, sem: make(chan struct{}, wgInflight),
		http: &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 64, IdleConnTimeout: 90 * time.Second}},
	}
}

func runWg() error {
	pc, err := net.ListenPacket("udp4", wgListen)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", wgListen)
	if err != nil {
		return err
	}
	f := newWgFront(appURL)
	errs := make(chan error, 3)
	go func() { errs <- (&dns.Server{PacketConn: pc, Handler: f}).ActivateAndServe() }()
	go func() { errs <- (&dns.Server{Listener: ln, Handler: f}).ActivateAndServe() }()
	go func() {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /healthz", healthz)
		errs <- http.ListenAndServe("127.0.0.1:8000", mux)
	}()
	slog.Info("wg0 front listening", slog.String("addr", wgListen))
	return <-errs
}

func (f *wgFront) ServeDNS(w dns.ResponseWriter, req *dns.Msg) {
	ap, err := netip.ParseAddrPort(w.RemoteAddr().String())
	if err != nil || !wgNet.Contains(ap.Addr().Unmap()) {
		return
	}
	_, udp := w.RemoteAddr().(*net.UDPAddr)
	code := dns.RcodeServerFailure
	select {
	case f.sem <- struct{}{}:
		defer func() { <-f.sem }()
		var resp *dns.Msg
		if resp, code = f.ask(ap.Addr().Unmap(), req); resp != nil {
			if udp {
				resp.Truncate(udpSize(req))
			}
			_ = w.WriteMsg(resp)
			return
		}
	default:
	}
	_ = w.WriteMsg(new(dns.Msg).SetRcode(req, code))
}

func udpSize(req *dns.Msg) int {
	o := req.IsEdns0()
	if o == nil {
		return dns.MinMsgSize
	}
	return min(max(int(o.UDPSize()), dns.MinMsgSize), wgUDP)
}

// ask hands a query to the app. An address no device has is refused.
func (f *wgFront) ask(ip netip.Addr, req *dns.Msg) (*dns.Msg, int) {
	raw, err := req.Pack()
	if err != nil {
		return nil, dns.RcodeFormatError
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, f.appURL+"/internal/query", bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/dns-message")
	r.Header.Set("X-Dns-Key", bridgeKey)
	r.Header.Set("X-Dns-Wg", ip.String())
	res, err := f.http.Do(r)
	if err != nil {
		return nil, dns.RcodeServerFailure
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusForbidden {
		return nil, dns.RcodeRefused
	}
	out, err := io.ReadAll(io.LimitReader(res.Body, maxMsg))
	m := new(dns.Msg)
	if res.StatusCode != http.StatusOK || err != nil || m.Unpack(out) != nil {
		return nil, dns.RcodeServerFailure
	}
	return m, dns.RcodeSuccess
}

// wgAddr tidies a typed wg0 address. Empty is fine, and ok is false for
// anything that isn't a device's address there.
func wgAddr(s string) (addr string, ok bool) {
	if s == "" {
		return "", true
	}
	ip, err := netip.ParseAddr(s)
	if err != nil || !wgNet.Contains(ip) || ip == wgNet.Addr() || ip == wgNet.Addr().Next() {
		return "", false
	}
	return ip.String(), true
}
