# browser.bythewood.me

A Brave I can hand to an agent and still take over myself. Brave runs in its own
container under KasmVNC, a small Go page in front checks the orchard session
before anyone sees the screen, and the agent drives the same browser over
DevTools from a private network. When it hits a captcha or a login I open the
page on my phone and do that part.

## Requirements

Go for the page and Docker for the rest. Brave comes from Brave's apt repository
and KasmVNC from its release page, both on `debian:trixie-slim`. `.env` holds the
logging token and a device token from dns.bythewood.me that Brave resolves
through, see `.env.example`.

The host needs one firewall rule this repo can't add, which keeps Brave off
every private address. Docker lets a container reach anything the host routes
to, a WireGuard peer included, so these go in `DOCKER-USER` on the host:

```
-A DOCKER-USER -i br-browser ! -o br-browser -d 10.0.0.0/8 -j DROP
-A DOCKER-USER -i br-browser ! -o br-browser -d 172.16.0.0/12 -j DROP
-A DOCKER-USER -i br-browser ! -o br-browser -d 192.168.0.0/16 -j DROP
-A DOCKER-USER -i br-browser ! -o br-browser -d 100.64.0.0/10 -j DROP
-A DOCKER-USER -i br-browser ! -o br-browser -d 169.254.0.0/16 -j DROP
```

## Running it

```sh
make run      the page on :8000, which answers 502 with no KasmVNC behind it
make build    release binary into ../../bin/browser.bythewood.me
```

From the repo root `make deploy SITE=browser.bythewood.me` builds both images and
replaces `orchard-browser` and `orchard-browser-vnc`. A deploy restarts Brave, and
the profile in the `orchard-browser-data` volume keeps its logins and settings.

To drive it, a container joins the `orchard-browser` network and connects to
DevTools on port 9223 by address, since Brave refuses a host name there:

```sh
sudo docker network connect orchard-browser <container>
curl http://$(getent hosts orchard-browser-vnc | cut -d' ' -f1):9223/json/version
```

To update Brave, run `sudo docker compose build --no-cache vnc` in this
directory and then deploy, since the apt layer is cached. To update KasmVNC, change the release and its hash in the `Dockerfile`.

## Layout

`main.go` is the page, a session check and a reverse proxy to KasmVNC, and
`signin.go` asks auth about the session. `vnc/start.sh` starts KasmVNC, openbox,
the DevTools forward and Brave, `vnc/policies.json` is the managed policy that
switches off the wallet, rewards, VPN, Leo, Tor, sync, the password manager and
extension installs, and `vnc/rc.xml` keeps Brave's window filling the screen.
`seccomp.json` is Docker's default profile with the three calls Brave's sandbox
needs. `web/` is this site's copy of the shared package.

## Things that will bite you

- DevTools has no sign in at all. Anything on the `orchard-browser` network owns
  every session in the profile, so only the page and the agent's container
  belong on it.
- A connector's session is refused, since reading this page is driving a signed
  in browser.
- Playwright attached over DevTools points every download at a path on its own
  machine, so downloads and Brave's own filter list updates fail until it
  detaches.
- Playwright also tells every page the colour scheme is light while it's
  attached, so dark mode looks broken from its side and isn't.
- The blocking level (aggressive) is a profile setting like the lists, since
  Brave's policy only has block and allow.
- Filter lists added by URL live in the profile and no policy sets them, so a
  new volume starts with Brave's defaults.
- Brave won't start without `seccomp.json`, and `--no-sandbox` is the wrong
  fix. `brave://sandbox` should say it's adequately sandboxed.
- Docker mounts a tmpfs noexec unless told, and Brave's component updates fail
  on a noexec `/tmp`.
- It sits near 430MB with one blank tab and passes 1GB with three heavy ones,
  against a 1536MB limit. Close tabs when a job is done.

## License

BSD 2-Clause, like the rest of orchard.
