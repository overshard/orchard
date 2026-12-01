.PHONY: run build frontend images resume og clean

# Geist ships .ttf inside the bun package, the only form Typst reads;
# `make frontend` is what puts it on disk.
GEIST = frontend/node_modules/geist/dist/fonts/geist-sans

RESUME_DIR = resume
RESUME_OUT = frontend/public/pdfs/resume-isaac-bythewood
RESUME_FONTS = build/resume-fonts
FONTTOOLS ?= fonttools

# Vite watches and rebuilds build/dist while Go serves it from disk. Templates
# are embedded, so a template change needs a Go restart; CSS and JS changes only
# need a browser reload, because a dev build never embeds the bundle.
#
# Go waits for the manifest rather than sleeping a guessed number of seconds.
# The server treats a missing manifest as fatal, so the startup order matters,
# and any fixed sleep short enough to be pleasant loses the race on a cold
# build/dist.
run:
	cd frontend && bun run dev & \
	i=0; while [ ! -f build/dist/.vite/manifest.json ]; do \
		i=$$((i+1)); \
		if [ $$i -gt 120 ]; then echo "vite did not produce a manifest in 60s" >&2; exit 1; fi; \
		sleep 0.5; \
	done; \
	go run .

frontend:
	cd frontend && bun install --frozen-lockfile && bun run build

# The resume PDF and the About page thumbnail of it, compiled out of resume/
# into publicDir so Vite copies both into dist. The fonts are the site's own,
# turned into TrueType by fonts.sh, which needs `make frontend` first. Skipped
# with a warning when typst or fonttools is missing.
resume:
	@if command -v typst >/dev/null 2>&1 && command -v $(firstword $(FONTTOOLS)) >/dev/null 2>&1; then \
	  FONTTOOLS="$(FONTTOOLS)" sh $(RESUME_DIR)/fonts.sh frontend/node_modules $(RESUME_FONTS) && \
	  typst compile --ignore-system-fonts --font-path $(RESUME_FONTS) --root $(RESUME_DIR) --format png --ppi 150 $(RESUME_DIR)/seal.typ $(RESUME_DIR)/seal.png && \
	  mkdir -p $(dir $(RESUME_OUT)) && \
	  typst compile --ignore-system-fonts --font-path $(RESUME_FONTS) --root $(RESUME_DIR) $(RESUME_DIR)/resume.typ $(RESUME_OUT).pdf && \
	  typst compile --ignore-system-fonts --font-path $(RESUME_FONTS) --root $(RESUME_DIR) --input web=1 --format png --ppi 40 $(RESUME_DIR)/resume.typ $(RESUME_OUT).png && \
	  echo "resume -> $(RESUME_OUT).pdf and .png"; \
	else \
	  echo "typst or fonttools not installed, skipping the resume"; \
	fi

# The social card, compiled into publicDir so Vite copies it into dist beside
# the favicons and the resume. Its own target for when only the card changed.
og:
	mkdir -p frontend/public/og
	typst compile --format png --ppi 72 --font-path $(GEIST) typst/card.typ frontend/public/og/card.png

# The release binary. -tags embed swaps assets_disk.go for assets_embed.go, so
# the Vite bundle is compiled into the executable and ../../bin/<site> is the
# whole deployable: one file, nothing beside it, no SITE_DIST to set.
#
# `frontend` is a requirement rather than ordering: the embed directive reads
# build/dist at compile time.
build: resume og frontend
	go build -tags embed -trimpath -ldflags="-s -w" -o ../../bin/isaacbythewood.com .

# Regenerate the responsive image ladder from frontend/images/. Part of `build`
# so it cannot be forgotten, and its own target for when only the images
# changed.
images:
	cd frontend && bun run images

# build/ is everything this site generates. frontend/public/og and
# frontend/public/pdfs are the exception, and stay where they are because Vite
# copies publicDir into the bundle and only looks inside frontend/.
clean:
	rm -rf build frontend/node_modules frontend/public/og frontend/public/pdfs
