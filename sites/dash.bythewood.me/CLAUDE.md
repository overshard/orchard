# dash.bythewood.me

Working detail for this site. The repo-wide rules are in `CLAUDE.md` at the root, and the look is in `DESIGN.md`.

Markets, Hacker News, Lobsters, the weather and a health strip for every other
site, all on one page that updates itself. It is public and has no login, which
is the constraint everything below follows from.

**Yahoo's `v7/finance/quote` is gone.** It answers 401 Unauthorized to anything
that has not carried a cookie and a crumb through their handshake, and it is the
endpoint every tutorial still points at. `v7/finance/spark` and
`v8/finance/chart` both still answer with no session at all, and spark takes the
whole symbol list in one request and returns the same meta block plus the
intraday closes, so the entire markets panel costs one call per poll. It needs a
browser-like User-Agent or the response is a block page, and Yahoo's edge sends
`cache-control: max-age=10`, so polling faster than that returns bytes you
already have.

**Hacker News comes from Algolia, not from the official API.** The Firebase API
hands back 500 bare story ids and charges one request per story to resolve each
one. `hn.algolia.com/api/v1/search?tags=front_page` returns all thirty with
titles, scores and comment counts in a single response.

**The index cards draw one day from 4am to 8pm New York time**, the future
before 9:30 and after 4pm and the cash index between, with the regular session
shaded. Each part is a percent off its own 4pm close on a base of 100, since the
future trades at a premium to the index and raw prices would step at the swap.
After 8pm the line and the figure hold the day's last print until the next 4am,
and over a weekend that's Friday's. The figure is the cash index during the
session and the future outside it, driven by a New York clock in `market.go`
rather than by a holiday calendar. There is no calendar,
and the case it would catch is caught instead by the age of the S&P's own
quote: a cash index that has not printed in half an hour during what the clock
calls regular hours means the clock is wrong.

**The health strip asks the bridge first and the public hostname only as a
fallback.** Cloudflare will serve a cached 200 for `/healthz` long after the
origin behind it has stopped answering, so a public probe is not evidence a site
is up. A row built from the
fallback says `cached` rather than `up`.

**What logging hands over is counts and nothing else.** `/aggregate` returns a
record, error and 5xx count per source plus the watchdog's up flag, never a
message, a path, a status code or an address, because dash publishes it to the
internet. Caddy refuses the path on the public hostname the same way it refuses
`/ingest`, and a test on each side asserts the field list rather than trusting
the handler to stay honest. It also sends the disk's free space and the backup
heartbeat, which dash ignores since the page is public and the host's disk and
backups aren't anyone else's business.

**Everything is fetched once and pushed to every browser.** One poller per
source writes into a store and the store broadcasts the whole state as JSON over
`/events`, so ten open tabs still cost one request upstream. The markets poll
drops from 30 seconds to 5 minutes when nobody is connected, which keeps the
page warm for the first visitor without polling Yahoo all night for no one.

**`web/server.go` here sets `WriteTimeout: 0`,** which makes it dash's own
variant of that file. Go's write bound covers the whole response, so any value at all is
a ceiling on how long a stream may stay open. An idle stream is held up by a
comment frame every 25 seconds instead, which is inside Cloudflare's 100 second
idle drop.

**Caddy's `encode` takes a matcher in this site's block** rather than the
blanket one in `(site)`, because a compressed `text/event-stream` buffers, and
`/events` is in it.

**The BRIEFS rerun and the host check are the only things on dash that know who
is looking.** The home page can come out of Cloudflare's cache, so it is the
same for everybody and `GET /api/rebuild` and `GET /api/host` answer `no-store`
whether the `bw_session` cookie is live. `POST /api/rebuild` checks the session
itself, refuses anything but JSON, and refuses a `Sec-Fetch-Site` other than
`same-origin` because another bythewood.me host is same site and carries the
cookie.

**Every card on the strip is drawn against one New York trading day.** It runs
9:30 to 16:00 and rolls at the open rather than at midnight, weekends included,
so gold and crude and bitcoin reset in the morning with the exchanges instead of
whenever Yahoo thinks their day starts. Bars before the open are dropped and
whatever prints after the close stretches the window, and the eight cards share
one window so the right edge of one means the same hour as the right edge of the
next.

**A card whose market shut gets its dead stretch marked.** The VIX stops at the
bell and the seven cards beside it keep trading, so it ends its line about 60%
across an evening card, and an empty right hand third on one of eight reads as a
broken card rather than a closed market. It takes a faint dashed rule at the last
print and the amber cursor is dropped, since on every other card that cursor means
here is now and it would be saying the opposite thing in the same place. The space
right of the rule is left alone, because the dotted baseline already runs the width
of the card and a filled block there shouted over everything else on the page. A
card only counts as shut once it is more than half an hour behind the latest bar
anywhere on the strip, because the futures normally trail bitcoin by about ten
minutes without either having stopped.

**The previous close comes off the bars for anything that trades around the
clock.** Yahoo dates bitcoin's day by UTC and a future's by its contract, so
their own `chartPreviousClose` measures from a different moment than the S&P's
and the eight cards disagree about what day it is. The four cash indexes and the
VIX keep Yahoo's number, since theirs is already the 4pm one and it is what every
other site quotes.

**The strip goes out as two requests, at two ranges.** The cash indexes only need
the day they are in, and everything else needs enough history to find 4pm
yesterday, which over a weekend is three days back. `1d` and `5d`, and it is
still two batches because the split lands under the ten symbol limit either way.

**The earnings panel is the top hundred of the S&P 500, and that takes two
sources.** Nasdaq's screener answers every US listing sorted by market cap in one
call, and `sp500.go` holds the index membership, because a cap floor on its own
fills the panel with ASML, TSM and ARM.

**Nasdaq drops the time of day once a date is in the past.** An upcoming row says
`time-pre-market` or `time-after-hours` and the same row a week later says
`time-not-supplied`, so which of the two sessions around a report carried it is
not knowable from the calendar. The reaction takes the one that moved, which is
right for both cases and does not matter when neither moved. The presence of an
actual EPS is what sorts a row into reported or upcoming, except that Nasdaq
only fills the actual in around 2am the next day, so a before the bell row past
9:30 and any row from the weekday before with no actual reads OUT, reported with
its estimate and a move. An after hours print gets no move until the session
that hears it has traded, since the only one there is came before the news.

**Nothing free publishes guidance.** A beat the market sold is the closest this
gets, so a row where the result and the move disagree by more than 1.5% is
tagged `SOLD THE BEAT` or `BOUGHT THE MISS` and the panel says nothing else about
the outlook.

**A notice is named by the thing and never by when it was seen.** Every frame
carries `notices`, each poller rebuilding its own kind, and the browser remembers
which ids it has shown and counts the ones on the page at load as seen. A market
move is the close it's measured from and its direction, a warning is its VTEC event
number rather than the NWS id that changes with every update, and a major story is
its lead's URL, which is what keeps a restart or a reconnect from notifying twice.
Market notices are the act bars in `marketBars` in `notices.go`, read off the
live cards on every poll. Watch is never pushed, because a 1% S&P day or a VIX of 22 is an
ordinary week. The S&P and the Nasdaq share one notice a session per direction,
evening futures count as the day they still carry, and the VIX only notifies on
the session it crosses 30, or a week above it would be a notice every morning.
News only notifies when TODAY's read is major, seven in ten outlets on one story,
and the rater gave that story a 4 or 5, since a story can be everywhere and
change nothing. The notice is the outlet's own headline and link, and a lead that
changes outlet between slots can notify a second time.

**The briefs are the one thing on dash a model writes.** The markets desk runs
at 7:00, 9:00, 11:00 and 16:05 New York time, and news and feeds run every hour,
each hour framed as the named slot it falls in, since a run costs about a cent
and a feed that timed out at one slot shouldn't leave a card empty for hours.
`briefnews.go` and `briefmarkets.go` read eighteen news feeds
and seven market feeds, `briefstories.go` groups the same event across outlets
and ranks the groups by how many outlets carried them, and the two desks ask
llm.bythewood.me for a markets line and a TODAY summary under a JSON schema,
one desk after another as `brief.go` schedules them. The model cites events by number and Go turns those into
links, so it cannot make up a URL, and a news point it could not cite is dropped.
Each feed carries its AllSides lean, which is counted per point (`L1 C3 R1`) and
never shown to the model, and a story only one side's outlets ran is marked as
that rather than left out. Common words of the day are dropped before grouping,
or two stories about the administration share four words and become one, and a
name like the Supreme Court counts as one word. A point only links to and gets
its TL;DR from the tellings that share its words, since a wrong grouping still
happens. A feed that doesn't answer is stood in for by its last good read for
six hours, since Google News refuses some of the AP and Reuters searches. The
model rates every event in one call first, each rating carrying the event's
number so a skipped one can't shift the rest. A rating is a topic and an impact from 1 to 5 on an ordinary
American's money and life. Crime, trials, one-off incidents, human interest,
sport, celebrity and local stories are dropped in Go unless seven or more
outlets ran them, so what TODAY leaves out is decided off the labels and not
by the writer, and so is anything rated 1. A minor label
rated 4 or 5 is kept anyway, since the rater files futures falling after an
attack under incident. An event only one outlet ran needs a 3, and its 3s
rank after everything else, since dropping them all left TODAY three points long
and letting them rank freely made half the panel one outlet's picks. Go keeps the
ten highest rated and the writer only rewrites them as headlines, so the
order on the page is the impact order. The writer sees every outlet's title and
summary for each of its events, not just the lead's. The markets line is always the last
session, today and the next, and on a weekend it's the week just gone and a lean
on the week ahead, scored against that week's move. A session that already happened gets its up or down
from the daily closes in Go, and when its line cites no story it carries what
the brief after that session's close said, or else is only the move, since
uncited it blamed one day on the next day's news and by the next midday the
feeds have dropped most of that session's stories. A closed line can only cite
an event about US stocks or the Fed, and not an after hours report on the
session it followed, since it blamed a Wednesday on the UK Budget and a close on
Amazon's results from after the bell. Each session gets up to a third of the
events before the rest are filled by rank, since an evening's stories are all
the next session's and crowded the last one out, and a wrap of the close filed
that evening or overnight counts for the session that closed. The forward lines lean on the Fed's meeting
dates (copied into `calendar.go`, add next year's in December), the BLS and BEA
release calendars and two documented patterns, the turn of the month and the
drift into a Fed decision. Above TODAY's headlines sits a read of the day, its
level counted in Go from the share of outlets on the top story (seven in ten is
major, four in ten or under is quiet) and one headline per most carried story
from the model, each its own schema field so a headline stays tied to the event
it's about, and the model only sees the events the read covers. Hacker News and
Lobsters each get a pulse level computed in `pulse.go` on every poll, since a
thread takes off inside an hour. Blowing up means fresh and already high, a huge
thread from yesterday is only a big thread, and Lobsters runs on about a tenth of
Hacker News' numbers. Under it sits a third desk, `feeds.go`, which at each slot
reads both front pages plus the top three comments on the five busiest threads
(Firebase for HN, since it lists replies in the site's rank order and Algolia
doesn't) and writes a read of about twenty words on
what the page as a whole is about and what the commenters make of it. BLS answers 403 to any User-Agent without a contact
address in it, browsers included. The latest brief per desk lives
in `briefs.json` on the volume, so a deploy shows them rather than nothing, and
a missed slot runs on start. Every brief is also appended to a file for its
month, `briefs-2026-11.jsonl`, and
every forward lean to `leans.json`, where it's scored against the S&P's close
the day after its session and logged as `brief lean scored` with the running
record, so how often the leans are right is a query and not a guess. Every
slot before a session makes a call on it and only the last one counts, and a
forward line is kept as it was while the S&P's price hasn't moved, so a lean
only changes when the market has given it a reason to. The 9:00 slot
is there because CPI, PPI and the other 8:30 releases are out by then and it
still lands before the open, so its TODAY is a lean like 7:00's and the calendar
tells it which releases already came out. `LLM_KEY` in `.env` from `make dash-key`, and
without it the panels say the briefs are off.

**A line has to be in its sources before it ships.** A model's own idea of who
holds an office, which party they're in or what day the Fed meets can be out of
date, so `checks.go` holds every number and capitalised name in a line to the
text it was written from, the events it cites for a TODAY point, its own event
for a read field and the numbers, calendar and cited stories for a market line.
A line that fails, or a read field or point that isn't about the event it
cites, gets one retry naming the problem and is dropped after. A party tag the
source doesn't carry is cut, and links follow only the cited events a point is
about. A market line may name its own sessions' weekdays and its own move, and
a forward one the week so far, without a story having them. A forward market
line never names a day ahead, so Go writes each one's calendar beside it (`FED
2PM · GDP 8:30AM`) and the move the VIX prices for it, VIX over the root of 252
for a session and 52 for a week.

**Over a weekend the markets desk runs twice.** Saturday at 7:00 looks back on
the week off the archive's closed lines, since the feeds have dropped most of the
week's stories by then, and Sunday at 18:15 once futures have opened. Sunday
keeps Saturday's LAST WEEK. The page shows the lean record beside what always
saying higher would have scored on the same calls.

**TODAY reads the archive too.** A point is NEW when the last brief didn't
have it and UPDATED when an outlet has reported on it since, its card shows
what TODAY said about it on up to four earlier days in the last five, and the
head line carries thirty days of the top story's share of outlets. The first two
match stories by a shared link or three words of substance.

**Every model call is Claude Haiku 5.5 through the gateway.** `model.go` posts an
OpenAI chat completion with a `json_schema` response format, and the gateway
turns it into a structured output, so the answer always parses. It drops
sampling fields and strips `maxLength`, `maxItems`, `minimum` and the like, so
a prompt says how long a line is and Go holds every count, like the three
sources a market line may cite. A refusal comes back as a 422 and fails that
desk, which is tried again in a quarter hour like any other failure. The desks
run one after another and so do the calls inside them, which keeps a run well
under the gateway's per key rate. Most of a run's input is the article text
the TL;DRs read, and a full run costs a few cents at most.

**BRIEFS in the rail reruns every desk now, signed in only.** The POST queues a
run for the briefer's own loop, so it never overlaps a slot, and a slot that
comes due while one is queued leaves it to that run. It's refused while any run is going and for ten minutes after the last
forced one finished, since a run spends most of an hour's article and comment
budget. A forced brief's `slot` is the time it ran, so the slot it beat isn't
owed again, and its lean is just the latest call on that session, which is the
one `record()` counts. Before 7am it's framed as a morning.

**The on air banner reads Twitch first and Kick only when Twitch has nothing.**
YouTube answers the VPS with its "confirm you're not a bot" page and its Data
API needs a key, so it isn't read. Twitch is its GraphQL endpoint with the web
player's public Client-ID, since Helix wants a registered app. Kick is its
public `api/v2/channels/theburntpeanut`, whose `livestream` is null when he's
offline, and it sits behind Cloudflare so it may get blocked some day. Offline
only needs one of the two to have answered, or a dead source would hold the
banner up forever. A stream that drops and comes back inside half an hour keeps
its notice id, whichever platform it comes back on, so a reconnect doesn't
notify twice.

**Every feed row carries its top comments and a read of them.** The news poll
fetches the top three top level comments for each HN and Lobsters row into a
cache keyed by discussion URL and only looks again after 45 minutes, since every
HN comment is its own Firebase request. The feeds desk fetches eight for each of
the ten rows and writes one or two sentences per thread on what most of the
commenters think and where they split, kept on the brief as `threads` and copied
onto the rows by URL with the time it was read. A thread the last slot read
keeps that read until it has half again the comments it was read from, and its
article's TL;DR for good, since most of the front page is still there a slot
later and the model calls are most of the desk's time. A thread that turned up after
the last slot has comments and no read, and its card says the next brief will
write it.

**The cards' TL;DRs come off the article pages, read at each slot.** The feeds
desk fetches each row's link and the news desk every outlet a TODAY point links
to, and `article.go` pulls the text out with `golang.org/x/net/html`,
its one dependency: the paragraphs in `<article>` or else the page, with script, nav,
header, footer, aside, form and figure cut first, and the meta description when
that leaves under 400 characters. Google News links only redirect with script
and are skipped, so AP and Reuters fall back to their feed description. Every
site shares one `articles` budget and never trips the breaker, since one
paywall's 403 says nothing about the next site. About four in five HN and
Lobsters links give a TL;DR.

**Nasdaq only fills in an evening report once its date has passed,** so an after
hours print is heard about the next morning at the earliest. A quick check asks
for today and the weekday before every quarter hour from 6am to 8pm on weekdays,
and runs the full earnings poll only when it finds a print the last one did not
have, or one whose figures changed, since a full one is up to twenty requests.
Each new or revised print is logged as `earnings reported` or `earnings revised`
with Nasdaq's figures, because the panel only holds the latest version and a row
that read MISS in the morning and BEAT the next day left nothing to look at.

**`range=1d` for BTC-USD is the UTC day and not the last 24 hours.** It rolls at
8pm New York, so a `1d` poll just after that has a handful of bars and draws a
straight line across the card, which is why bitcoin is in the `5d` batch.
`carrySparks` stays as a guard against Yahoo having a moment, and it keeps the previous shape when a poll returns fewer than five
points and the last one had more, within one symbol and one trading day so a card
never shows yesterday's chart or the other instrument's. Only the shape is held
back, the price and the percent are always fresh.

**ADVISORIES only shows the big things.** A row is a CISA KEV entry from the
last 30 days whose vendor and product are on `kevWatchlist`, or a high or
critical advisory from OSV, a project's own GitHub repository advisories or
Mozilla's advisory repo, all in `advisories.go`. Everything else stays off it.
Chromium isn't on the watchlist yet, though the Brave at browser.bythewood.me
is built on it. KEV already carries every Windows zero day on Patch Tuesday,
so MSRC isn't read.

**PATCHED is checked against the host, and only a signed in browser sees it.**
A public page saying which version runs or that a fix is missing would be a
map for an attacker, so `/api/state` and the page carry only what's exploited
and what Debian fixed it in, and `Advisories.Host` goes out on `/api/host`,
no-store and session checked, which `live.js` lays over the rows. Compose mounts the host's
`/var/lib/dpkg/status` read only at `/host/dpkg/status`, and `/proc/version` in
the container is the host's running kernel, which is what counts until a reboot.
An exploited CVE in a Debian package goes to the tracker page for that CVE, and
the trixie fixed version is compared to the installed one with dpkg's ordering.
Debian marking it `unimportant` reads NOT AFFECTED, which is how the musl only
OpenSSH bypass shows. Anything dash can't see the version of reads CHECK when
exploited and FIXED when it's only high or critical. A repo watch with a
running URL, Vaultwarden's, asks that container its version over the bridge and
reads PATCHED or UPDATE the same signed in way.

**INCIDENTS reads Statuspage's unresolved endpoint** for OVH, Cloudflare,
Anthropic and GitHub. OVH has a Statuspage per product line, public cloud and
network cover the VPS, and it tags a global incident with every region's
component, so its rows match on the incident name alone. A row only lights when
an incident touches Vint Hill, the tunnel, Claude Code or a model, or git, and only a major or
critical one sends a notification. Under each is 14 days of its history from
`incidents.json`, a few hundred kilobytes a page, so it's read hourly on its
own budget. Cloudflare's last fifty incidents only reach back about that far.

**The band answers first and lists second.** A verdict line over both panels
says what wants doing, then INCIDENTS as four tiles across, then ADVISORIES
split into TO DO (open and check) and HANDLED folded one line per product. The
split, the fold and the verdict are written twice, in Go for the first render
and in `live.js`, since the signed in overlay can move a row between groups.
Keep `todoAdvisories`, `handledAdvisories` and `securityVerdict` in step with
`handledGroups` and `renderVerdict`.

**GitHub allows 60 unauthenticated API calls an hour per address,** and the repo
advisories and Mozilla's file listing are about a dozen a run every three hours.
The Mozilla YAML files never change, so each is fetched once per process.
`ADVISORIES_LIVE=1 go test -run AdvisoriesLive -v .` prints what the panel would
show against the real upstreams.
The panel is saved to `advisories.json` on the volume after every run and loaded
on boot, and a run within three hours of the saved one is skipped unless it was
partial, so a run of deploys doesn't spend GitHub's hour of unauthenticated
calls and a source that failed is retried on the next half hour.

**DAY is a score from 0 to 100 for how the day is going, built in `day.go` from
what the other panels already hold.** It makes no requests of its own. Each
part is a list of signals, each one points off an ordinary 50, and the page
shows every signal so the score can be argued with. Weather is the felt
temperature, the sky now, rain in the hours ahead, the day's swing, wind, AQI,
pollen, UV and NWS alerts. Markets is the S&P, the Russell, the VIX, the five
day move, the drawdown, how many sectors are up, oil and the ten year. News is
the impact weighted tone of every rated event, how many heavy stories were bad
or good, whether one story is everywhere, and the top story's share against the
month. Tech is watchlist products exploited or critical this week, major or
critical incidents at the providers, outage and breach words on both front
pages and the feeds desk's tone of each page. The calendar is the weekday,
holidays and the day before one, a long weekend, the holiday season and the
hours of daylight. The tone is the one thing a model gives, a field from -2 to 2
on the rating call the news desk already makes and on each feed read, so it
costs no extra call. Weather, markets and news are 25 each, tech 15 and the
calendar 10, and the total is the weighted average of the parts that are known.
The calendar alone doesn't make a total, so a cold start reads WAITING. It's
rebuilt in `Store.update` on every frame, so it can never disagree with the
panels it reads. A severe or extreme NWS alert caps the weather part instead of
nudging it, and any part of 10 or more under 20 gets called out under the
gauge, since one awful part can average away. Holidays are worked out from
their rules so nothing needs adding each year. Each New York day's last total
goes to `day.json` on the volume, written from the minute ticker, for the
thirty day strip.
