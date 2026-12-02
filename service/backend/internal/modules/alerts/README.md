# The `alerts` module

Every newly discovered listing that matches the alert filter lands in the in-app inbox and on the
user's Discord webhook, once: one message per listing, one daily digest, or both.

## Layout

| Path | What |
|---|---|
| `module.go`, `routes.go` | The fx module (migrations, the Discord sender, the matching and digest jobs, startup, routes), the outbox tuning (`Delivery`), the Discord switches of a delivery mode (`Preferences`) and the slices' wiring. |
| `migrations/` | `00001` schema, `00002` tables: `filter` (one row), `match_cursor` (one row), `discord_attempt` (one row); `00003` the digest: `digest_item` (matches waiting for it), `digest_cursor` (one row). The inbox and outbox are the base's `notifications` tables. |
| `listing/` | The module's own copy of the listings contract (`Reader`: `DiscoveredAfter`, `SearchProfile`, `AvailableSkills`, `CanonicalSkill`); `internal/app/alerts_feed.go` adapts the listings module's feed and tech dictionary onto it. |
| `filter/` | The alert filter: defaults, `Normalize` (validation through the gazetteer and `platform/lang`), `Match` (the rule), the delivery setting (`delivery.go`). Pure, table-tested. |
| `match/` | The job `alerts.match`. |
| `digest/` | The job `alerts.digest` and its `Schedule` (the latest digest time in a time zone). |
| `notice/` | The notification types `alerts.listing_matched` (its snapshot is the data) and `alerts.digest` (`Digest`), and the per-type Discord switches of a mode. |
| `discord/` | The `discord` channel's `notifications.Sender`: the listing message, the digest messages (`digest.go`), pacing, error codes. |
| `messages/` | The backend's message catalogue for the Discord text (`en.json`; another language is one more file). |
| `store/`, `views/` | All SQL; API shapes and the inbox cursor. |
| `queries/<name>/`, `commands/<name>/` | The slices of the `alerts` tag. |

## The filter

One row, seeded from `Alerts.Filter` in `config/config.yml` at the first start, then edited through
`PUT /api/v1/alerts/filter` (audited `alerts.filter.save`). A listing matches when all hold:

1. **Tech stack / skills or search-profile keywords**: when `skills` is non-empty, the listing must
   match at least `min(max(min_skill_overlap, 1), len(skills))` distinct selected skills (in its
   tech stack or as a whole word in its title, canonicalised through the tech dictionary). When
   `skills` is empty, its title must contain a role or a skill of the search profile (whole words,
   without regard to case or accents; a skill also by its canonical name, "golang" as "Go"), or its
   tech stack must hold at least `min_skill_overlap` (default 2) of the profile's skills. The terms
   are read through the listings contract at every run: the profile has one source of truth.
2. **Exclusions** (default none): no exclusion phrase in the title.
3. **Required spoken languages** (`allowed_languages`, default empty = any): when non-empty, every
   required language extracted for the listing must be in `allowed_languages` (ISO 639-1 codes from
   `internal/platform/lang`); listings with no stated/detected required language always pass.
4. **Seniority** (default any): one of the chosen; an unknown seniority passes.
5. **Work mode** (default all three); an unknown work mode passes when hybrid or onsite is chosen.
6. **Place**: hybrid, onsite and unknown listings need a city within an area (`geo.LookupCity`,
   `geo.DistanceKm`; defaults Budapest 40 km, Vienna 50 km, Sopron 40 km; labelled with the nearest
   area); with no city the gazetteer places, a country of one of the areas counts and the listing is
   marked "location unclear". Remote listings match unless their scope excludes every remote
   country (`geo.ScopeAllows`; default HU); worldwide and unknown scopes match.

A change applies to listings matched after it: listings already handled are not looked at again.

The filter row also holds the **Discord delivery setting** (`delivery` in `rule`; `discord` in the
API): mode `instant` (default) | `digest` | `both`, `digest_time` (default `08:00`) and `time_zone`
(an IANA name, default `Europe/Budapest`; an unknown one is `ALERT_TIME_ZONE_UNKNOWN`, 3003). A
save without it keeps the stored one. A filter stored before the setting existed reads as the
default.

## Matching (`alerts.match`, every `Alerts.MatchIntervalSeconds`, default 30 s)

In one transaction per batch of 200: claim the cursor row (`FOR UPDATE SKIP LOCKED`: a concurrent
run, or the previous release beside this one, finds it taken and does nothing), read the listings
discovered after it, skip the seeded ones (A-09), apply the filter, `Notifier.Notify` each match
(dedupe key = listing id), move the cursor. A crash before the commit loses nothing and a commit
never doubles anything. At the very first start the cursor is set to the feed's end: listings
discovered before alerts existed are not notified. Tests: `alerts_integration_test.go`
(runs twice, one transaction, seeded listings).

Metric: `cvenhanced_alerts_listings_evaluated_total{result}` (`matched`, `filtered`, `seeded`), plus
the base's `cvenhanced_notifications_*`.

## Discord (D-12, D-15)

The base's outbox delivers each `alerts.listing_matched` notification through the `discord`
sender (default channel on). The sender reads `DISCORD_WEBHOOK_URL` from the mounted secrets
folder (`UserSecretsDir`) **at every send**; without it the delivery stays pending with
`not_configured` and goes out within about an hour of the file appearing, without a restart.

- One message per listing with one embed: title (linking to the first source), company, work mode,
  location or remote scope ("location unclear" where it applies), tech stack, required languages
  (when known), salary (minor units, formatted for the locale), posting time (Discord timestamps;
  "estimated" where it is), the sources with links. Within Discord's limits (title 256, field 1024,
  25 fields, 6000 in total). `allowed_mentions` is empty: a listing never pings anyone.
- Pacing: at most `Alerts.MessagesPerMinute` (25) per process; a `429` is waited out from its
  `retry_after`, an exhausted bucket (`X-RateLimit-Remaining: 0`) holds the next send for
  `X-RateLimit-Reset-After`; a wait never runs past the send's deadline (half the base's lease):
  the delivery then stays pending with `rate_limited`.
- Retries (`Delivery`): 30 s doubling up to 1 h, attempt limit out of reach, batches that fit in a
  lease. Only a permanent answer fails a delivery: `400`/`413` `invalid_payload`, `401`/`403`
  `webhook_unauthorized`, `404` `webhook_not_found`, another `4xx` `discord_rejected`. Temporary:
  `not_configured`, `webhook_invalid` (the user can fix the file), `rate_limited`, `network`,
  `timeout`, `discord_unavailable` (`5xx`).
- The address is never logged, returned or put into an error; the base stores only the code.
  The last attempt (time and code) is kept in `alerts.discord_attempt` for the status card.

## The daily digest (`alerts.digest`, every minute)

Through the base, not around it: a second notification type `alerts.digest` with the `discord`
channel, and the base's **per-type channel preferences** decide which Discord messages go out.
Saving the setting (and every start) sets them in the same transaction: `instant`, per-listing on
and digest off; `digest`, per-listing off and digest on; `both`, both on. The inbox gets every
match whatever the mode. A per-listing delivery still pending when the user switches to `digest`
is cancelled by the base at its next claim (that listing reaches Discord in neither form).

- While the mode includes the digest, `alerts.match` also queues each match in
  `alerts.digest_item` (its snapshot, the match time), in its own transaction.
- The job claims `digest_cursor` (`FOR UPDATE SKIP LOCKED`), computes the latest digest time at or
  before now in the time zone (`digest.Schedule.Latest`: 08:00 stays 08:00 local over DST changes;
  a time the spring change skips comes an hour later; a repeated one counts once), and does nothing
  when that time is not after `last_until` or its local day already had its digest (a time moved
  later on such a day waits for the next day). Otherwise it takes (deletes) the queued matches up
  to that time and, when there are any and the mode includes the digest, writes one `alerts.digest`
  notification (dedupe key `digest:<local day>`, link `/alerts`, data `notice.Digest`: the period
  and the snapshots), marks it read (the inbox shows matches only, so it must not count as
  unread), and moves the cursor, all in one transaction. A day without matches sends nothing; in
  `instant` mode the queue is dropped. Down over several digest times, the next run sends one
  digest with everything since the last one. At the very first start the cursor is set to now.
- The Discord sender renders a digest as one message or a few (`discord.DigestMessages`): a header
  (the count and the period, Discord timestamps), then the listings grouped by work mode with each
  group's count, one compact line per listing (title linking to its first source, company, place);
  at most 10 embeds and 6000 characters per message, 4096 per description, at most 10 messages
  (the rest is counted in a closing line). The messages go out in order; a failure retries the
  whole digest (at least once, like every delivery).
- Metric: `cvenhanced_alerts_digests_total{result}` (`created`, `empty`, `instant`). Tests:
  `digest/schedule_test.go` (zones, DST days), `discord/digest_test.go` (100 matches within the
  limits, grouping, the cut), `digest_integration_test.go` (runs twice, a missed day sends once, an
  empty day, switching the mode, a time zone and a moved time).

## API (tag `alerts`, errors 9000-9999)

| Operation | Permission | |
|---|---|---|
| `GET /api/v1/alerts/filter` | `signed-in` | The filter with the profile's terms, `available_skills` and `available_languages` (read-only). |
| `PUT /api/v1/alerts/filter` | `signed-in` | Audited. `ALERT_AREA_CITY_UNKNOWN` (9001), `ALERT_COUNTRY_UNKNOWN` (9002), `ALERT_TIME_ZONE_UNKNOWN` (9003), `ALERT_LANGUAGE_UNKNOWN` (9004). |
| `GET /api/v1/alerts/inbox` | `signed-in` | Cursor paged, newest first: snapshot, read state, deliveries per channel, unread count. |
| `POST /api/v1/alerts/inbox/read` | `signed-in` | `ids` or `all`; the caller's own view state, not audited. |
| `GET /api/v1/alerts/delivery-status` | `signed-in` | Configured yes/no, pending/sent/failed, last attempt. |
| `POST /api/v1/alerts/test-message` | `signed-in` | Sends one test embed now; answers the result code. Audited. |
| `POST /api/v1/alerts/test-digest` | `signed-in` | Sends a digest of the latest 10 matches now, whatever the mode; nothing stored; answers the result code. Audited (`alerts.test_digest.send`). |

## Configuration (`config/*.yml`, key `Alerts`)

`MatchIntervalSeconds` (30; 3 in `config.test.yml` so browser tests see seeded matches quickly),
`MessagesPerMinute` (25), `Filter` (the seed: `Skills`, `MinSkillOverlap`, `Exclusions`,
`AllowedLanguages`, `Seniorities`, `WorkModes`, `Areas` of `{Label, City, Country, RadiusKm}`,
`RemoteCountries`). A filter seed the gazetteer or language catalogue cannot resolve fails startup
naming `Alerts.Filter`.
