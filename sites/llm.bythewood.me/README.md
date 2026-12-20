# llm.bythewood.me

The model gateway. Every service that wants a model asks here with an API key.
The answers come from Claude Haiku 5.5 with web search, translated from the
OpenAI shape the callers speak. Every prompt and completion is logged for 90
days unless the caller sends `X-Incognito: 1`, and the keys and the log are
behind auth.bythewood.me.

## Requirements

Go, and a `.env` from `.env.example` with an `ANTHROPIC_API_KEY` in it.
Everything sent to Claude leaves this machine.

## Running it

```sh
make run      go run, on :8000
make build    release binary into ../../bin/llm.bythewood.me
make clean    delete that binary
```

`make llm-key NAME=<service>` at the root mints a key and prints it once.
`make dash-key pond-key cron-key` mints those sites' keys into their `.env`
files, or hands llm back the ones already there, which is all it takes after
llm's volume is lost.

## Layout

`proxy.go` checks the key and forwards OpenAI style calls upstream,
`anthropic.go` translates them to the Messages API and back, `db.go`
holds the keys and the log, `spend.go` the prices and the ledger, and `stats.go`
and `pages.go` the overview, calls and keys pages. Templates and `static/` are
written by hand, with no Vite.

## Things that will bite you

- Haiku 5.5 refuses sampling parameters, so temperature and the rest are
  dropped, and structured outputs refuse length and count limits, so those are
  stripped from a schema and the prompt has to carry them.
- Web search is offered only on calls that offer tools and don't stream.
- A safety refusal comes back as a 422, never an empty answer.
- `LLM_BUDGET` is a hard stop as well as the ntfy alerts, so once the month's
  spend reaches it every Claude call and search gets a 429 until the 1st, or
  until the budget is raised in `.env` and the site redeployed. Each key also
  gets a burst of 10 calls and 1 a second after that, and `max_tokens` is
  clamped to 16384.
- A key can have a monthly cap on the keys page. Once that key's spend this
  month reaches it, its calls get a 422 with `insufficient_quota` until the
  1st. No cap means no limit, which is how dash, cron and pond run.
- Each spend row points at the call it paid for, so a call's cost is exact.
  Calls from before that link existed are priced from their token counts with
  the whole prompt as uncached input, and show with a `~`. Time to first token
  is only known for streamed calls, and a call that didn't stream shows its
  total alone.
- Without `ANTHROPIC_API_KEY` the gateway forwards chat calls to `LLM_UPSTREAM`
  untranslated, which a dev run can point at any OpenAI style server. There's
  no budget or spend on that path.
