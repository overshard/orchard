# The cron API

Every route takes a key as a bearer token. A key named with `:calendar` on the
end reaches the events, one with `:all` reaches everything, and any other key
reaches the jobs. A time sent with no offset is read as Eastern.

## Jobs

```sh
curl -H "Authorization: Bearer $CRON_KEY" https://cron.bythewood.me/api/jobs \
  -d '{"name": "Furnace filter", "cron": "0 9 1 */3 *", "message": "Change it"}'
```

- `GET /api/jobs` and `POST /api/jobs`
- `GET`, `PATCH` and `DELETE /api/jobs/{id}`
- `POST /api/jobs/{id}/run` runs it now and sends it, and `POST
  /api/jobs/{id}/try` runs it without sending anything
- `GET /api/runs?job=&result=&limit=`, where a run's `result` is pushed, quiet,
  failed or missed
- `GET /api/preview?when=`, `?cron=` or `?at=` reads a schedule without saving it

A job is `name`, `kind` (`notify`, `prompt` or `quote`), `when`, `at` or
`cron`, `message`, and optionally `title`, `priority` (ntfy's min to urgent)
and `link`. A `notify` pushes its message, a `prompt` hands it to the model
with web search and pushes only when the answer is worth it, and a `quote`
reads the message as a ticker. `when` takes plain words like `every weekday at
7:30am`, `mon and thu 8pm`, `on the 1st every 3 months`, `in 2 hours` or `dec
24 at 9am`, and a cron line or a timestamp too. A cron weekday can be `thu#4`
for the 4th Thursday of the month or `mon#l` for the last Monday.

## Events

```sh
curl -H "Authorization: Bearer $CRON_KEY" https://cron.bythewood.me/api/events \
  -d '{"text": "dentist march 4 at 3pm", "uid": "dentist-0304"}'
```

- `POST /api/events/parse` takes `{"text": ...}` and answers with what the
  quick add box would make, its next four dates, its alerts, a `say` line and
  any problems, without saving anything.
- `POST /api/events` takes `title`, `category`, `start`, `end`, `start_time`,
  `end_time` or `all_day`, `rrule`, `exdates`, `notes`, `alerts` and `uid`, or
  `text` to parse and save in one go. It answers with the event, its next
  dates and a `say` line. Sending a `uid` again saves over that event, and its
  exdates with it, instead of adding another.
- `POST /api/events/batch` takes `{"events": [...], "dry_run": bool}` and saves
  all of them or none.
- `GET /api/events?q=&from=&to=&category=` lists occurrences, the next 60 days
  by default, plus an `undated` list of todos with no date, the open ones and
  the ones done in the last week.
- `GET`, `PATCH` (with the `version` it was loaded at) and `DELETE
  /api/events/{id}` work on one event. A todo sent with no `start` stays
  undated, with no alerts, until a `PATCH` gives it a date.
- `POST /api/events/{id}/occ/{date}` takes an `action` of `skip`, `putback`,
  `done`, `undone` or `move`, the last with `to`, `start_time` and `end_time`.
- `POST /api/events/{id}/done` and `/undone` tick an undated todo.

## Import

`POST /api/import` takes an .ics file as the body, with `?dry_run=1` to see
what it would do first, `?from=YYYY-MM-DD` to leave out anything that ended
before then (repeating ones are always kept) and `?retag=` as a JSON object of
uid to category. It answers with how many are new, updated and skipped, the
categories it picked and anything it flagged. Entries already here are matched
by uid and updated, and the whole import is one group. A file over 2MB is
refused.

```sh
curl -H "Authorization: Bearer $CRON_KEY" --data-binary @calendar.ics \
  "https://cron.bythewood.me/api/import?dry_run=1"
```

## Changes

Every write answers with a `group`. `GET /api/changes` reads the log, and
`POST /api/changes/{id}/undo` and `POST /api/changes/group/{group}/undo` undo
one change or a whole group.
