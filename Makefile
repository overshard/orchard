# orchard
#
# Everything is a make target, including the once-per-machine setup, so there is
# nothing here to invoke by hand. A machine that has never run this wants:
#
#   make install                         tunnel, secrets, containers, alerts
#
# These cover the running system after that:
#
#   make up                              bring everything up, from nothing or from broken
#   make deploy SITE=blog.bythewood.me   rebuild one site and replace it
#   make edge                            rebuild and replace the edge itself
#   make doctor                          what is running, what is not, what to type
#
# And five for development, none of which touch Docker at all:
#
#   make run SITE=blog.bythewood.me      vite watch + go run, on :8000
#   make build SITE=blog.bythewood.me    release binary into bin/
#   make check                           gofmt, shared copy drift, template, vet, govulncheck, build
#   make test                            every site's tests
#   make new SITE=notes.bythewood.me     a new site from template/, ready to run
#
# `make help` lists the setup targets. Nothing below may contain $$(MAKE) inside
# a recipe that must not run under `make -n`, since GNU make runs any recipe
# line carrying that string even on a dry run.
#
# Every docker command goes through sudo, because the socket in the webdev
# container is root-owned mode 660 and being in the docker group does not help.
# On a host where docker needs no sudo, turn it off:  make up SUDO=
#
# Each site is its own Go module and there is no module at this level, which is
# why every loop below runs its command inside the site directory. go.work is
# for the editor only. Under it every site resolves to the newest version any
# site uses, so tests would run against deps the Docker build doesn't ship.
export GOWORK = off

SUDO   ?= sudo
DOCKER ?= $(SUDO) docker

GOVULNCHECK = golang.org/x/vuln/cmd/govulncheck@v1.9.0

SITES    = $(notdir $(wildcard sites/*))
SITE_DIR = sites/$(SITE)

# orchard-blog, orchard-analytics, and so on. Every compose file names its
# container after the site's first label, so the mapping needs no table and
# `docker ps --filter name=orchard` shows the whole system.
CONTAINER = orchard-$(firstword $(subst ., ,$(SITE)))

EDGE_COMPOSE = cd edge && $(DOCKER) compose
UTIL         = orchard-util:latest

# Secrets come from a .env file in the site's own directory, which compose reads
# by itself because that directory is the project directory. Nothing is
# forwarded through this Makefile and nothing is read from the deploying shell,
# because sudo runs with env_reset and strips an exported password before
# compose ever sees it.
#
# .env is in .gitignore by bare name, so it is ignored at any depth. This is a
# public repository, so verify with `git check-ignore -v sites/<name>/.env`
# rather than trusting it. Each site that needs one commits a .env.example.
COMPOSE      = $(DOCKER) compose
COMPOSE_DOWN = $(DOCKER) compose

.DEFAULT_GOAL := help
.PHONY: help install up up-one deploy edge doctor down down-one run build check shared-check ports-check frog frog-check template-check new fmt fmt-check vet vuln deps test \
	env password tunnel tunnel-login tunnel-status ntfy ntfy-token ntfy-status ntfy-passwd \
	auth-init auth-recovery dash-key pond-key cron-key llm-key logging-token util require-site require-env require-tunnel

help:
	@echo "running system"
	@echo "  make up                    bring everything up; safe to re-run, and the repair command"
	@echo "  make deploy SITE=<site>    rebuild one site and replace it"
	@echo "  make edge                  rebuild and replace caddy, ntfy and the tunnel"
	@echo "  make doctor                what is running, what is broken, what to type"
	@echo "  make down                  stop everything"
	@echo ""
	@echo "development, no docker involved"
	@echo "  make run SITE=<site>       vite watch + go run, on :8000"
	@echo "  make build SITE=<site>     release binary into bin/"
	@echo "  make check                 gofmt, shared copy drift, the template, vet, govulncheck and build"
	@echo "  make deps                  update every site's Go modules together"
	@echo "  make test                  every site's tests"
	@echo "  make new SITE=<hostname>   a new site from template/, ready to run"
	@echo ""
	@echo "once per machine"
	@echo "  make install               all of the below, in order, from nothing"
	@echo "  make tunnel-login          browser auth for one Cloudflare zone"
	@echo "  make tunnel                create the tunnel, route DNS, write config"
	@echo "  make env                   write every missing .env from its example"
	@echo "  make ntfy                  create the three ntfy accounts"
	@echo "  make ntfy-token            mint the publishers' tokens into the .env files"
	@echo "  make logging-token         write the token logging shares into every .env"
	@echo "  make auth-init             create the login account, printing its recovery codes"
	@echo "  make dash-key              mint dash's gateway key into its .env, or give llm back the one it has"
	@echo "  make pond-key              the same for pond, which writes its nightly lines with it"
	@echo "  make cron-key              the same for cron, which runs its checks with it"
	@echo "  make llm-key NAME=notes    mint an api key for the model gateway, printed once"
	@echo "  make auth-recovery         replace the recovery codes when locked out"
	@echo ""
	@echo "  make password              print a suggested password, writing nothing"
	@echo "  make tunnel-status         what the tunnel has right now"
	@echo "  make ntfy-status           accounts, access and tokens"
	@echo "  make ntfy-passwd           change the reading account's password"
	@echo ""
	@echo "sites"
	@for s in $(SITES); do echo "  $$s"; done

# ---------------------------------------------------------------- the system

# Idempotent, so it repairs as readily as it installs. It does not pass --build,
# so an image that already exists is reused. Use `deploy` when code changed.
# One site failing does not stop the rest, since the sites after it in the
# alphabet would otherwise never start. It still exits non-zero, naming them.
up: require-tunnel util
	$(EDGE_COMPOSE) up --detach
	@failed=""; \
	for s in $(SITES); do \
		$(MAKE) --no-print-directory up-one SITE=$$s || failed="$$failed $$s"; \
	done; \
	echo ""; \
	$(MAKE) --no-print-directory doctor; st=$$?; \
	if [ -n "$$failed" ]; then echo "" >&2; echo "did not come up:$$failed" >&2; exit 1; fi; \
	exit $$st

up-one: require-site require-env
	cd $(SITE_DIR) && $(COMPOSE) up --detach

# Builds take one at a time, since two at once can run the box out of memory and
# take every site down with it. A second one waits up to 15 minutes for the lock.
BUILD_LOCK = /tmp/orchard-build.lock
# Run under the build lock. Untagged images are the ones a deploy just replaced,
# and the cache is capped rather than cleared so the next deploy stays warm.
PRUNE = $(DOCKER) image prune --force >/dev/null && $(DOCKER) builder prune --force --max-used-space 3GB >/dev/null

LOCK = exec 9>$(BUILD_LOCK); flock -w 900 9 || { echo "another build held $(BUILD_LOCK) for 15 minutes" >&2; exit 1; }

# --force-recreate because compose will otherwise leave the old container in
# place and still report success, so the image builds, nothing is replaced, and
# the deploy reads as done. The checks after it are there for the same reason.
#
# Every image the site builds is kept as :prev, and if any of its containers
# comes up unhealthy or not at all, all of them go back so the site keeps
# serving the last good build. Rolling back by hand is the same two commands:
#
#   sudo docker tag orchard-blog-app:prev orchard-blog-app:latest
#   cd sites/blog.bythewood.me && sudo docker compose up --no-build --force-recreate --detach
deploy: require-site require-env
	@$(LOCK); \
	image=$(CONTAINER)-app; \
	images=$$(cd $(SITE_DIR) && $(COMPOSE) config --images 2>/dev/null); \
	containers=$$(cd $(SITE_DIR) && $(COMPOSE) config --format json 2>/dev/null | jq -r '.services[].container_name // empty'); \
	prev=""; \
	for i in $$images; do \
		if $(DOCKER) image inspect $$i:latest >/dev/null 2>&1; then \
			$(DOCKER) tag $$i:latest $$i:prev && prev="$$prev $$i"; \
		fi; \
	done; \
	rollback() { \
		echo "$(SITE): $$1" >&2; \
		if [ -z "$$prev" ]; then echo "$(SITE): there is no earlier image to go back to" >&2; exit 1; fi; \
		echo "$(SITE): putting$$prev back on the images they had" >&2; \
		for i in $$prev; do $(DOCKER) tag $$i:prev $$i:latest; done && \
			(cd $(SITE_DIR) && $(COMPOSE) up --no-build --force-recreate --detach) || \
			echo "$(SITE): the rollback failed too, see docker logs $(CONTAINER)" >&2; \
		exit 1; \
	}; \
	(cd $(SITE_DIR) && $(COMPOSE) build) || exit 1; \
	(cd $(SITE_DIR) && $(COMPOSE) up --no-build --force-recreate --detach) || \
		rollback "compose could not start it"; \
	echo ""; \
	running=$$($(DOCKER) inspect $(CONTAINER) --format '{{.Image}}' 2>/dev/null); \
	built=$$($(DOCKER) image inspect $$image --format '{{.Id}}' 2>/dev/null); \
	if [ -z "$$running" ]; then \
		rollback "$(CONTAINER) is not there after the deploy"; \
	fi; \
	if [ -n "$$built" ] && [ "$$running" != "$$built" ]; then \
		echo "$(SITE): $(CONTAINER) is still on the image it had, so the deploy did not take" >&2; \
		exit 1; \
	fi; \
	for c in $${containers:-$(CONTAINER)}; do \
		st=none; \
		i=0; \
		while [ $$i -lt 45 ]; do \
			st=$$($(DOCKER) inspect $$c --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' 2>/dev/null); \
			case "$$st" in healthy|none) break ;; esac; \
			i=$$((i + 1)); \
			sleep 2; \
		done; \
		if [ "$$st" != "healthy" ] && [ "$$st" != "none" ]; then \
			rollback "$$c came up $$st"; \
		fi; \
	done; \
	echo "$(SITE) rebuilt and replaced as" $${containers:-$(CONTAINER)}", healthy"; \
	$(PRUNE)

# The edge equivalent of deploy. The Caddyfile and ntfy's server.yml are baked
# into images and `make up` does not pass --build, so editing one and running
# `make up` is a quiet no-op.
#
# cloudflared is the exception and is restarted explicitly. Its config comes
# from a volume rather than its image, so compose sees nothing changed and would
# leave the tunnel serving the old ingress, where a newly added hostname 404s
# with nothing to say why. Changing that config means `make tunnel` first.
edge: require-tunnel
	@$(LOCK); \
	$(EDGE_COMPOSE) up --build --detach && \
	$(DOCKER) restart orchard-cloudflared && \
	$(PRUNE)
	@echo ""
	@echo "edge rebuilt: caddy, ntfy, cloudflared"

down:
	for s in $(SITES); do \
		$(MAKE) --no-print-directory down-one SITE=$$s || exit 1; \
	done
	$(EDGE_COMPOSE) down

down-one: require-site
	cd $(SITE_DIR) && $(COMPOSE_DOWN) down

# Read only. Every line is either fine or carries the command that fixes it.
# The alerts section reads ntfy's health endpoint rather than publishing, since
# nobody runs a doctor that pushes a notification every time. To test the path
# end to end:
#
#   sudo docker run --rm --network container:orchard-ntfy orchard-util \
#     curl -d "test" http://127.0.0.1:8000/status
#
# `ps -a` rather than `ps`, so a container that exited reads as stopped rather
# than vanishing from the report.
#
# Volume and container names come from compose config, so a site that gains
# state is picked up without editing this and a profile left off isn't flagged.
# The file is read raw when config fails, so a broken site still shows up.
doctor: util
	@active() { \
		cfg=$$(cd sites/$$1 && $(DOCKER) compose config --format json 2>/dev/null) && \
			echo "$$cfg" | jq -r "$$2" || awk "$$3" sites/$$1/docker-compose.yml; \
	}; \
	probe() { \
		st=$$($(DOCKER) ps -a --filter "name=^$$1$$" --format '{{.Status}}' 2>/dev/null | head -1); \
		case "$$st" in \
		"")          printf '  %-22s %-22s %s\n' "$$1" "not created" "$$2" ;; \
		*unhealthy*) printf '  %-22s %-22s %s\n' "$$1" "unhealthy"   "$$2" ;; \
		Up*)         printf '  %-22s %s\n'       "$$1" "$$st" ;; \
		*)           printf '  %-22s %-22s %s\n' "$$1" "stopped"     "$$2" ;; \
		esac; \
	}; \
	if $(DOCKER) volume inspect orchard-cloudflared >/dev/null 2>&1; then \
		echo "tunnel   credentials present"; \
	else \
		echo "tunnel   NOT SET UP           -> make tunnel-login, then make tunnel"; \
	fi; \
	if $(DOCKER) network inspect orchard-edge >/dev/null 2>&1; then \
		echo "network  orchard-edge up"; \
	else \
		echo "network  MISSING              -> make up, the edge stack owns it"; \
	fi; \
	echo ""; \
	echo "edge"; \
	probe orchard-caddy       "-> make up"; \
	probe orchard-cloudflared "-> make up"; \
	probe orchard-ntfy        "-> make up"; \
	echo ""; \
	echo "alerts"; \
	if $(DOCKER) ps --filter "name=^orchard-ntfy$$" --format '{{.Names}}' 2>/dev/null | grep -q .; then \
		if $(DOCKER) run --rm --network container:orchard-ntfy $(UTIL) \
			curl -s --max-time 5 http://127.0.0.1:8000/v1/health 2>/dev/null | grep -q '"healthy":true'; then \
			printf '  %-22s answering, topics status, logging and auth\n' "ntfy"; \
		else \
			printf '  %-22s %-22s %s\n' "ntfy" "NOT ANSWERING" "-> docker logs orchard-ntfy"; \
		fi; \
	fi; \
	echo ""; \
	echo "sites"; \
	for s in $(SITES); do \
		for c in $$(active $$s '.services[].container_name' '/^ *container_name:/{print $$2}'); do \
			probe "$$c" "-> make deploy SITE=$$s"; \
		done; \
	done; \
	echo ""; \
	echo "ingest"; \
	if $(DOCKER) ps --filter "name=^orchard-logging$$" --format '{{.Names}}' 2>/dev/null | grep -q .; then \
		$(DOCKER) exec orchard-logging /app -healthcheck >/dev/null 2>&1 && \
		out=$$($(DOCKER) run --rm --network container:orchard-logging $(UTIL) \
			curl -s --max-time 5 'http://127.0.0.1:8000/healthz?verbose' 2>/dev/null); \
		if [ -n "$$out" ]; then \
			age=$$(echo "$$out" | sed -n 's/.*"newest_record_age_s": *\([0-9]*\).*/\1/p'); \
			failed=$$(echo "$$out" | sed -n 's/.*"failed": *\([0-9]*\).*/\1/p'); \
			queued=$$(echo "$$out" | sed -n 's/.*"queued": *\([0-9]*\).*/\1/p'); \
			if [ "$${failed:-0}" -gt 0 ]; then \
				printf '  %-22s %-22s %s\n' "writes" "$$failed DISCARDED" "-> docker logs orchard-logging"; \
			elif [ -n "$$age" ] && [ "$$age" -gt 900 ]; then \
				printf '  %-22s %-22s %s\n' "freshness" "$${age}s STALE" "-> nothing has shipped in 15 min; check the sites"; \
			else \
				printf '  %-22s newest record %ss old, %s queued, 0 discarded\n' "logging" "$${age:-?}" "$${queued:-?}"; \
			fi; \
		else \
			printf '  %-22s %-22s %s\n' "logging" "unreachable" "-> make deploy SITE=logging.bythewood.me"; \
		fi; \
	else \
		printf '  %-22s %-22s %s\n' "logging" "not created" "-> make deploy SITE=logging.bythewood.me"; \
	fi; \
	echo ""; \
	echo "login"; \
	if $(DOCKER) ps --filter "name=^orchard-auth$$" --format '{{.Names}}' 2>/dev/null | grep -q .; then \
		out=$$($(DOCKER) exec orchard-auth /app -check 2>/dev/null); \
		case "$$out" in \
		"not initialized") printf '  %-22s %-22s %s\n' "auth" "NOT INITIALIZED" "-> make auth-init" ;; \
		*", 0 recovery"*|*", 1 recovery"*|*", 2 recovery"*) \
			printf '  %-22s %-22s %s\n' "auth" "$$out" "-> nearly out; replace them on /security" ;; \
		"")                printf '  %-22s %-22s %s\n' "auth" "unreachable" "-> docker logs orchard-auth" ;; \
		*)                 printf '  %-22s %s\n' "auth" "$$out" ;; \
		esac; \
	else \
		printf '  %-22s %-22s %s\n' "auth" "not created" "-> make deploy SITE=auth.bythewood.me"; \
	fi; \
	echo ""; \
	echo "state"; \
	sizes=$$($(DOCKER) system df -v 2>/dev/null | awk '/^VOLUME NAME/{v=1;next} v && NF==3{print $$1"="$$3}'); \
	for s in $(SITES); do \
		for vol in $$(active $$s '(.volumes // {})[].name' '/^volumes:/{v=1;next} /^[a-z]/{v=0} v && /name:/{print $$2}'); do \
			if $(DOCKER) volume inspect $$vol >/dev/null 2>&1; then \
				size=$$(echo "$$sizes" | sed -n "s/^$$vol=//p"); \
				printf '  %-22s %s\n' "$$vol" "ok, $${size:-size unknown}"; \
			else \
				printf '  %-22s %-22s %s\n' "$$vol" "MISSING" "-> make deploy SITE=$$s"; \
			fi; \
		done; \
	done

# ------------------------------------------------------------------ the setup

# Once per machine, in this order. Each step is also its own target, so a run
# that stopped halfway wants the one that failed rather than all of it again.
#
# `up` has to come before `ntfy`, since the accounts are created inside a
# running container, and the second `up` is what hands the freshly minted tokens
# to the sites that publish with them.
# The keys come after the first up, since minting one needs llm running.
install: tunnel-login tunnel env
	-$(MAKE) --no-print-directory up
	$(MAKE) --no-print-directory dash-key
	$(MAKE) --no-print-directory pond-key
	$(MAKE) --no-print-directory cron-key
	$(MAKE) --no-print-directory ntfy
	$(MAKE) --no-print-directory ntfy-token
	$(MAKE) --no-print-directory up
	$(MAKE) --no-print-directory auth-init
	@echo ""
	@echo "point the ntfy app at https://ntfy.bythewood.me with the reading"
	@echo "account above, and subscribe to alerts, reminders and auth."

# A password out of /dev/urandom, in groups of eight so it can be read back off
# a screen. Nothing is written, it is a suggestion to paste into Bitwarden.
GEN_PASSWORD = LC_ALL=C tr -dc 'A-Za-z0-9' < /dev/urandom | head -c 32 | sed 's/.\{8\}/&-/g; s/-$$//'

password:
	@$(GEN_PASSWORD); echo ""

# A site needs a .env exactly when it ships a .env.example. Only an empty
# *_PASSWORD is filled, which leaves NTFY_TOKEN and LLM_KEY for `make ntfy-token`
# and `make llm-key`, and REPOS_MIRROR unset, where unset means on.
#
# An existing .env is never touched, since rewriting one takes the token or the
# api key already written into it.
env:
	@for ex in sites/*/.env.example; do \
		d=$$(dirname "$$ex"); \
		if [ -f "$$d/.env" ]; then \
			echo "$$(basename $$d) has a .env already, left alone"; \
			continue; \
		fi; \
		cp "$$ex" "$$d/.env"; \
		chmod 600 "$$d/.env"; \
		echo "$$(basename $$d)"; \
		for var in $$(sed -n 's/^\([A-Z_]*_PASSWORD\)=$$/\1/p' "$$d/.env"); do \
			pw=$$($(GEN_PASSWORD)); \
			sed -i "s|^$$var=|$$var=$$pw|" "$$d/.env"; \
			printf '  %-20s %s\n' "$$var" "$$pw"; \
		done; \
	done
	@$(MAKE) --no-print-directory logging-token
	@echo ""
	@echo "those are the only copies, so put them in Bitwarden now."

# logging and every site that ships to it hold the same LOGGING_TOKEN, so it
# can't be a *_PASSWORD that env fills per site. logging's .env is where it
# lives, and a fresh one is made only when that has none. It's never printed.
logging-token:
	@src=sites/logging.bythewood.me/.env; \
	tok=$$(sed -n 's/^LOGGING_TOKEN=//p' "$$src" 2>/dev/null); \
	[ -n "$$tok" ] || tok=$$(LC_ALL=C tr -dc 'a-f0-9' < /dev/urandom | head -c 64); \
	for ex in sites/*/.env.example; do \
		grep -q '^LOGGING_TOKEN=' "$$ex" || continue; \
		f=$$(dirname "$$ex")/.env; \
		if [ ! -f "$$f" ]; then \
			echo "$$f is missing, run make env" >&2; \
			continue; \
		fi; \
		grep -qx "LOGGING_TOKEN=$$tok" "$$f" && continue; \
		if grep -q '^LOGGING_TOKEN=' "$$f"; then \
			sed -i "s|^LOGGING_TOKEN=.*|LOGGING_TOKEN=$$tok|" "$$f"; \
		else \
			printf '\nLOGGING_TOKEN=%s\n' "$$tok" >> "$$f"; \
		fi; \
		echo "LOGGING_TOKEN written to $$f"; \
	done

# The browser step, and it covers one Cloudflare zone at a time because cert.pem
# carries a single zone. Two zones means running this again for the second and
# then `make tunnel` again.
tunnel-login:
	@SUDO="$(SUDO)" sh edge/setup-tunnel.sh login

tunnel:
	@SUDO="$(SUDO)" sh edge/setup-tunnel.sh up

tunnel-status:
	@SUDO="$(SUDO)" sh edge/setup-tunnel.sh status

# All three accounts, with generated passwords printed once. Needs orchard-ntfy
# running, so it comes after `make up`.
ntfy:
	@SUDO="$(SUDO)" sh edge/setup-ntfy.sh up

ntfy-token:
	@SUDO="$(SUDO)" sh edge/setup-ntfy.sh token

ntfy-status:
	@SUDO="$(SUDO)" sh edge/setup-ntfy.sh status

ntfy-passwd:
	@SUDO="$(SUDO)" sh edge/setup-ntfy.sh passwd
# The one throwaway container this Makefile runs: curl into another container's
# namespace for the health checks. Built on demand rather than pulled, so
# nothing here reaches for a foreign base image.
util:
	@$(DOCKER) image inspect $(UTIL) >/dev/null 2>&1 || \
		$(DOCKER) build --quiet --tag $(UTIL) edge/util

# The login account, and the recovery codes that are what the first sign in
# uses. It needs orchard-auth running, so it comes after `make up`, and it is
# idempotent: an account that already exists keeps the codes somebody wrote
# down rather than being handed a fresh set that was never applied.
#
# The binary generates them rather than this file, because only it can write the
# Argon2id hashes, and they must never be generated at boot and printed to
# stdout, since container stdout ships to logging.bythewood.me.
auth-init:
	@$(DOCKER) ps --filter "name=^orchard-auth$$" --format '{{.Names}}' 2>/dev/null | grep -q . || { \
		echo "orchard-auth is not running:" >&2; \
		echo "" >&2; \
		echo "  make up" >&2; \
		exit 1; \
	}
	@$(DOCKER) exec orchard-auth /app -init

# The first key for a service, before there is a browser session to make one in.
# llm.bythewood.me's own UI is behind auth, which is reached over the tunnel this
# gateway feeds, so there has to be a way in that does not need any of that
# working yet. The plaintext is printed once and nothing keeps it.
# A site's gateway key, minted and written into its .env when it has none. One it
# already has is handed back to llm, so a gateway restored without its volume
# learns it again and the site needs no new key or redeploy.
define mint-key
	@f=sites/$(1)/.env; \
	if grep -q '^LLM_KEY=.' "$$f"; then \
		got=$$(sed -n 's/^LLM_KEY=//p' "$$f" | $(DOCKER) exec -i orchard-llm /app -addkey $(2)) || { echo "could not hand $(2)'s key to llm, is orchard-llm up?" >&2; exit 1; }; \
		case "$$got" in added) echo "$(2)'s gateway key was missing from llm and is added back" ;; *) echo "$(2)'s gateway key is already known to llm" ;; esac; \
		exit 0; \
	fi; \
	key=$$($(DOCKER) exec orchard-llm /app -newkey $(2)); \
	case "$$key" in orch-*) ;; *) echo "could not mint a key, is orchard-llm up?" >&2; exit 1 ;; esac; \
	sed -i "s|^LLM_KEY=.*|LLM_KEY=$$key|" "$$f"; \
	echo "$(2)'s gateway key written to $$f"
endef

dash-key:
	$(call mint-key,dash.bythewood.me,dash)

pond-key:
	$(call mint-key,pond.bythewood.me,pond)

cron-key:
	$(call mint-key,cron.bythewood.me,cron)

llm-key:
	@$(DOCKER) ps --filter "name=^orchard-llm$$" --format '{{.Names}}' 2>/dev/null | grep -q . || { \
		echo "orchard-llm is not running:" >&2; \
		echo "" >&2; \
		echo "  make up" >&2; \
		exit 1; \
	}; \
	name="$(NAME)"; \
	if [ -z "$$name" ]; then \
		printf 'which service is the key for? '; \
		read -r name; \
	fi; \
	test -n "$$name" || { echo "no name given" >&2; exit 1; }; \
	$(DOCKER) exec orchard-llm /app -newkey "$$name"

# The way back in when there are no recovery codes left and ntfy or the tunnel
# is down, so the browser cannot reach a sign in. It needs the Docker socket,
# which is the point: nothing about this account has to be written down, because
# every credential in it can be replaced from the machine.
auth-recovery:
	@$(DOCKER) exec orchard-auth /app -recovery

# ----------------------------------------------------------------- the guards

# No default SITE, so a bare `make deploy` asks rather than rebuilding and
# replacing whichever site happened to be first.
require-site:
	@test -n "$(SITE)" || { \
		echo "SITE is not set. one of:" >&2; \
		for s in $(SITES); do echo "  make $(firstword $(MAKECMDGOALS)) SITE=$$s" >&2; done; \
		exit 1; \
	}
	@test -d "$(SITE_DIR)" || { \
		echo "there is no site called '$(SITE)'. one of:" >&2; \
		for s in $(SITES); do echo "  $$s" >&2; done; \
		exit 1; \
	}

# A site needs a .env exactly when it ships a .env.example, so adding a secret
# is one committed example file and no change here. Compose would catch it too,
# but it reports an unset variable, which reads like a bug in the compose file.
require-env:
	@if [ -f "$(SITE_DIR)/.env.example" ] && [ ! -f "$(SITE_DIR)/.env" ]; then \
		echo "$(SITE) has no .env. it is gitignored and machine-local, so a" >&2; \
		echo "fresh checkout never has one:" >&2; \
		echo "" >&2; \
		echo "  make env" >&2; \
		echo "" >&2; \
		echo "that writes one for every site that is missing it, with a" >&2; \
		echo "generated password in each, and prints them. if this machine is" >&2; \
		echo "rejoining something that already exists, the old values are in" >&2; \
		echo "Bitwarden and go in by hand instead." >&2; \
		exit 1; \
	fi
	@if grep -q '^LOGGING_TOKEN=' "$(SITE_DIR)/.env.example" 2>/dev/null && \
		! grep -q '^LOGGING_TOKEN=.' "$(SITE_DIR)/.env"; then \
		echo "$(SITE)'s .env has no LOGGING_TOKEN, and logging refuses records without it:" >&2; \
		echo "" >&2; \
		echo "  make logging-token" >&2; \
		exit 1; \
	fi

# The tunnel's credentials live in a named volume that setup-tunnel.sh creates.
# Without it compose fails with "external volume not found", which does not say
# what to do about it.
require-tunnel:
	@$(DOCKER) volume inspect orchard-cloudflared >/dev/null 2>&1 || { \
		echo "the tunnel is not set up on this machine yet. once, in order:" >&2; \
		echo "" >&2; \
		echo "  make tunnel-login" >&2; \
		echo "  make tunnel" >&2; \
		exit 1; \
	}

# ------------------------------------------------------------------- the code

run: require-site
	$(MAKE) -C $(SITE_DIR) run

build: require-site
	$(MAKE) -C $(SITE_DIR) build

# -o build/ matters. A bare `go build ./...` drops each site's executable into
# the working directory, and build/ is gitignored.
# check reports and does not repair, so it must not depend on fmt, which runs
# gofmt -w and would make the answer yes by rewriting. Use `make fmt` for that.
check: fmt-check shared-check ports-check frog-check template-check vet vuln
	for s in $(SITES); do echo "build $$s"; \
		(cd sites/$$s && mkdir -p build && go build -o build/ ./...) || exit 1; done

# Every copy of a shared package has to match every other copy, so a fix made
# in one site and forgotten in the rest fails here. web/server.go comes in a few
# variants, one per kind of server, and web/README.md is written for its own site.
# suite is the look the tool sites share, with its stylesheet and fonts in files.
SHARED = web guard ntfy suite suite/files

shared-check:
	@fail=0; \
	for d in $(SHARED); do \
		for f in $$(for p in sites/*/$$d/*; do [ -f "$$p" ] && basename "$$p"; done | sort -u); do \
			case "$$d/$$f" in web/server.go|web/README.md) continue ;; esac; \
			n=$$(for p in sites/*/$$d/$$f; do [ -e "$$p" ] && cksum < "$$p"; done | sort -u | wc -l); \
			[ "$$n" -le 1 ] && continue; \
			fail=1; \
			echo "$$d/$$f is not the same in every site. Each line is one version of it:" >&2; \
			for sum in $$(for p in sites/*/$$d/$$f; do [ -e "$$p" ] && cksum < "$$p" | tr ' ' -; done | sort | uniq -c | sort -rn | awk '{print $$2}'); do \
				printf ' ' >&2; \
				for p in sites/*/$$d/$$f; do \
					[ -e "$$p" ] || continue; \
					[ "$$(cksum < "$$p" | tr ' ' -)" = "$$sum" ] || continue; \
					s=$${p#sites/}; printf ' %s' "$${s%%/*}" >&2; \
				done; \
				echo "" >&2; \
			done; \
		done; \
	done; \
	if [ $$fail -ne 0 ]; then \
		echo "" >&2; \
		echo "diff a copy from each line, then make every copy the same" >&2; \
		exit 1; \
	fi; \
	echo "$(SHARED) copies match"

# Docker's published ports skip ufw, so anything published is open to the
# internet, and host networking skips it too. DNS over TLS is the one port allowed
# there, and plain DNS is on the wg0 address, which the internet can't reach.
PORTS_DNS = sites/dns.bythewood.me/docker-compose.yml
PORTS_ALLOWED = -e '$(PORTS_DNS):"0.0.0.0:853:8853/tcp"' \
	-e '$(PORTS_DNS):"10.77.0.1:53:8053/udp"' -e '$(PORTS_DNS):"10.77.0.1:53:8053/tcp"'

ports-check:
	@found=$$(awk ' \
		/^[ \t]*network_mode:[ \t]*"?host/ { print FILENAME ":" $$0 } \
		/^[ \t]*ports:/ { p = 1; n = match($$0, /[^ ]/); next } \
		p && match($$0, /[^ ]/) <= n { p = 0 } \
		p && /^[ \t]*-/ { sub(/^[ \t]*-[ \t]*/, ""); print FILENAME ":" $$0 } \
	' edge/docker-compose.yml sites/*/docker-compose.yml | grep -vxF $(PORTS_ALLOWED)); \
	if [ -n "$$found" ]; then \
		echo "published ports that ufw cannot stop:" >&2; \
		echo "$$found" | sed 's/^/  /' >&2; \
		exit 1; \
	fi; \
	echo "no published ports but DNS over TLS and DNS on wg0"

# The other sites draw frogs with a copy of pond's sprite code, so a change to
# how a frog looks has to land in every copy. `make frog` copies pond's over
# them all. cron, llm and mcp have no bundler, so theirs is the two files in one.
FROG = sites/pond.bythewood.me/frontend/src/frog.js
GUEST = sites/pond.bythewood.me/frontend/src/guest.js
GUEST_DIRS = sites/analytics.bythewood.me/frontend/static_src/base/scripts \
	sites/auth.bythewood.me/frontend/static_src/base/scripts \
	sites/logging.bythewood.me/frontend/static_src/base/scripts \
	sites/repos.bythewood.me/frontend/static_src/scripts \
	sites/status.bythewood.me/frontend/static_src/properties/scripts \
	sites/blog.bythewood.me/frontend/static_src/scripts
FROG_COPIES = sites/dash.bythewood.me/frontend/static_src/scripts/frog.js \
	sites/isaacbythewood.com/frontend/static_src/js/frog.js \
	$(addsuffix /frog.js,$(GUEST_DIRS))
GUEST_COPIES = $(addsuffix /guest.js,$(GUEST_DIRS))
GUEST_BUNDLES = sites/cron.bythewood.me/static/guest.js sites/llm.bythewood.me/static/guest.js sites/mcp.bythewood.me/static/guest.js
GUEST_BUNDLE = { cat $(FROG); grep -v '^import .* from "./frog.js";$$' $(GUEST); }

frog:
	@for f in $(FROG_COPIES); do cp $(FROG) $$f; done
	@for f in $(GUEST_COPIES); do cp $(GUEST) $$f; done
	@for f in $(GUEST_BUNDLES); do $(GUEST_BUNDLE) > $$f; done
	@echo "frog.js and guest.js copied"

frog-check:
	@for f in $(FROG_COPIES); do cmp -s $(FROG) $$f || { echo "frog.js differs in $$f, run make frog" >&2; exit 1; }; done
	@for f in $(GUEST_COPIES); do cmp -s $(GUEST) $$f || { echo "guest.js differs in $$f, run make frog" >&2; exit 1; }; done
	@for f in $(GUEST_BUNDLES); do $(GUEST_BUNDLE) | cmp -s - $$f || { echo "$$f is stale, run make frog" >&2; exit 1; }; done
	@echo "frog.js and guest.js copies match"

# Reports stdlib issues against the local toolchain too, so an old Go in webdev
# shows up here until taproot's GO_VERSION is bumped. The memory limit keeps
# repos' scan under the claude container's 2g cap.
vuln:
	for s in $(SITES); do echo "vuln $$s"; (cd sites/$$s && GOMEMLIMIT=900MiB GOGC=50 go run $(GOVULNCHECK) ./...) || exit 1; done

# Bumps each site's direct modules together so the sites don't drift apart.
# Indirect ones move only as far as a direct one asks.
deps:
	for s in $(SITES); do echo "deps $$s"; (cd sites/$$s && \
		mods=$$(go list -m -f '{{if not (or .Indirect .Main)}}{{.Path}}@latest{{end}}' all); \
		[ -z "$$mods" ] || go get $$mods && go mod tidy) || exit 1; done

fmt-check:
	@out=$$(gofmt -l sites); \
	if [ -n "$$out" ]; then \
		echo "not gofmt clean, run make fmt:"; echo "$$out"; exit 1; \
	fi

fmt:
	gofmt -l -w sites

# The comment rules a script can hold, from the Writing section of CLAUDE.md.
VOICE_SITES = $(SITES)

.PHONY: voice
check: voice
voice:
	@find $(addprefix sites/,$(VOICE_SITES)) -name '*.go' -not -path '*/build/*' | sort | \
	xargs awk -v em="$$(printf '\342\200\224')" -v en="$$(printf '\342\200\223')" ' \
	function say(n, what) { print file ":" n ": " what; bad = 1 } \
	function flush() { if (run > 3) say(start, "comment block of " run " lines"); run = 0 } \
	FNR == 1 { flush(); file = FILENAME } \
	{ line = $$0; sub(/^[ \t]+/, "", line); full = substr(line, 1, 2) == "//"; dir = line ~ /^\/\/(go:|line )/ } \
	full && !dir { if (!run) start = FNR; run++; bare = line == "//" } \
	!full || dir { if (dir && bare) run--; flush() } \
	{ i = index($$0, "//"); if (!i || dir) next; c = substr($$0, i + 2) } \
	index(c, em) || index(c, en) { say(FNR, "em or en dash") } \
	full { gsub(/"[^"]*"|`[^`]*`/, "", c); if (c ~ /[A-Za-z0-9)]; |;$$/) say(FNR, "semicolon") } \
	END { flush(); exit bad }'

# No script-src here allows 'unsafe-inline', so an inline script or on* handler
# in a template only shows up as a CSP error in a browser. The portfolio's early
# script is the one inline block, and its CSP carries the hash.
check: inline-check
inline-check:
	@bad=$$(grep -rnE '<script( [^>]*)?>|[[:space:]]on[a-z]+="' sites/*/templates template/templates 2>/dev/null | \
		grep -vE '<script [^>]*src=|application/(ld\+)?json|<script>\{\{ earlyScript \}\}</script>'); \
	if [ -n "$$bad" ]; then echo "inline script or handler, which the CSP blocks:" >&2; echo "$$bad" >&2; exit 1; fi

vet:
	for s in $(SITES); do echo "vet $$s"; (cd sites/$$s && go vet ./...) || exit 1; done

test:
	for s in $(SITES); do echo "test $$s"; (cd sites/$$s && go test ./...) || exit 1; done

# ------------------------------------------------------------------ new sites

# template/ is a site with its hostname left as __SITE__ and its first label as
# __LABEL__. It sits outside sites/ so nothing above mistakes it for one, and it
# has no web/ of its own, since a copy kept there would drift. A new site takes
# its web/ from WEB_FROM, which has the common server.go and no third party
# module for the new site to inherit.
TEMPLATE = template
WEB_FROM = sites/isaacbythewood.com

# $(1) is the directory to write and $(2) the hostname it serves.
scaffold = label=$$(echo "$(2)" | cut -d. -f1) && \
	mkdir -p "$(1)" && \
	cp -R $(TEMPLATE)/. "$(1)/" && \
	rm -rf "$(1)/frontend/node_modules" "$(1)/build" && \
	mkdir "$(1)/web" && \
	cp $(WEB_FROM)/web/* "$(1)/web/" && \
	find "$(1)" -type f -exec sed -i -e "s/__SITE__/$(2)/g" -e "s/__LABEL__/$$label/g" {} + && \
	sed -i "1s/^This package is [^ ]* own copy/This package is $(2)'s own copy/" "$(1)/web/README.md"

new:
	@test -n "$(SITE)" || { echo "name the hostname it will serve, like  make new SITE=notes.bythewood.me" >&2; exit 1; }
	@case "$(SITE)" in \
	*[!a-z0-9.-]*|.*|*.|*..*) echo "'$(SITE)' is not a lowercase hostname" >&2; exit 1 ;; \
	*.*) ;; \
	*) echo "SITE is the whole hostname, like notes.bythewood.me" >&2; exit 1 ;; \
	esac
	@test ! -e "$(SITE_DIR)" || { echo "$(SITE_DIR) already exists, and new never writes over a site" >&2; exit 1; }
	@label=$$(echo "$(SITE)" | cut -d. -f1); \
	for s in $(SITES); do \
		if [ "$${s%%.*}" = "$$label" ]; then \
			echo "$$s is already orchard-$$label, so this needs a different first label" >&2; \
			exit 1; \
		fi; \
	done
	@$(call scaffold,$(SITE_DIR),$(SITE))
	@GOWORK= go work use ./$(SITE_DIR)
	@label=$$(echo "$(SITE)" | cut -d. -f1); \
	echo "$(SITE_DIR) written, and added to go.work"; \
	echo ""; \
	echo "  make run SITE=$(SITE)    serves it on :8000"; \
	echo ""; \
	echo "nothing routes to it yet. for $(SITE) to answer:"; \
	echo ""; \
	echo "  1. a site block in edge/caddy/Caddyfile proxying to orchard-$$label:8000, with import hold"; \
	echo "  2. make edge, then make deploy SITE=$(SITE)"; \
	echo ""; \
	echo "a bythewood.me name needs nothing else at the edge, since the wildcard CNAME and"; \
	echo "ingress rule cover it. any other domain also needs an ingress rule in"; \
	echo "edge/cloudflared/config.yml, the name in HOSTNAMES in edge/setup-tunnel.sh, and"; \
	echo "make tunnel before make edge."; \
	echo ""; \
	echo "then a row in the tables in README.md and CLAUDE.md, an entry in monitored in"; \
	echo "sites/dash.bythewood.me/systems.go, and siteDesc and analyticsID in its site.go."

# Scaffolds the template somewhere temporary and builds and tests it there, so a
# template that stopped building fails here instead of on the day it's needed.
template-check:
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && \
	$(call scaffold,$$tmp/example.bythewood.me,example.bythewood.me) && \
	cd "$$tmp/example.bythewood.me" && \
	out=$$(gofmt -l .) && \
	if [ -n "$$out" ]; then echo "the template is not gofmt clean:" >&2; echo "$$out" >&2; exit 1; fi && \
	go vet ./... && \
	go build -o "$$tmp/bin" . && \
	go test ./... && \
	echo "template scaffolds, builds and passes its tests"
