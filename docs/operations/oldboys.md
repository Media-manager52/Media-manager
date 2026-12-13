# Native OldBoys indexer

Open **Kilder → OldBoys-nøgler → Tilføj nøgler** in the owner UI. Enter
the **API Token**, **Pass Key (PID)**, and **RSS Key (RID)** as values from the
OldBoys account, rather than full RSS/download URLs. All three are replaced
together. After saving, the fields clear; reloading reports only whether a
credential set is saved. There is no API to read the values back to a browser.

After saving, choose **Validate and enable OldBoys**. Validation makes five
paced requests: a matching Danish TV search, its randomized negative control,
a matching Danish film search, its negative control, and one strictly validated
NZB download. The NZB is discarded; validation creates no AltMount job. A failed
control leaves the provider disabled. The disabled legacy proxy row is converted
to native kind `oldboys`, preserving its provider UUID; the proxy is not started.

Native requests contact only `https://oldboys.pw`: `/api/nzbs/filter` uses the API
Token as a bearer credential, category 1 for films and 2 for TV. The verified
`/nzbs/download/<numeric-ID>.<PID>` route uses the **Pass Key (PID)**. The RSS Key
(RID) is stored with the account set but is not needed by this download contract;
using RID there returned 404 in the bounded live check. Provider links and every
redirect are rejected. Network sends use direct IPv4, `MediaManager/1`, the
shared durable request scheduler, a two-second minimum interval (OldBoys
reports 30 requests per minute in its rate-limit headers; older installations
keep their stored interval until it is changed with
`PATCH /api/v1/settings/integrations/{id}`), one request in flight, and conservative rolling limits of 1,000 searches/100 grabs per 24h.
These fallback limits are not a claim about the owner's subscription allowance.
The owner can record the account's real daily limits with
`PUT /api/v1/settings/oldboys/budget` and a JSON body such as
`{"query_limit":5000,"grab_limit":100}` (`grab_limit` is optional and keeps the
current value; allowed ranges are 1–50,000 searches and 1–5,000 grabs). Only the
two limits change: the provider stays enabled, pacing/window/scope/credentials
are unchanged, the change is audited as `oldboys.budget_set` with
`budget_source=owner_stated`, the next search or retrieval uses it, and
recommissioning keeps an owner-stated budget. Native page rotation is anchored
on `commissioned_at`, so a budget edit does not send workflows back to page one.

For scheduled acquisition, only catalogue movies/series with original language `da` use this provider;
release titles must also contain a standalone `DANiSH` token. OldBoys serves films and TV series only; stream lists of sports events never
ask it. Stream lists search a film by title and year and accept NORDiC, DANiSH, DANSK, NorTekst-style and DK tags; MultiSubs
alone is not Danish. Each scheduled
scan makes one request, rotating at most four 25-row pages across complete scans.
Native search progress starts at page one independently of older Newznab searches.
TV scans include a title-only shape so multi-season collection titles are found;
title/ordinal/calendar shapes each rotate through at most four pages.
TV queries cycle through title-only, calendar-year and ordinal labels when the workflow has an
unambiguous frozen annual mapping. No website scraping, fake Newznab CAPS,
provider ID invention, guessed media sizes or credential-bearing locators are
used. Missing IDs, sizes and subtitle evidence remain unknown. Native Danish TV
identity can be bound to an exact saved original/canonical title immediately
followed by a scene scope/year token. This is labelled inferred catalogue
binding, never an observed provider ID. Conflicting IDs, wrong titles, remake
years and unresolved episode mapping still fail the existing admission rules.
A native explicit range such as S01-S16 records inferred declared season
membership; it does not claim an observed episode inventory or fabricated IDs.
Admission requires the requested season within the catalogue-bounded range and
retains the quality policy. The download remains one opaque original NZB.
Post-download collection evaluation selects only files belonging to the frozen
requested scope, keeps the full inventory digest, and rejects missing, duplicate,
unsafe, ambiguous or out-of-range media. Other plainly numbered files from the
declared collection remain retained and are not published by that workflow.
Acquisition still follows the existing per-workflow job/round lifecycle; this
change does not create a shared physical download job across multiple workflows.
Output inspection, subtitle policy and exact Plex confirmation remain required.

Saving replacement credentials disables native OldBoys in the same transaction
and requires validation again. Each search/download and final activation checks
the exact credential/configuration snapshot; replaced credentials, superseded
validation attempts and stale search results cannot enable or select releases.
Owner validation uses `POST /api/v1/settings/oldboys/commission`; source/status
screens report native commissioning and pacing separately from Newznab CAPS.

The API needs `OLDBOYS_CREDENTIAL_ENCRYPTION_KEY` (or its `_FILE` reference), a
server-generated 32-byte random key encoded as 64 hexadecimal characters.
Generate and store it privately in `.env.integrations` before deploying.
Missing keys disable the form; invalid keys prevent API startup. Never reuse
the owner token or a provider credential as this key.

Schema 44 adds a single-row `oldboys_credentials` table containing only an
AES-256-GCM nonce/ciphertext and an update time. Authentication binds the payload
to the OldBoys credential format; each replacement uses a fresh nonce. Raw
credentials do not enter integration config, audit details, API responses,
client storage, or logs. The owner-only GET/PUT route is
`/api/v1/settings/oldboys/credentials`; writes are bounded and invalid request
errors do not echo input. Provider clients can decrypt the values server-side.

Back up the encryption key together with the database in protected storage.
Losing or changing it makes saved credentials unreadable; re-entering all three
values under a new key replaces them. A database dump alone does not reveal
their values. Existing encrypted database backups also contain this table;
the deployment broker separately backs up `.env.integrations`. Off-server
backup and access controls remain the owner's operational responsibility.

## Series searches in Nuvio and Stremio

A series with many recent uploads can fill all four ordinary pages before
an older season appears. The first request still searches by title. When
that page is full and does not cover the requested episode, Media Manager
tries the season name (such as `S20`). If that page also fills without a
match, it tries the exact episode (`S20E01`). A season pack can match even
when the exact episode search would have returned nothing.

The search can try one more saved catalogue title and use a frozen season
snapshot to look for year or date labels. Calendar matches require a
verified series and one unambiguous episode. Media Manager never calculates
a season by subtracting the premiere year. A spin-off needs its own matching
title, including when a viewer reopens a choice saved before an upgrade.

If necessary, the remaining three ordinary title pages can still find other
spellings. Searches stop at the first page with matches or on a provider
error. The existing scheduler applies rolling limits and pacing to every
request. Simultaneous viewers share page lookups. Each query has its own
cache for up to 30 minutes (five minutes for empty pages). A slow search
can finish after the stream list opens. Reopen the episode after 30 seconds
to include late results.

The API log entry `OldBoys series search` records the season, episode, query
steps with page numbers and parsed row counts, shared or cached pages,
matches and rejection counts. It omits search text, release names, links
and credentials. A match describes a candidate. File availability and the
contents of a season pack still need verification during playback.
