# CLAUDE.md

Guidance for Claude Code (claude.ai/code) and for anyone else working in this
repository. Start with `README.md`, this file is the working detail behind it.

**Anything visual is in `DESIGN.md`, and that file is the authority.** The
palette, the type, the grid, the home page skeleton and its word budget, and the
rules that are easy to get wrong all live there. Read it before touching a
template or a stylesheet, and update it in the same commit when a design
decision changes. The tool sites share their look through `suite/`, a package
copied into each the way `web/` is.

## What this is

One repo for every site Isaac Bythewood runs, plus the shared Cloudflare Tunnel
and Caddy that front them. Every site is Go, and all of them are served from a small VPS behind a
tunnel with no public web ports.

| Directory | What it serves |
|---|---|
| `sites/isaacbythewood.com/` | Portfolio. Animation heavy, framework free, no third party Go dependency |
| `sites/blog.bythewood.me/` | Markdown blog. A PDF and a social card per post, and an Atom feed |
| `sites/analytics.bythewood.me/` | Self hosted analytics. SQLite, GeoIP, Typst PDF reports, and an ntfy alert when real people arrive in unusual numbers |
| `sites/status.bythewood.me/` | Self hosted uptime monitoring. SQLite, a daily audit in plain Go, crawler, and real visitor vitals read from analytics |
| `sites/logging.bythewood.me/` | Self hosted log aggregation. Every other site ships its slog records here. SQLite, retention and rollups, Typst PDF reports |
| `sites/repos.bythewood.me/` | Self hosted git remote. Push to it over HTTPS with a token, and it mirrors the GitHub account as a backup. Everything git is a subprocess |
| `sites/dash.bythewood.me/` | Dashboard. Markets off Yahoo, a markets line and a news summary Claude Haiku writes four times a day, Hacker News and Lobsters, the weather, and whether the other sites are answering. One poller, server sent events out, no database |
| `sites/auth.bythewood.me/` | The front door. One account, a six digit code pushed over ntfy, and an opaque session every other site checks against it |
| `sites/llm.bythewood.me/` | The model gateway. Claude Haiku behind an API key, with a monthly budget it enforces and every prompt and completion logged unless the caller marks the call incognito |
| `sites/mcp.bythewood.me/` | Every tool, read only, as one MCP server. OAuth signs an agent in through auth, which mints it a session of its own, and each tool is read over the bridge as that session. SQLite for grants and tokens |
| `sites/gate.bythewood.me/` | The firewall. Caddy asks it about every request with `forward_auth`, and its rules, bans and proof of work page change live from its page or from proposals over mcp. SQLite, with the rules in memory |
| `sites/cron.bythewood.me/` | My calendar. Events, todos, birthdays, holidays and shifts on a month view with quick add in plain words, alerts pushed over the `reminders` ntfy topic, and scheduled checks the model runs through llm. Pages and a JSON API, all on the Eastern clock. SQLite |
| `sites/dns.bythewood.me/` | A private resolver for my own devices. DNS over TLS on 853 and DNS over HTTPS with a token per device, hagezi blocklists, a log of every lookup, and unbound recursing behind it. SQLite |
| `sites/pass.bythewood.me/` | A password server for my own devices. Vaultwarden answers the Bitwarden apps from `orchard-pass-vw`, and the page reads its database for sign ins, failures and devices and pushes anything odd. Vaultwarden's SQLite |
| `sites/pond.bythewood.me/` | A virtual pet game where every visitor gets a frog of their own. No accounts, a frog is kept by six words in a host only cookie and stored as an HMAC under a pepper in `.env`. SQLite, with every rule and every clock on the server |
| `sites/work.bythewood.me/` | A pretend remote desktop where AI agents work an office job. One page with every window drawn and driven in the browser, no data and nothing stored |
| `sites/browser.bythewood.me/` | A Brave for an agent to drive. Brave and KasmVNC run in `orchard-browser-vnc` on a network of their own, the page checks the session and proxies the viewer, and the agent's container reaches DevTools on that network. No database, the profile is a volume |
| `edge/` | The shared `cloudflared` tunnel, the Caddy that reverse proxies to each site, and the ntfy every alert is published to |

## The one structural rule

**Every site is its own Go module and owns its own copy of `web/`.**

There is no module at the repo root. `go.work` is for the editor and nothing
depends on it. The Makefile exports `GOWORK=off`, since under a workspace every
site resolves to the newest version any site uses and tests would run against
deps the image doesn't ship. Each site builds standalone:

```sh
cd sites/blog.bythewood.me && GOWORK=off go build ./...
```

and its Docker build context is that directory alone, so a site is a folder you
can copy into its own repository.

`web/` is the small HTTP layer every site needs: the Vite manifest reader,
request logging, panic recovery, security headers, the static and edge cache
policies, graceful shutdown, `shipper.go`, the tee handler that copies every log
record to logging.bythewood.me, and `session.go`, which asks auth.bythewood.me
whether the cookie on a request is a live session.

**A fix in `web/` has to be made ten times.** Do not add a shared parent module
to avoid it. Every file in `web/` is byte identical in every site that has it,
and `make check` fails naming the file and the sites when one drifts. The two
exceptions are `server.go`, which comes in four variants (the common one, the
one with no write bound that llm uses for its streams, and dash's
and repos' own), and `README.md`, which is written for its site.

`suite/` is the look the tool sites share, a stylesheet, the Geist fonts, the
header and status line templates and the spark drawing, served by each site
under `/suite/`. It is byte identical wherever it is, and so is `suite/files/`.

Two smaller packages are shared the same way. `guard/`, in dash, paces
the calls to somebody else's server, keeps a budget per window and opens a
breaker when the far end says no, with each site's numbers in a `Policy` and its
state behind a `Store`. `ntfy/`, in status, logging, auth, analytics, llm, cron and pass,
publishes an alert. Both are byte identical wherever they are, with no exceptions, and `make
check` holds them to it the same way it holds `web/`, so a fix to either is made
in every site that carries it. Most Dockerfiles copy the build stage by name, so
a site taking one up needs its `COPY` line or the image fails to build.

## Commands

From the repo root:

```sh
make install                         once per machine: tunnel, secrets, containers, alerts
make up                              edge, then every site, idempotent and the repair command
make deploy SITE=blog.bythewood.me   rebuild one site and replace it
make doctor                          tunnel, network, containers, and the data volumes
make down                            stop everything

make run SITE=blog.bythewood.me      vite watch + go run
make build SITE=blog.bythewood.me
make check                           gofmt, shared copy drift, the template, voice, vet, govulncheck and build
make test                            every site's tests, including its own web/ copy
make deps                            update every site's direct Go modules together
make new SITE=notes.bythewood.me     a new site from template/, ready to run
```

There is no default `SITE`, so a bare `make deploy` cannot replace the wrong
one. `up` does not pass `--build`, so it starts what is missing and reuses
existing images, which makes it both safe on a healthy system and the repair
command on a broken one, and `deploy` is the only thing that rebuilds. `deploy`
and `edge` take a lock in `/tmp/orchard-build.lock` so only one build runs at a
time, and a deploy where any container comes up unhealthy puts the site back on the images it
had, which it keeps tagged `:prev`. After a good deploy both prune untagged
images and cap the build cache at 3GB, but an old base image pinned by digest
isn't untagged, so remove it by hand after bumping a pin. Each site
has `run`, `build` and `clean` in its own `Makefile`, but no `serve` target,
since `go run .` without Vite leaves no manifest and that is fatal.

`make new` copies `template/` into `sites/<hostname>/`, takes `web/` from
isaacbythewood.com rather than keeping a copy in the template, adds the site to
`go.work`, and prints the edge changes still to make, which it leaves alone. It
refuses a directory that exists or a first label another site already has,
since that label is the container name. `make check` scaffolds the template
into a temporary directory and builds and tests it, so it can't quietly rot.

## Conventions that will bite you

**Port 8000, everywhere.** Every container listens on 8000 internally, in dev
and in prod, and no web port is published. `cloudflared` terminates the
tunnel and hands plain HTTP to Caddy, which reverse proxies to each app by
container name on the `orchard-edge` network. The one other port in the repo is
`orchard-logging:9001`, a plain TCP socket Caddy writes its access log to,
reachable on the bridge and nowhere else.

**One host port is published to the internet, 853 for DNS over TLS.** `orchard-dns-dot` holds
the certificate and nothing else, refuses any name without a device token at
the handshake and hands each query to `orchard-dns` over the bridge, since the
tunnel only carries HTTP. It's IPv4 only so Docker keeps the client's address.
Docker's published ports skip ufw, so a port published anywhere else here is
open to the internet whatever ufw says, and `make check` fails on one. The
exception is `orchard-dns-wg`, plain DNS for my devices on `10.77.0.1:53`, the
VPS's `wg0` address. WireGuard ties an address to a device's key, so the source
address says which device is asking, and one no device has is refused.

**Everything is named `orchard-<first label>`.** `orchard-caddy` and
`orchard-cloudflared` for the edge, then `orchard-blog`, `orchard-analytics`,
`orchard-status`, `orchard-isaacbythewood`, `orchard-logging`, `orchard-repos`,
`orchard-auth`, `orchard-llm`, `orchard-mcp`, `orchard-gate`, `orchard-cron`, `orchard-pond`, `orchard-work`,
`orchard-dns`, `orchard-pass` and `orchard-pass-vw`, `orchard-browser` and `orchard-browser-vnc`, and `orchard-dash`, plus an `orchard-<label>-data` volume for each site with
SQLite. Every container is on `orchard-edge` except Vaultwarden, which sits on
`orchard-pass` with only Caddy and the pass page, and the edge compose
creates that network, and Brave, which sits on `orchard-browser` with only its
page and the agent's container. One prefix, so `docker ps --filter name=orchard` is the whole system
and the Makefile derives a container name from a site directory without a
lookup table.

**Container names are baked in wherever they're used.**
`edge/caddy/Caddyfile` reverse-proxies to each site and writes its access log to
`tcp/orchard-logging:9001`, `sites/isaacbythewood.com/site.go` fetches
`http://orchard-blog:8000/latest.json` for the latest-posts panel,
`web/shipper.go` in every site posts to `http://orchard-logging:8000/ingest`,
`web/session.go` in every site asks `http://orchard-auth:8000/verify`,
`ntfy/ntfy.go` in every site that pushes publishes to `http://orchard-ntfy:8000`,
`sites/status.bythewood.me/realusers.go` reads `http://orchard-analytics:8000/bridge/vitals`,
`sites/dash.bythewood.me/systems.go` reads `http://orchard-logging:8000/aggregate`
and probes every other site at `http://orchard-<label>:8000/healthz`, and
`sites/pond.bythewood.me/day.go` reads
`http://orchard-dash:8000/api/state`. None of those reads the name at runtime,
so renaming a container means rebuilding Caddy, the portfolio and every site,
not just editing a compose file. No SQLite database refers to a container name.

**`orchard-llm` is the exception.** dash, pond and cron reach the gateway through
`LLM_URL`, which compose sets and which falls back to that name, so it's the
only one a dev run can point somewhere else without a rebuild.

**Alerts leave through ntfy in the edge, and reading them is authenticated.**
status, logging, analytics and llm publish to the `alerts` topic, cron to
`reminders` and auth to `auth`,
all to `http://orchard-ntfy:8000` on the bridge with a write-only token from
each site's `.env`, and reading is over the tunnel at `ntfy.bythewood.me` with a
read-only account. There are three accounts, not two: `orchard-auth` writes the
auth topic and nothing else, because the token in status' and logging' `.env`
files can publish to their topics and sharing it would let a copy of either mint
its own login codes. Two fences hold, ntfy runs `auth-default-access: deny-all`
and decides who may publish, and Caddy refuses every publish route on the public
hostname, so the write token on its own gets an outsider nowhere. ntfy has no
source-based ACL, which is why that second fence has to live at the edge.
`make ntfy` creates the accounts and `make ntfy-token` mints the token.

**The Caddy publish fence has to stay a denylist.** Blocking `POST` is not
enough, because ntfy publishes over GET too: `/<topic>/publish`, `/send` and
`/trigger` all publish with no body, and `POST /` publishes with the topic in a
JSON body, all confirmed against the running container. A rule blocking
`POST /<topic>` leaks three ways.

**Cloudflare bounds what you can push to repos and nothing here can raise it.**
It rejects any proxied request body over 100MB on Free and Pro, and a tunnel
hostname has to stay proxied because `<uuid>.cfargotunnel.com` is not publicly
routable and a DNS-only record would resolve to nothing. `http.postBuffer` does
not help either, git's own documentation says raising it only disables chunked
encoding for servers that cannot handle it. Everyday pushes send new objects
only and are kilobytes, so this bites once per repository, on the first push.
Two ways past it, in order of least effort:

1. **Seed over the Docker bridge.** From a container on `orchard-edge`, push to
   `http://orchard-repos:8000/<name>.git`. Cloudflare is not in the path.
2. **Push in slices,** which works from anywhere:
   `git log --oneline --reverse main | awk 'NR % 500 == 0' | cut -d' ' -f1 | while read sha; do git push origin +$sha:refs/heads/main; done`
   then a final `git push origin main`.

The repository page meters each repo against the limit and names which route to
use once one is over it. `orchard` itself packs to about 100.4MiB, which is over
the limit, so a first push or a reseed of it to repos has to go over the bridge.

**Secrets are a `.env` beside each site's compose file.** Compose reads it
because that directory is the project directory, so nothing is exported in a
shell and nothing is forwarded through the Makefile. `.env` is gitignored by
bare name and this repo is public, so check it with `git check-ignore -v`
instead of assuming. Every site that needs a secret commits a `.env.example`, and
`make env` turns each example into a `.env`, filling in a generated value for any
empty `*_PASSWORD` and printing it once. It skips a site that already has one,
because rewriting one loses the ntfy token or the api key that was written into it.

**Editing anything in `edge/` needs `make edge`.** The Caddyfile and ntfy's
`server.yml` are baked into images and `make up` does not pass `--build`, so an
edited config that was never rebuilt is a silent no-op. cloudflared is worse
again, its config lives in a volume so compose sees no change and will not
restart it, and the tunnel serves the old ingress while a newly added hostname
404s from the Cloudflare edge. `make edge` restarts it explicitly, but a restart alone
still serves the old ingress, because the config it reads is the copy in the
volume and nothing has replaced it.

Adding a site on bythewood.me is one edge change, a Caddy site block with
`import hold` inside its `reverse_proxy` (or a deploy of that site answers 502
until it is back), then `make edge`. A proxied wildcard CNAME and a
`*.bythewood.me` ingress rule already send every subdomain to Caddy, and a name
with no block gets the `:80` catch-all's 404. Any other domain is five changes,
the Caddy block, a `cloudflared` ingress rule, the name in `HOSTNAMES` in
`edge/setup-tunnel.sh`, a proxied CNAME to `<tunnel-id>.cfargotunnel.com`, and
then `make tunnel` to reseed the volume before `make edge`. Skip the reseed and
the container is healthy, Caddy is right, and the hostname still 404s from the
Cloudflare edge. The DNS route calls in that script fail with an authentication
error unless `cert.pem` covers that zone, which does not matter when the CNAME
already exists.

**One base image, and it is Debian trixie.** Every stage of every Dockerfile here
is `debian:trixie-slim`, `golang:1.27-trixie` or `oven/bun:1-debian`, pinned by
digest, and a site with nothing to exec ends at `FROM scratch` instead. Nothing
pulls Alpine, `curlimages/curl` or any other base, including the throwaway
containers the Makefile runs, which use `orchard-util` out of `edge/util`.
Vendor software goes the same way. `ntfy` and `cloudflared` are
static binaries, so their Dockerfiles `COPY --from` the pinned upstream image
into `FROM scratch` and nothing runs on Alpine or distroless. `caddy` is
stock Caddy built from source on `golang:1.27-trixie`, with its version pinned
in its Dockerfile, and it ends at scratch too. `edge/health` is the health
check for caddy and ntfy, a GET that exits 0 or 1, since scratch has no curl.
Reach for a new base image and the answer is no: add the package to `edge/util`
or to the runtime stage.

**Containers run as UID 65532, and runtime base images are pinned by digest.** The
Debian images create a real user at that UID with `groupadd`/`useradd` and the
scratch ones use the bare number, since there is no `/etc/passwd` to name one
in. A `/data` volume created root-owned stays root-owned, so a new one has to
be chown'd once.

**The binary is its own health check.** `-healthcheck` does a loopback GET
against `/healthz` and exits 0 or 1. A `FROM scratch` image has no shell for
`HEALTHCHECK` to call, so compose and the Dockerfiles both use the flag.

**Logging is `log/slog`, JSON to stdout, UTC.** `web.SetupLogging()` runs in
every main before anything else logs. UTC is forced through `ReplaceAttr`
because it is not slog's default, and local time in a container silently differs
from the host's.

**Log records are teed, never replaced.** `web.ShipLogs(source, web.HTTPSink())`
runs straight after `SetupLogging`, past the healthcheck branch so a
`HEALTHCHECK` invocation does not start a queue it will never flush. It wraps
whatever handler is installed and copies each record onto a bounded channel a
goroutine flushes to `orchard-logging`. Nothing on that path blocks a caller, so
a full queue, a failed POST and a 429 all drop the record, and stdout stays the
source of truth, which means the worst a broken logging site can do is lose
lines from a dashboard. The shipper writes its own state changes to stderr and
never calls `slog`, which would enqueue a record about failing to ship, and
`logging.bythewood.me` passes a local sink, because posting to itself would be
an ingest request that logs a request that becomes an ingest request.
Every container shares the bridge, so each POST carries `LOGGING_TOKEN` from
the site's `.env` and logging refuses `/ingest` and `/aggregate` without it.
`make logging-token` writes the same value into every `.env`, and a site with
`SHIP_LOGS=1` and no token exits instead of shipping nothing. Caddy can't send
a token, so 9001 only reads from the address `orchard-caddy` resolves to.

**Every request asks gate first, and nothing about refusing a request lives in
Caddy.** Every site block imports `(gate)`, a `forward_auth` to
`orchard-gate:8000/check` with `X-Gate-Ip` set from `client_ip`. Scanner paths,
dot paths, the US only sign in and the sign in rate limit are rules in gate's
database, seeded from `seed.go` on an empty one and changed on its page after
that. With orchard-gate down every site answers 502, the same as a site of its
own being down. What stays in Caddy is routing, the routes only the bridge may
reach (`/verify`, `/ingest`, `/aggregate`, analytics' `/bridge`) and ntfy's publish fence, since
those are about where a request may go and not who it's from. Two routes have
no `forward_auth`. `/q/` on dns.bythewood.me, since dns checks the device token
itself and asks gate only about the network once it matches, and the DoT front
does the same after the handshake. And the Bitwarden apps' paths on
pass.bythewood.me, since Vaultwarden checks its own sessions and limits sign ins,
and gate's scanner rules matched `/api/config` and would ban the phone.

**Caddy ships, cloudflared and ntfy do not.** Caddy can't carry a Go handler, so
it writes its access log to a socket with its own `net` writer and
`logging.bythewood.me` listens on 9001 for it, turning each line into the record
`web.Logged` would have written for the same request. `soft_start` is required
there, or Caddy refuses to boot whenever the logging site is down, which `make
up` guarantees since the edge starts first. A second `log console` block keeps
the same events on stderr so `docker logs orchard-caddy` is unchanged, and only
the access log ships, never Caddy's runtime log, since that's where a failing
`net` writer reports itself and shipping it over the failing connection would
loop. cloudflared, ntfy and Vaultwarden log to stdout and can't write to a socket,
and pointing one at a file takes its stdout away, so none of them ships. Caddy
tags Vaultwarden's routes so logging keeps those access rows whole.

**A site block with no host matcher gets one logger, not a list.** The `:80`
catch-all in the Caddyfile becomes the server's `default_logger_name`, which is
a single string, so naming two loggers there silently keeps one and drops the
other. It carries the console logger alone for that reason.

**`Shipper.Close()` has to stay bounded.** Draining a 4096 deep
queue with a synchronous sink call every 500 records runs far past Docker's ten
second stop grace when the far end is wedged, and one hung container would then
get every other site SIGKILLed on the next `make deploy`, skipping their
`db.Close()`. Close waits on a timer instead, and every compose file sets
`stop_grace_period: 30s`.

**Deploys need `sudo`, and `sudo` then eats the password.** The Docker socket is
root-owned mode 660 and the `docker` group does not help. But sudoers here sets
`env_reset`, so `ANALYTICS_PASSWORD=... sudo docker compose up` starts compose
with the variable stripped and the `${VAR:?}` guard aborts, complaining about
the shell you just set it in. The Makefile forwards each one as a sudo-level
assignment (`sudo VAR="$VAR" docker compose ...`), which survives. Every docker
command here, `edge/setup-tunnel.sh` included, goes through a `SUDO` variable so
a host that needs no sudo can turn it off.

**Frontends are bun and Vite 8.** Output goes to `sites/<name>/build/dist/` with
content hashed filenames, and the Go binary reads
`build/dist/.vite/manifest.json` to resolve them. A missing manifest is fatal,
since serving a page whose script tag points at a file that was never built is
worse than refusing to start. Vite 8 bundles with Rolldown, which imports
`styleText` from `node:util`, and Node 18 does not export it, so a build under
an old Node dies with a `SyntaxError`. It needs bun 1.4 or a modern Node, and
the pinned `oven/bun:1-debian` in every frontend stage is already 1.4.

**`build/` holds every generated file, and only generated files.** Vite output,
the blog's PDFs and cards, analytics' topojson. It is gitignored and `make
clean` deletes it. A dev build reads it off disk, and `make build` passes
`-tags embed`, swapping `assets_disk.go` for `assets_embed.go` so `//go:embed`
compiles the directory into the binary. blog and isaacbythewood.com come out as
a single self-contained file, while analytics, status and logging still need
typst on disk, and repos git, because those are
programs and not assets. The tag exists so a fresh clone still builds, since
`//go:embed` fails at compile time on a missing directory, and it lives under
`build/` because a directive cannot reference a path above its own package.

**Typst runs at build time, not on the request path.** Post PDFs, the resume and
every social card are compiled during `docker build` and served as files, which
is how the blog and the portfolio need no Typst at runtime. Analytics, status
and logging keep Typst in the runtime image because their reports come from
live data over an arbitrary date range, with no finite set to precompile. They
still end at `FROM scratch`, since Typst is a static binary, with the font
files and CA roots copied out of a Debian stage and `TYPST_FONT_PATHS` set.

**Fonts for Typst must be TrueType.** Geist comes from `bun add geist`, Vercel's
package and not `@fontsource/geist`, which ships woff2 only, and Typst reaches
it through `--font-path`. A missing face does not error, it falls back to a
serif, which is how `blog_post.typ` asked for Inter and rendered in DejaVu.

## Per site detail

dash keeps its working detail in a `CLAUDE.md` in its own folder, which Claude Code loads when it touches that site. Read it before changing dash.

## Signing in

**One account, and it lives on auth.bythewood.me.** No site behind it holds a
password of its own. Signing in is a username and a six digit code pushed to a
phone over the `auth` ntfy topic, and every gated site asks
`orchard-auth:8000/verify` whether the cookie on a request is live.

**The session cookie is opaque and checked on every request.** It is 32 random
bytes on `.bythewood.me`, stored here only as a SHA-256, and a site cannot
validate it alone. That is what revocation needs: a signed cookie stays valid
until it expires whatever the issuer says, so signing a device out would mean
rotating a key and ending every other session with it. Nothing caches the
answer, because a cache is a window in which a revoked session still works.

**With orchard-auth down, every dashboard behind it is unreachable.** That is
inherent, and it is why the break-glass is ten Argon2id recovery codes rather
than a password, and why `make auth-init` prints the first set. ntfy is behind
the same tunnel as the sites it gates, so a bad tunnel takes the code path with
it.

**What bounds abuse is a per account ceiling, not a per IP one.** The username is
in this public repository, so anyone can post it to `/login`. One code is
outstanding at a time and a repeat request publishes nothing, and at most five
notifications go out per hour whatever address they are asked from. A per IP
limit is bypassed by sending one request from each of a thousand proxies, so on
its own it bounds nothing. Both ceilings count only browsers without
auth's `bw_device` cookie, a signed host only cookie set on a good sign in, so
a stranger's failures can't lock out a browser that has signed in before. gate still caps each address at ten sign in POSTs a
minute, and auth keeps no shared request limit, because one that any prober can
spend locks the real user out with it. Codes
publish at ntfy priority `low` so a flood is silent, and only a session that
actually opened is `high`.

**A code is bound to the browser that asked for it** by a second short lived
cookie, so a code visible on a lock screen cannot be typed into somebody else's
session.

**Cloudflare's location headers are only trustworthy because of the tunnel.**
`CF-IPCountry` and the visitor location transform feed the session list and the
notification that says where a login came from. Nothing publishes a web port,
so nothing reaches an app without passing cloudflared and Caddy. The day one is
directly reachable a client can set its own country. Port 853 doesn't break
this, since it only speaks DNS and reaches `orchard-dns` over the bridge.

**auth cannot change other containers, and must not learn how.** It does not hold
the ntfy account password, which ntfy stores hashed and will not hand back, and
it does not hold a Cloudflare token that could write WAF rules. Both would make
an internet facing container into the thing that owns the machine. `make
ntfy-passwd` changes the ntfy password.

**repos keeps its own push tokens.** git cannot answer a code prompt, so the
Argon2id credentials on the wire stay in repos' database and are unaffected by
any of this. Only its browser UI moved.

## Rules learned the hard way

**An hourly rollup cannot answer an unaligned window.** `logging`'s
`rollups.hour` is an hour-floored timestamp, so `hour >= start` against a
`now`-relative start drops the bucket that contains the start, whole, and every
tile then lost up to an hour of data while the raw-backed panels beside them did
not. Floor the start of the window and the rollup sum equals the raw count. A
test using an hour-aligned base with a `base-1 .. base+1` window cannot catch
this, so give the test an unaligned base.

**Percentiles in SQLite want `CUME_DIST`, not `PERCENT_RANK`.** `PERCENT_RANK`
assigns exactly 1.0 to the largest row of every partition, so `pr <= 0.95` never
selects the slowest sample and a path with few samples reports a value well
below the percentile its column claims. `CUME_DIST` reaches 1.0 at the maximum,
so `MIN(CASE WHEN cd >= 0.95 ...)` is the nearest-rank percentile it says it is,
in one query instead of one per percentile.

**A template listed with no file behind it ships and then crash-loops.**
`web.NewRenderer` resolves its page list at boot, not at build, so deleting
`login.html` while leaving it listed compiled, passed every test, built an image
and then failed at startup with `pattern matches no files`. Every site now keeps
`layoutTemplates` and `pageTemplates` as package vars and a test parses them.

**A container health check is not traffic.** Every one is the binary probing
itself over loopback with no `CF-Ray`, and in `logging` they outnumbered real
requests and were counted by the latency percentiles and the busiest-paths
ranking, dragging both away from anything a visitor sees. They are demoted to a
rollup counter rather than dropped, so the proof that each site answered its
probe survives without a raw row.

**Never put `$(MAKE)` on a recipe line that also does something.** GNU make runs
any recipe line containing that string even under `-n`, so a one-line shell
conditional ending in `$(MAKE) doctor` is executed in full by a dry run, side
effects and all, which is enough to replace a running container. Keep `$(MAKE)`
on a line of its own.

**Do not let a poller that probes this process start before the listener.**
dash's health strip asks itself over loopback, and starting the pollers before
`web.Serve` has bound the socket makes the dashboard report the site it is
running on as down or unknown until the next round, which is every deploy. Split
the synchronous first fetch from the loops and gate the loops on a health check.

**A middleware that wraps the ResponseWriter has to implement `Unwrap`.** Both
wrappers in `web/middleware.go` do now. Without it `http.ResponseController`
cannot reach the real writer, so a server-sent events handler behind `Logged`
cannot flush and dash's `/events` answered 500 for every request. Assert on
`http.Flusher` and you get the wrapper, not the connection.

**Never animate a layout property.** Animating `height`, `width`, `top` or
`left` relays out the page every frame, and the browser scores each frame as a
layout shift even when the animation is intentional and covers the whole
viewport, which is enough to fail CLS with no image involved. Use `transform`
(`scaleY`, `translateX`) with `transform-origin`, which is composited, looks
identical and scores zero. Verify with `document.getAnimations()` and a pixel
diff instead of by eye.

**`og:image` must be a raster format.** Facebook, X, LinkedIn, Slack, iMessage
and Discord all refuse `image/svg+xml`.

**Do not put `s-maxage` in a cache policy here.** Per RFC 9111 it carries
`proxy-revalidate` semantics, so Cloudflare treats it as never serve stale
without asking first and it disables both `stale-while-revalidate` and
`stale-if-error`. The origin is one small VPS at the end of a tunnel, so
`stale-if-error` is what keeps the edge serving the last good copy instead of a
530 when it goes dark. Use plain `max-age` with both stale directives,
and keep Cloudflare's Always Online off, since it makes `stale-if-error`
ignored.

**Error responses get `no-store` explicitly.** Once a Cache Rule marks a zone
eligible, Cloudflare stamps its own browser TTL on a header-less response and
will hold a 404 at the edge, so publishing a post at a URL somebody already
missed would serve them the 404 for hours.

**Hardcode identity, never hardcode credentials.** Base URLs and site names are
constants in `site.go`, and the only environment variables that exist are real
secrets and paths set by the Dockerfiles. A `BASE_URL` that defaults to empty is
worse than no variable at all, since it ships a site whose own tracking silently
does nothing.

## Tests

`make test` runs every site's suite plus its `web/` copy. There
are no linter configs, and `make check` is gofmt, the drift check on `web/`,
`guard/` and `ntfy/`, the template scaffold, `make voice`, vet, govulncheck and
build.
govulncheck also checks the local Go, so it fails when webdev's Go is behind
the `golang:1.27-trixie` the images build with. The portfolio
is templates and handlers over static data, so its own tests cover the template
list and the image lookup and browser checks cover the rest.

`web/shipper_test.go` is identical in every site and covers the parts
easy to get quietly wrong: that a record reaches both the original handler and
the queue, that `WithAttrs` and `WithGroup` still tee, that a full queue drops
instead of blocking, and that logging after `Close` does not panic.
`logging.bythewood.me` also renders every page against a real seeded database,
because a template referencing a field that does not exist fails at execute time
rather than at parse time.

## Writing

Comments explain why, and only when the why is not visible from the code around
them. Three lines is the ceiling and most should be one or two. Delete anything
that restates the line, narrates what the code used to be, or quotes a number
from a single run. Nothing written here points at anything outside this
repository, since a reader only ever has the repo. Commit subjects are short,
capitalised, imperative and carry no trailing period, like `Add atom feed` or
`Fix rollup window off by an hour`, and they carry no body. Keep them under 50
characters with one change per commit, since a subject that needs an and is two
commits, and leave off any Co-Authored-By trailer. Prose has no em dashes and no
semicolons, use a comma, a full stop, or and.

Comments have a few more rules, each one a habit that kept creeping in.

- Write "instead of", or just say the thing, and leave "rather than" out since
  Isaac never writes it.
- Skip the cleft sentence, so "It is the cache that keeps..." is "The cache
  keeps..." and "What this does is..." is "This...".
- A comment says what is true now. "used to", "previously", "before the split",
  "this replaced" and the story of the bug that led here all go, and only the
  rule it left behind stays.
- Don't count things that change. "the eight sites" or "all six tools" is wrong
  the day one is added, so say every site or the tools.
- No numbers from a single run, no arguing with somebody who isn't there, and
  no comment that only exists because a name is unclear.
- When a constraint won't fit in three lines, cut the story around it and keep
  the constraint. Splitting a block in two with a blank line doesn't count.

`make voice` runs with `make check` and fails on a comment block over three
lines, an em or en dash, or a semicolon in comment prose anywhere under
`sites/`, naming the file and line.
