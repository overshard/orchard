package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// A crawler is a bot that says who it is in its user agent and can be checked
// against what its owner publishes, a list of ranges, a reverse DNS name that
// resolves back, or the owner's own network.
type crawler struct {
	name  string
	ua    *regexp.Regexp
	lists []string
	rdns  []string
	asns  []int
}

const googleRanges = "https://developers.google.com/static/crawling/ipranges/"

var crawlers = []crawler{
	{name: "google", ua: regexp.MustCompile(`(?i)googlebot|google-inspectiontool|googleother|storebot-google|adsbot-google|mediapartners-google|apis-google|feedfetcher-google|google-read-aloud|google-site-verification|google-cloudvertexbot|google-safety|googlemessages|google-agent|google-pinpoint|googleproducer`),
		lists: []string{googleRanges + "common-crawlers.json", googleRanges + "special-crawlers.json", googleRanges + "user-triggered-fetchers.json",
			googleRanges + "user-triggered-fetchers-google.json", googleRanges + "user-triggered-agents.json"},
		rdns: []string{".googlebot.com", ".google.com", ".gae.googleusercontent.com"}},
	{name: "bing", ua: regexp.MustCompile(`(?i)bingbot|bingpreview|msnbot|adidxbot`),
		lists: []string{"https://www.bing.com/toolbox/bingbot.json"}, rdns: []string{".search.msn.com"}},
	{name: "duckduckgo", ua: regexp.MustCompile(`(?i)duckduckbot|duckassistbot`),
		lists: []string{"https://duckduckgo.com/duckduckbot.json", "https://duckduckgo.com/duckassistbot.json"}},
	{name: "apple", ua: regexp.MustCompile(`(?i)applebot`),
		lists: []string{"https://search.developer.apple.com/applebot.json"}, rdns: []string{".applebot.apple.com"}},
	{name: "yandex", ua: regexp.MustCompile(`(?i)yandex(bot|images|mobilebot|accessibilitybot|metrika|renderresourcesbot)`),
		rdns: []string{".yandex.ru", ".yandex.net", ".yandex.com"}},
	{name: "baidu", ua: regexp.MustCompile(`(?i)baiduspider`), rdns: []string{".baidu.com", ".baidu.jp"}},
	{name: "openai", ua: regexp.MustCompile(`(?i)gptbot|oai-searchbot|chatgpt-user`),
		lists: []string{"https://openai.com/gptbot.json", "https://openai.com/searchbot.json", "https://openai.com/chatgpt-user.json"}},
	{name: "anthropic", ua: regexp.MustCompile(`(?i)claudebot|claude-user|claude-searchbot`),
		lists: []string{"https://claude.com/crawling/bots.json"}},
	{name: "perplexity", ua: regexp.MustCompile(`(?i)perplexitybot|perplexity-user`),
		lists: []string{"https://www.perplexity.ai/perplexitybot.json", "https://www.perplexity.ai/perplexity-user.json"}},
	{name: "ccbot", ua: regexp.MustCompile(`(?i)ccbot`),
		lists: []string{"https://index.commoncrawl.org/ccbot.json"}, rdns: []string{".crawl.commoncrawl.org"}},
	{name: "amazon", ua: regexp.MustCompile(`(?i)amazonbot|amzn-searchbot|amzn-user`),
		lists: []string{"https://developer.amazon.com/amazonbot/ip-addresses/", "https://developer.amazon.com/amazonbot/searchbot-ip-addresses/",
			"https://developer.amazon.com/amazonbot/live-ip-addresses/"}, rdns: []string{".crawl.amazonbot.amazon"}},
	{name: "mistral", ua: regexp.MustCompile(`(?i)mistralai-user`), lists: []string{"https://mistral.ai/mistralai-user-ips.json"}},
	{name: "meta", ua: regexp.MustCompile(`(?i)facebookexternalhit|meta-externalagent|meta-externalfetcher|meta-webindexer|meta-externalads|facebookbot`),
		asns: []int{32934}},
}

// Claude Code's WebFetch says Claude-User but runs from the user's own machine,
// so it's never in Anthropic's published ranges and isn't a fake.
var localAgents = regexp.MustCompile(`^Claude-User \(claude-code/[0-9.]+;`)

// previews fetch a link someone pasted. Nobody publishes where they come from,
// so the user agent is all there is, and they're kept apart from fakes.
var previews = regexp.MustCompile(`(?i)slackbot|slack-imgproxy|discordbot|twitterbot|linkedinbot|telegrambot|whatsapp|mastodon|iframely|embedly|redditbot|skypeuripreview|applenewsbot`)

// Crawlers knows each crawler's published ranges and remembers reverse DNS
// answers, so a check never waits on the network twice for one address.
type Crawlers struct {
	mu       sync.RWMutex
	ranges   map[string][]netip.Prefix
	whole    map[string]bool // every list of its own has loaded once
	rdns     map[netip.Addr]rdnsAnswer
	inFlight map[netip.Addr]*lookup
	looked   time.Time
	resolve  func(ctx context.Context, ip netip.Addr) rdnsAnswer
}

type rdnsAnswer struct {
	host string
	ok   bool
	at   time.Time
	keep time.Duration
}

// lookup is one reverse DNS check that every request from the address waits
// on, instead of each starting its own.
type lookup struct {
	done chan struct{}
	ans  rdnsAnswer
}

// A real answer is kept a day. A resolver that timed out or failed is asked
// again after ten minutes, so a slow PTR doesn't mark a real crawler fake for
// a whole day.
const (
	rdnsKeep    = 24 * time.Hour
	rdnsRetry   = 10 * time.Minute
	maxRDNS     = 50000
	rdnsEvicted = maxRDNS / 10
)

func NewCrawlers() *Crawlers {
	return &Crawlers{ranges: map[string][]netip.Prefix{}, whole: map[string]bool{}, rdns: map[netip.Addr]rdnsAnswer{}, inFlight: map[netip.Addr]*lookup{},
		resolve: forwardConfirmed}
}

// Classify names a crawler that checks out, fake for a claim from an address
// that isn't its owner's, preview for a link preview and none for the rest. It's
// empty, which no rule matches, until the claimed crawler's ranges have loaded.
func (c *Crawlers) Classify(ctx context.Context, ip netip.Addr, ua string, asn int) string {
	if localAgents.MatchString(ua) {
		return "none"
	}
	for i := range crawlers {
		cr := &crawlers[i]
		if !cr.ua.MatchString(ua) {
			continue
		}
		if c.verify(ctx, cr, ip, asn) {
			return cr.name
		}
		if len(cr.lists) > 0 && !c.has(cr.name) {
			return ""
		}
		return "fake"
	}
	if previews.MatchString(ua) {
		return "preview"
	}
	return "none"
}

func (c *Crawlers) has(name string) bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.ranges[name]) > 0
}

func (c *Crawlers) verify(ctx context.Context, cr *crawler, ip netip.Addr, asn int) bool {
	ip = ip.Unmap()
	if slices.Contains(cr.asns, asn) {
		return true
	}
	c.mu.RLock()
	for _, p := range c.ranges[cr.name] {
		if p.Contains(ip) {
			c.mu.RUnlock()
			return true
		}
	}
	c.mu.RUnlock()
	if len(cr.rdns) == 0 {
		return false
	}
	host, ok := c.reverse(ctx, ip)
	if !ok {
		return false
	}
	for _, suffix := range cr.rdns {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

// reverse is forward confirmed reverse DNS, a PTR whose name resolves back to
// the same address.
func (c *Crawlers) reverse(ctx context.Context, ip netip.Addr) (string, bool) {
	c.mu.Lock()
	if a, seen := c.rdns[ip]; seen && time.Since(a.at) < a.keep {
		c.mu.Unlock()
		return a.host, a.ok
	}
	l, waiting := c.inFlight[ip]
	if !waiting {
		l = &lookup{done: make(chan struct{})}
		c.inFlight[ip] = l
	}
	c.mu.Unlock()
	if waiting {
		select {
		case <-l.done:
			return l.ans.host, l.ans.ok
		case <-ctx.Done():
			return "", false
		}
	}

	// Detached from the request, since others may be waiting on the answer.
	ans := c.resolve(context.WithoutCancel(ctx), ip)
	l.ans = ans
	c.mu.Lock()
	if len(c.rdns) >= maxRDNS {
		c.evict()
	}
	c.rdns[ip] = ans
	delete(c.inFlight, ip)
	c.mu.Unlock()
	close(l.done)
	return ans.host, ans.ok
}

// evict drops answers that ran out, then the oldest, under c.mu.
func (c *Crawlers) evict() {
	now := time.Now()
	for ip, a := range c.rdns {
		if now.Sub(a.at) >= a.keep {
			delete(c.rdns, ip)
		}
	}
	if len(c.rdns) < maxRDNS {
		return
	}
	ats := make([]time.Time, 0, len(c.rdns))
	for _, a := range c.rdns {
		ats = append(ats, a.at)
	}
	slices.SortFunc(ats, func(a, b time.Time) int { return a.Compare(b) })
	cut := ats[rdnsEvicted]
	for ip, a := range c.rdns {
		if !a.at.After(cut) {
			delete(c.rdns, ip)
		}
	}
}

func forwardConfirmed(ctx context.Context, ip netip.Addr) rdnsAnswer {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var r net.Resolver
	ans := rdnsAnswer{at: time.Now(), keep: rdnsKeep}
	names, err := r.LookupAddr(ctx, ip.String())
	if err != nil {
		if !notFound(err) {
			ans.keep = rdnsRetry
		}
		return ans
	}
	for _, n := range names {
		n = strings.ToLower(strings.TrimSuffix(n, "."))
		addrs, err := r.LookupNetIP(ctx, "ip", n)
		if err != nil {
			if !notFound(err) {
				ans.keep = rdnsRetry
			}
			continue
		}
		for _, back := range addrs {
			if back.Unmap() == ip {
				ans.host, ans.ok, ans.keep = n, true, rdnsKeep
				return ans
			}
		}
	}
	return ans
}

func notFound(err error) bool {
	var de *net.DNSError
	return errors.As(err, &de) && de.IsNotFound
}

var prefixField = regexp.MustCompile(`ipv[46]Prefix\\?"?\s*:\s*\\?"([0-9a-fA-F.:/]+)`)

// refresh fetches every list, or only the ones named. Amazon's are HTML with
// the JSON inside, so the prefixes are pulled out by pattern instead of parsed,
// which reads both. A list that fails keeps its last good ranges.
func (c *Crawlers) refresh(only ...string) {
	client := &http.Client{Timeout: 30 * time.Second}
	for _, cr := range crawlers {
		if len(cr.lists) == 0 || len(only) > 0 && !slices.Contains(only, cr.name) {
			continue
		}
		var got []netip.Prefix
		failed := false
		for _, u := range cr.lists {
			req, _ := http.NewRequest(http.MethodGet, u, nil)
			req.Header.Set("User-Agent", "gate.bythewood.me crawler list check")
			resp, err := client.Do(req)
			if err != nil {
				failed = true
				slog.Info("crawler list", slog.String("url", u), slog.Any("err", err))
				continue
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				failed = true
				slog.Info("crawler list", slog.String("url", u), slog.Int("status", resp.StatusCode))
				continue
			}
			for _, m := range prefixField.FindAllSubmatch(body, -1) {
				if p, err := netip.ParsePrefix(string(m[1])); err == nil {
					got = append(got, p.Masked())
				} else if a, err := netip.ParseAddr(string(m[1])); err == nil {
					got = append(got, netip.PrefixFrom(a, a.BitLen()))
				}
			}
		}
		c.mu.Lock()
		if len(got) > 0 && (!failed || len(got) >= len(c.ranges[cr.name])) {
			c.ranges[cr.name] = got
		}
		c.whole[cr.name] = c.whole[cr.name] || !failed && len(got) > 0
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.looked = time.Now()
	c.mu.Unlock()
}

// Missing names the crawlers with a list that hasn't loaded since gate started,
// and says when the lists were last asked for.
func (c *Crawlers) Missing() ([]string, time.Time) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []string
	for _, cr := range crawlers {
		if len(cr.lists) > 0 && !c.whole[cr.name] {
			out = append(out, cr.name)
		}
	}
	return out, c.looked
}

// refreshFor fetches every list and then, until day has passed, the ones that
// failed again after a wait that starts at first and doubles.
func (c *Crawlers) refreshFor(day, first time.Duration) {
	next := time.Now().Add(day)
	c.refresh()
	for wait := first; time.Until(next) > wait; wait *= 2 {
		missing, _ := c.Missing()
		if len(missing) == 0 {
			break
		}
		time.Sleep(wait)
		c.refresh(missing...)
	}
	time.Sleep(time.Until(next))
}
