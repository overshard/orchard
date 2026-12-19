# work.bythewood.me

A pretend remote desktop. It looks like a session on an office Linux box where
four AI agents answer mail, fill in a spreadsheet, watch a paper market and fix
code. None of it is real, every name, ticker and number is made up in the
browser, and nothing is stored or sent anywhere.

A visitor can type at the prompt, edit a number in the sheet, answer a mail,
pick a ticker, switch workspaces and disconnect, and each one gets an answer.

## Requirements

Go and bun. It reads no secrets, so there's no `.env`.

## Running it

```sh
make run      vite watch + go run, on :8000
make build    release binary into ../../bin/work.bythewood.me
make clean    delete build/ and node_modules
```

From the repo root `make deploy SITE=work.bythewood.me` builds the image and replaces
`orchard-work`.

## Layout

`main.go` wires the routes, `site.go` holds the hostname and the rest of its
identity, and `templates/` is embedded in every build. `frontend/` is the Vite
source, which builds into `build/dist/`, and a release build embeds that too.
`web/` is this site's own copy of the HTTP layer every site here shares.

## Things that will bite you

- `go run .` on its own exits at startup, because there's no Vite manifest
  until the frontend has built once. `make run` waits for it.
- `web/` has to stay byte identical to every other site's copy, and
  `make check` at the root fails when it isn't.
- The image ends at `FROM scratch` with no CA bundle, so the first fetch over
  TLS fails x509 until the Dockerfile copies one in.
