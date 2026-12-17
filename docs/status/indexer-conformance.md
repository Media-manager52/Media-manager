# Newznab provider conformance

Verified 2026-09-01 with the developer-only DRI Indexer Lab
`media-manager` profile at local lab commit `90a5821`. The lab is not a Media
Manager service, dependency, credential store, or runtime fallback.

## Native OldBoys investigation (2026-10-05)

A separate bounded native probe, from Media Manager's production IPv4 network
and durable scheduler, made seven requests: four film/TV positive and randomized
negative controls, one RID retrieval (404), one scoped annual TV query, and one
PID retrieval (200). Positive searches returned Danish Operation X/Klovn rows;
both negative controls were empty. The PID body was NZB XML (122 files, 3,154
segments), despite its misleading bittorrent Content-Type; password metadata
was present and preserved in memory. No download-client job was created.
Inspected rows had no IDs, sizes or media-info evidence. Only sanitized metadata
and counts were retained in the owner's protected evidence report.

The native implementation and dedicated commissioning action are separate from
standard Newznab conformance. Enabling requires the final runtime five-control
commission, plus its own Verify/Deploy evidence. No generic Newznab CAPS or
retired proxy is used. See [native contract](../operations/oldboys.md).

### Native runtime commissioning and collection investigation

PR #43 was deployed through Verify 37337754290 / Deploy 37339782861, and the
supported owner commission enabled OldBoys at 2026-10-05 16:20:19 UTC after all
five controls passed. Normal Danish workflow searches and three deployed browser
viewports succeeded. A normal Operation X S16E06 search found no eligible release;
this is not a claim that OldBoys lacks the series.

The owner supplied release 77005, `Operation.X.S01-S16.DANISH.720p.AAC2.0-PlexLover`.
Six additional guarded paced search diagnostics proved both S16E06 and 2019
filters empty, while title-only searches returned 61 Danish rows across three
pages, including 77005 on page three (the fourth page was empty). One guarded PID
retrieval returned a valid 7,392,857-byte NZB with 124 file subjects, 99 RAR-volume
subjects and no declared episode filenames. The body was inspected in memory
and discarded; no job was submitted by these diagnostics. RAR is an existing
supported analysis path, so the obfuscated archive manifest alone does not prove
it is unsupported or playable. Actual coverage/streams require completed output
inspection. The native title-only/range follow-up addresses the discovery and
scope gap; live pack output/Plex evidence remains pending.

## Supported configured providers

The bounded profile reproduced Media Manager's real `extended=1` request
shapes. It used each provider's own movie and TV feeds to derive candidates,
then required a positive semantic result and an empty randomized negative
control. A TV semantic result required both normalized title tokens and the
requested season; title comparison alone did not pass the check.

| Provider | Verified movie shape | Verified complete-season shape |
| --- | --- | --- |
| abNZB {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `imdbid`, `season`, `extended` |
| altHUB {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `season`, `extended` |
| DrunkenSlug {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `imdbid`, `tmdbid`, `tvdbid`, `season`, `extended` |
| msgnews {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `imdbid`, `season`, `extended` |
| NinjaCentral {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `season`, `extended` |
| NZBFinder {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `imdbid`, `tmdbid`, `tvdbid`, `season`, `extended` |
| NZBgeek {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `tvdbid`, `season`, `extended` |
| Nzb.life {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `season`, `extended` |
| treasure-maps {DK} | `movie`: `q`, `imdbid`, `extended` | `tvsearch`: `q`, `imdbid`, `tvdbid`, `season`, `extended` |

Every run returned authenticated, parseable Newznab XML with zero operation
failures. Parameters not listed above remain CAPS-advertised or unknown; absence
from this table is not evidence that a parameter is unsupported. Existing
runtime allowlists therefore remain unchanged.

### Re-verification 2026-09-30

The same `media-manager` profile (DRI Indexer Lab `0.2.4-mm1`) was re-run from
the production server against all nine enabled providers, one at a time, with
each credential passed only through its process environment: 7 requests per
provider (63 in total), at least 3,000 ms apart, no redirects, no DETAILS,
GETNFO, NZB or website requests. Every provider was reachable and authenticated
with zero operation failures, including Nzb.life and treasure-maps after their
keys were replaced that day. The shapes above were re-verified, with two
additions: altHUB and NinjaCentral now also verify `imdbid` in the
complete-season shape. NZBgeek's movie probe was inconclusive this time because
the sampled candidate's derived `q` was not a title (`BluRayRIP TrueHD Atmos`);
its 2026-09-01 verification stands. A secret scan of all 190 evidence files
(exact and three levels of percent-encoding, all ten keys) found nothing, and no
lab state or secrets store was written. Runtime allowlists are unchanged.

## Provider MediaInfo and NFO evidence (2026-11-05)

Measured with a few owner-approved requests per provider; keys were never
stored or printed.

| Provider | Language attributes in `extended=1` results | `t=details` | NFO function |
| --- | --- | --- | --- |
| msgnews | `subs`, `language`, `audio`, `video`, `resolution`, `framerate` | not measured | `getnfo` (MediaInfo or release-group NFO) |
| treasure-maps | the same MediaInfo set | not measured | advertises `getnfo`, answers `No such item` (8 of 8) |
| Nzb.life | `subs`, `language`, `audio` | not measured | `getnfo` (often MediaInfo) |
| abNZB | `subs` | not measured | `getnfo` |
| NinjaCentral, altHUB | none | not measured | `getnfo` |
| NZBgeek | `subs`, `language` | same attributes as search | `getnfo` answers with its feed (unsupported) |
| NZBFinder | `subs` | same attributes as search | none (`/api/v2` JSON has usage counters, no MediaInfo) |
| DrunkenSlug | none | same attributes as search | own `t=info&id=` (HTML NFO); `getnfo` is "No such function" |

Every search attribute above is already parsed. The NFO is read before a grab
only when a release has no language attributes (`internal/acquisition/nfo_check.go`).
A replay over 159 releases Media Manager had already downloaded and inspected
(2026-11-05): of 65 that failed the Danish requirement and whose NFO would be
read, 27 would have been excluded before download; none of the 93 releases
whose output had Danish would have been. DrunkenSlug had no Danish-verified
release with an NFO, so its positive control is the other providers'.

### Unsupported treasure-maps NFO (2026-11-08, source)

The adapter no longer treats the measured treasure-maps HTTPS `/api` endpoint
as an NFO source, whether the observation supplies an `info` link or `nfo=1`.
Direct NFO inspection also returns unavailable before scheduler acquisition:
no NFO request, pacing reservation or query budget is spent. Normal NZB
retrieval, output-language inspection and all other providers' NFO checks remain.
The exception matches the configured endpoint, including its default HTTPS port,
not an integration name, release-supplied hostname, subdomain or future API path.
Local transport and acquisition regressions cover the change. No new live
provider requests or production rollout are claimed by this source note.

## Request shape of the newest-uploads read, and stated usage counters (2026-11-15)

Measured with a bounded number of owner-approved, read-only requests (no NZB
was retrieved); raw answers are owner-private. The anonymised fixtures in
`internal/adapters/newznab/testdata/` are cut from them.

- **abNZB answers differ by function.** The same 100 newest uploads were
  returned by `t=search` (`cat=2000,5000`) and by `t=tvsearch` (`cat=5000`)
  plus `t=movie` (`cat=2000`), all without `q`. The `subs` attribute (29 of
  the 100) and the `nfo` flag (all 100) appeared only in the series and movie
  answers; `attrs=subs` on `t=search` changed nothing, and the documented
  `sort=posted_asc` was ignored by both functions. Title, size and identity
  were identical. abNZB's newest uploads are therefore read as one movie and
  one series request (`newznab.FeedStreams`), each with its own reader state,
  inside the indexer's one pacing lane and query allowance.
- **msgnews states everything in `t=search`.** Subtitles, audio language,
  audio and video format, resolution and the NFO flag were identical for the
  same upload IDs across `t=search`, `t=tvsearch` and `t=movie`; it keeps the
  single request.
- **Stated usage counters.** Both state `newznab:apilimits` in every API
  answer (not in an NFO or NZB): a query count and maximum, a download
  maximum, and msgnews also a download count, with the time of the oldest
  counted request. The counter was seen to skip a request, and the stated
  times did not agree with UTC on one of them. They are therefore used only
  to tighten Media Manager's own reservations (`indexers.ProviderLimitDecision`),
  never to loosen them, and the stated release time is not believed earlier
  than an hour after a used-up reading.

## Newest uploads, stated totals and page sizes (2026-11-10)

A bounded study asked seven configured providers (abNZB, DrunkenSlug, msgnews,
NZBFinder, NZBgeek, Nzb.life and treasure-maps; NinjaCentral was left out on
the owner's decision) through their Newznab API only, paced at least 3,000 ms
apart per provider, query-class calls only. Raw answers are owner-private and
excluded from the repository.

- **Newest uploads.** Every studied provider answers `t=search` with
  `cat=2000,5000`, `extended=1` and no `q` with its newest movie and TV
  uploads, newest first, in the same item format as a search. Media Manager's
  newest-uploads reader (`internal/acquisition/feed_watch.go`) uses exactly
  this request. A provider whose list cannot be read is asked again after an
  hour, doubling to one day; its searches are unaffected. Nothing is selected
  or fetched from the list: a match only brings the title's own search
  forward or, for a title whose round is used up, opens the next round under
  the owner action's guards (invariant S20). Opening a round adds no request
  class and changes no pacing; the round's search and NZB fetches are the
  ordinary paced ones.
- **Stated totals.** Every studied provider states a total in
  `<newznab:response offset total>`. For a search the total is the number of
  matching releases; for the newest-uploads list it is a large catalogue
  figure (10,000 to several million) and says nothing about how much is new,
  so the reader does not use it and instead stops at the first page that
  contains an upload it has already seen.
- **Page sizes.** With a larger `limit`, NZBgeek and treasure-maps answered
  with up to 500 releases and NZBFinder with up to 300; the others answered
  with 100. Media Manager asks for the owner's `page_limit` when set, else
  the provider's advertised maximum, never above 500. A provider that answers
  with fewer than asked is read on from where its page ended while its stated
  total says more remain.

The reader matches an upload against waiting titles with the same title,
identity and season/episode checks as a search and only brings that title's
own search forward. It never selects or downloads from the list
(invariant S20), so a provider's list needs no language or MediaInfo
attributes to be useful.

## Bounded annual-season discovery (2026-10-05)

For series with complete, unambiguous annual frozen season metadata, runtime
scans alternate their existing `tvsearch` shape with a bounded ID-only shape
using only identity parameters already selected by that provider's configured
dialect or active recipe. The alternate omits title/year/season/episode filters;
limit, categories, extended parsing, commissioning, durable pacing and budgets
remain unchanged. There is still one request per provider per scan. Providers
whose selected request lacks a supported series ID retain the ordinary shape.
Results still require exact series identity and frozen canonical episode scope.

The Operation X diagnostic made eight guarded, sequential search calls through
Media Manager's shared adapter/scheduler from its configured IPv4 egress with
`MediaManager/1`. Both Nzb.life and msgnews returned Operation X observations
from an ID-only request; constrained season-one requests returned zero. The
result sets contained newer ordinal, broadcast-year and date-named episodes,
not positively identified releases for requested seasons 1–10. No grabs were
made by that diagnostic. These observations do not commission another provider
or prove all returned payloads playable. Local mock/integration tests cover the
alternate and its unchanged request count; rollout needs its own Verify/Deploy
evidence and normal completed-output/Plex checks.

## Observed download locators

NZBFinder search results advertise a same-origin `/api/v1/getnzb` locator whose
`id` value is the release UUID with a `.nzb` suffix. abNZB, altHUB, msgnews,
NinjaCentral, and Nzb.life advertise a same-origin `/getnzb` path containing the
exact 32-character release ID and a numeric account identifier; DrunkenSlug uses
the same path family with a 40-character ID. Those locators are not assumed to
be interchangeable with the generic `t=get` request shape. Media Manager
retains only each verified sanitized origin, path, and release identity, then
adds the configured credential in memory immediately before retrieval. Local
adapter tests verify the request shapes and reject mismatched origins, paths,
IDs, ports, duplicate parameters, and additional query parameters. The DRI
`media-manager` profile did not retrieve an NZB, so the provider responses
remain live-workflow evidence rather than conformance-lab grabs.

treasure-maps (sNZB `1.0.0-snzb`) uses a different contract, verified live on
2026-09-30 from the production server with one request per step: its feed
advertises `https://file.treasure-maps.com/getnzb/<32 hex>?r=<key>` on a
separate file host, with the same 32-character ID as its `/details/<32 hex>`
permalink. `t=get` answers `302` to `https://file.treasure-maps.com/getnzb?r=<key>&id=<id>`;
Media Manager's redirect policy strips the key from that redirect, and the file
host then answers `403` (reproduced), which is why every treasure-maps grab
failed after 2026-08-31. Media Manager therefore requests the advertised file-host
link directly, built from the stored release ID, with the credential only in the
in-memory `r` parameter and no redirect. The contract applies to the exact
`treasure-maps.com` HTTPS endpoint and 32-hex IDs only; local tests pin the
shape, reject other IDs, schemes and ports, and prove every other provider keeps
its own path. The live check made one search, one `t=get` without following the
redirect, one keyless file-host request (403) and one NZB retrieval (200), and
one search plus one retrieval for Nzb.life after its key was replaced.

At the time of this study OldBoys was not contacted. Its bearer/filter interface
is not standard Newznab and must not be enabled through the generic adapter;
the supported native OldBoys commission later enabled it through that interface.

## treasure-maps request limit (2026-12-17)

The configured treasure-maps key answered `t=caps` successfully, but every
spaced search request (movie and generic `t=search`) returned HTTP 429 with
`Retry-After: 1` and the Newznab XML body
`<error code="500" description="Request limit reached"/>`. The integration has
been disabled since 2026-12-05 with 528 consecutive `rate_limited` failures;
these checks show a provider-side request limit/quota, not a Media Manager
pacing bug. It stays disabled until the provider account/key has requests
again; enabling it now would only repeat the throttled outcome.

## Safety evidence

- At least 3,000 ms separated request starts for each provider.
- Each final conformance run used no more than seven requests; the profile has
  a hard eight-request ceiling.
- Across profile development and final verification, 155 query-class calls and
  zero grab-class calls were made. The highest per-provider total was 34, well
  below the configured 1,000-query rolling fallback.
- Redirects, website mapping, DETAILS, GETNFO, and NZB retrieval were disabled.
- Providers ran sequentially; OldBoys and unrelated integrations were not
  contacted.
- Every private evidence run passed exact and three-level percent-encoded
  configured-secret scans. Evidence is owner-private and excluded from both
  repositories.

## Adding another indexer

1. Create it disabled through Media Manager's owner API or Connections screen,
   referencing a dedicated environment variable for its credential.
2. Run only the lab's `media-manager` profile, one provider at a time. Pass the
   credential through the process environment; do not save or copy it into the
   lab state store.
3. Require valid CAPS and verified movie plus complete-season shapes. Treat
   missing candidates or ambiguous evidence as unknown, never unsupported.
4. Review only the normalized capability result. Do not import raw responses,
   provider URLs, candidate data, or credentials into Media Manager.
5. Use Media Manager's supported **Validate & enable** action. Production
   commissioning and runtime traffic continue through Media Manager's durable
   pacing, rolling budgets, sanitizer, and redirect protections.

## OldBoys credential preparation (2026-10-05)

The owner UI can accept the OldBoys API Token, Pass Key (PID), and RSS Key (RID)
into encrypted server-side storage. This is credential preparation only: no
OldBoys HTTP request is made by saving, and the disabled legacy Newznab proxy
is not commissioned or enabled. Native provider validation remains pending;
the existing provider conformance evidence above is unchanged.
See [OldBoys setup](../operations/oldboys.md).
