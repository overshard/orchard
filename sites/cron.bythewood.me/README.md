# cron.bythewood.me

My calendar, with alerts and scheduled checks pushed to my phone over the
`reminders` ntfy topic. Events, todos, birthdays, holidays and shifts sit on a
month view, and anything can be added in plain words. Jobs are the checks, a
`notify` that pushes its message, a `prompt` the model looks up with web search
and only pushes when there's something to tell, and a `quote` for a ticker.
Every time is Eastern. The pages are behind auth.bythewood.me and the API takes
a key.

## Requirements

Go, and a `.env` from `.env.example`. `NTFY_TOKEN` comes from `make ntfy-token`
and `LLM_KEY` from `make cron-key`. Without the first every push is refused and
without the second checks fail, and reminders don't need it.

## Running it

```sh
make run      go run, on :8000
make build    release binary into ../../bin/cron.bythewood.me
make clean    delete that binary
```

A key comes from the Keys page, or `docker exec orchard-cron /app -newkey
<name>` when the page can't be reached. A name ending in `:calendar` reaches
the events, `:all` reaches everything and anything else the jobs. Every route,
`POST /api/import` included, is in `docs/api.md`.

## Layout

`events.go`, `rrule.go` and `date.go` are events, repeat rules and dates,
`alerts.go` fires their alerts, `quick.go` reads the quick add box and
`ics.go` imports a calendar file. `cronexpr.go` and `when.go` read a job's
schedule, `scheduler.go` sleeps until the soonest job or alert and fires it,
`model.go` asks llm for a check and `quote.go` fetches a ticker. `api.go` and
`api_events.go` are the JSON API, `pages.go`, `pages_events.go`, `month.go`,
`view.go` and `chrome.go` the pages, `actions.go` try, move and bulk pause,
`migrate_events.go` moves the old reminder jobs onto the calendar, and `db.go`
is the store. Templates and `static/` are written by hand, with no Vite.

## Things that will bite you

- Sending a `uid` the API has seen saves over that event, its exdates included,
  instead of adding another one.
- A todo with no date has no alerts, and gets its category's own once a date is
  given to it.
- An import over 2MB is refused, and so is a file with far more lines, events
  or exdates than a real calendar has.
- A push that can't reach ntfy is tried again every five minutes, an alert up
  to a little past its occurrence and a one-shot for a day, so it lands late
  instead of never.
- A repeating job missed by over an hour while the container was down skips to
  its next time and writes a missed run, at most twelve a job. One that runs
  less than daily gets a seventh of its period instead, so a yearly birthday
  down for a day still fires late.
- Try it runs a job on a type with no publisher, so it can't reach ntfy, write
  a run or mint a snooze.
- The snooze button on a push posts back to `/snooze/<token>`, and the token is
  the only credential, so it's single use and gone in a week.
- A time with no offset is Eastern and a cron line runs on the Eastern clock,
  so a 2:30am job skips the day the clocks go forward.

## License

BSD 2-Clause, see `LICENSE.md` at the repository root.
