# Stremio and Nuvio addon

Media Manager has a built-in addon for [Stremio](https://www.stremio.com/) and
[Nuvio](https://nuvioapp.space/). Media Manager serves it on its own port (7000 in the
container), in the same process as the API, so it needs no second container and its calls to
Media Manager never leave the process. It is off until `STREMIO_ADDON_TOKEN` is set.

- **Catalogs:** rows for the Media Manager library, and optionally curated rows (Danish movies,
  series, franchises, studios, kids sections) from a nightly catalog snapshot.
- **Streams for any title:** the stream list shows your verified library copy and Usenet releases
  from Media Manager's commissioned indexers, ranked and described in plain Danish (resolution,
  audio and subtitle languages, Danish speech first). Choosing a release has Media Manager prepare
  it in AltMount; it then plays straight from the read-only AltMount mount with HTTP range
  requests, so seeking works. Nothing is downloaded first and nothing is added to Plex.
- **Requests:** for titles you don't have, "Request this movie" or "Request season N" adds them
  through Media Manager's normal workflow.
- **Profiles:** an adult profile and an optional kids profile (own token, own catalog, age limits,
  an optional teen section) in the same server.

## How it fits

```
Stremio/Nuvio ──HTTPS──▶ reverse proxy route (no login) ──▶ Media Manager :7000  addon
                                                              │  in-process API calls
                                                              ├──▶ Media Manager API handler
                                                              └──▶ /mnt/altmount (read-only)
```

Stremio clients cannot log in to a reverse proxy, so the addon has its own guard: every path
starts with a long random token (`/<token>/manifest.json`). A wrong token returns 404. The token
is redacted from logs, and pages send `Referrer-Policy: no-referrer`. **Treat the install URL
like a password**: anyone who has it can watch your library and request titles.

The addon calls Media Manager's own HTTP API, answered in-process, with the player token
(`PLAYER_TOKEN`) or, without one, the owner token. It keeps a copy of the library index, read at
start and refreshed in the background every five minutes, so catalogs never wait for it.

## Setup

**Installed from the Cosmos market?** Leave **Stremio and Nuvio addon** ticked in the install
form (it is on by default). Cosmos then creates the address `stremio-<app name>.<your domain>`
without login, Media Manager creates the secret token itself, and the website shows the install
link under **Indstillinger → Stremio og Nuvio**. Nothing else to do; the steps below are for a
Compose install.

1. **Settings.** Put the addon's settings in `.env.stremio` next to Media Manager's `.env`
   (Compose reads it into the API container when it exists):

   ```sh
   STREMIO_ENABLED=true            # Media Manager creates and keeps the token
   STREMIO_PUBLIC_BASE_URL=https://stremio.<your-domain>
   STREMIO_USENET_ENABLED=true
   STREMIO_PLAYBACK_READY_FIRST=true
   ```

   With `STREMIO_ENABLED=true` the token is created on the first start and kept in the data
   folder (`addon-token`); `STREMIO_ADDON_TOKEN` sets your own instead (at least 32 URL-safe
   characters). Optional: `STREMIO_KIDS_ENABLED=true`, `STREMIO_KIDS_ADDON_TOKEN` and
   `STREMIO_KIDS_PUBLIC_BASE_URL` for the kids profile; `STREMIO_MDBLIST_API_KEY` for MDBList
   rows in the curated catalogs; `STREMIO_PLEX_SHARE_URL`, `STREMIO_PLEX_SHARE_TOKEN` and
   `STREMIO_PLEX_SHARE_NAME` for a Plex server someone shared with you. The addon reuses Media
   Manager's TMDB and TVDB keys; `STREMIO_TMDB_ACCESS_TOKEN(_FILE)` and
   `STREMIO_TVDB_API_KEY(_FILE)` override them.

2. **Data folder.** The addon keeps its state in `/var/lib/media-manager/stremio` in the
   container, mounted from `STREMIO_DATA_HOST_PATH` (default `data/stremio` in the checkout).
   Inside it: `state/` and `state-kids/` (prepared streams, release health, watch history, tile
   art), `config/` (`catalogs.json`, `catalogs-kids.json`; copies of [config](config) are a good
   start), `catalog/` and `kids-catalog/` (the curated catalog snapshots). Create it owned by the
   API's user (`MEDIA_MANAGER_UID`). Without catalog settings the addon shows only the library
   rows.

3. **Start it:** `docker compose up -d api`. The addon listens on `127.0.0.1:28095` on the host
   (`STREMIO_ADDON_PORT`) and on port 7000 on Media Manager's Docker networks.

4. **Route.** Give the addon an HTTPS address without login. In Cosmos: a route with host
   `stremio.<your-domain>`, target `http://media-manager-api-1:7000` (the API container's name)
   and authentication **off**; the token is the guard. Don't inject headers. Playback streams for
   as long as a film runs, so keep the route's timeout long.

5. **Install.** **Indstillinger → Stremio og Nuvio** on the website shows the install address,
   a button that opens it in Stremio and the configure page with the collection links. Paste the
   address into Nuvio (Settings → Addons) or Stremio's addon search. If the addon could not start
   (for example a missing public address), that page says why; Media Manager itself keeps
   running.

6. **Curated catalogs.** Nothing to set up: Media Manager keeps the catalog settings in the
   addon's data folder (`config/catalogs.json`, `config/catalogs-kids.json`) the same as the
   built-in ones. It installs them when there are none, and updates them with each new version
   as long as they were not changed locally (equal to a version listed in
   `deploy/stremio/config/builtin-history.sha256`; append the new hash when you change the
   built-in files); settings changed locally are kept. Change them on the website under
   **Kataloger → Katalogstudie**: changes apply at once, every save keeps the previous version
   for restore, and *Brug de indbyggede igen* returns to following the built-in settings. It builds each
   profile's snapshot about a minute after the first start (and again soon after its settings
   change), then every night (main 03:45, kids 04:15, Danish time). It needs a TMDB access
   token (`TMDB_ACCESS_TOKEN` or the TMDB connection on the website). Rows built from public
   MDBList lists need no key (they are read from the list's public JSON). An MDBList API key
   adds IMDb ratings and the Common Sense age ratings the kids catalogs choose by; without it
   the kids rows use TMDB certifications only and differ noticeably. Add an **MDBList**
   connection under Indstillinger → Forbindelser (or set `STREMIO_MDBLIST_API_KEY`). The addon reloads a new snapshot within 30
   seconds; the log is `refresh.log` beside the snapshot. `STREMIO_CATALOG_REFRESH=off` leaves
   the snapshots to an outside job such as `deploy/stremio/scripts/refresh-catalog-snapshot.sh`.

## Keep playing through updates: the stream relay (optional)

An update restarts Media Manager, and with it the addon: every video playing at that moment stops.
`media-manager stream-relay` is a small proxy, run outside the update (for example as
[`deploy/systemd/media-manager-stream-relay.service`](../systemd/media-manager-stream-relay.service)
from a copy of the binary that is only replaced when the relay itself changes). Point the public
addon addresses at it (`RELAY_LISTEN`, default `127.0.0.1:28096`) instead of at the addon port
(`RELAY_UPSTREAM`, default `http://127.0.0.1:28095`).

While Media Manager is away the relay holds the viewer's connection: requests wait (up to
`RELAY_WINDOW`, default 2 minutes) instead of failing, and a video that was cut off continues from
the exact byte it reached with a Range request for the rest. It only continues when the new answer
is provably the same file (a 206 at the next byte with the same total size, ETag and
Last-Modified); otherwise the stream ends as before. GET and HEAD are retried; other requests only
while the connection is refused, so a form is never sent twice. The relay needs no database and no
secrets, keeps no state, and forwards `X-Forwarded-For`, so personal limits and the sharing hint keep
seeing the viewer's address.

## Updating Nuvio profiles from the website (optional)

If Nuvio profiles are managed with a profile tool on the host (for example the owner's
`nuvio-sync.mjs check|apply` in a Nuvio Account Manager container), **Kataloger → Samlinger →
Nuvio-profiler** can run it. Media Manager never runs the tool itself: it writes
`<stremio data>/nuvio-sync/request.json` (`{"mode":"check"|"apply"}`); a helper on the host
(for example a systemd path unit) runs the tool and writes `result.json` (`mode`, `finished_at`,
`ok`, `summary`, `output` lines) and removes the request. The card is shown only when the helper
has created `nuvio-sync/enabled`.

## Who watches what

**Afspilning** on the website is a live playback dashboard (refreshed automatically while active):
each stream someone watches through the addon, with poster, title and episode, the person, quality,
source (library, Usenet, shared Plex), how far they are (as time when the running time is known),
playing or paused, bandwidth, player and address. Below it, up to 90 days of playback per person.
The overview shows a "ser lige nu" card while someone watches.

To see *who* watches, give each person an own address under **Indstillinger → Stremio og Nuvio →
Personer** and install that address in their Nuvio profile instead of the shared one. A person's
address opens one of three profiles: **Voksen** (`main`, the adult addon), **Unge** (`teen`, the
kids addon with its teen section) or **Børn** (`kids`, the kids addon without the teen section, whichever
URL is installed). Unge and Børn can be switched at any time (`PATCH
/api/v1/settings/stremio/viewers/{name}` with `profile`); the adult profile cannot. Every address the addon hands out to that person
carries their token, so their playback is shown under their name. Each person also has an own page, **Min side** (`<base>/<personal token>/min-side`, linked from the
website), with install help and a QR code, their TV settings (device and Dolby Vision) and what they
watched in the last 30 days; send that link to the person. On Min side a person can also save films and series to **Min liste**, a personal row at the top of their own address, and report a problem with something they watched; reports and replies are under **Fejlrapporter** on the website. A person can also get a **guest pass**: an address that stops working by itself after 48 hours,
7 days or 30 days (`expires_in_hours`), extendable or made permanent later without a new address.
Renaming a person keeps their address; removing a person stops it at once. Playback through a profile's shared address is shown as "Voksen (fælles link)" or
"Børn (fælles link)". The people and the history (90 days, at most 2000 sessions) are kept
in Media Manager's database; without a secret encryption key the people stay in `viewers.json` in the
data folder. A stream counts after
1 MB, so a player's quick look at a file is not a session; a stream nobody reads for ten minutes
ends. If one personal address streams at the same time from two different public IP addresses,
Afspilning records a gentle owner-only hint and offers **Lav ny adresse**; it never stops playback.
Private, loopback and carrier-NAT addresses are ignored, as are profile-wide shared links.

## Notes and limits

- Stremio identifies titles by IMDb id; `tmdb:` ids work too (TMDB search rows, titles IMDb does
  not know yet).
- Files are served as-is. MKV, HEVC and AC3 are marked `notWebReady`, so Stremio routes them
  through its own streaming server; native apps play them directly.
- Requests map the IMDb id to TMDB and refuse when the ids disagree. Specials (season 0) are added
  from the Media Manager website.
- With a TVDB key the addon's series metadata appends episodes TheTVDB already lists but IMDb does
  not yet, only when the numbering and air dates agree. Apps use it when the addon sits above
  Cinemeta in their addon order.

## Features in detail

### Nuvio release picker

Set `STREMIO_PLAYBACK_READY_FIRST=true` to rank prepared releases first and find library
files with an exact identity lookup. With Usenet enabled this mode shows up to four
distinct choices. The library lookup and search start together. The addon normally
allows 300 ms from the start for the search before returning a ready preview.
When only 4K or 1440p is ready it allows 1.2 seconds to find an HD alternative.
When both HD and a higher resolution are ready it can return them immediately.
An in-progress search keeps its valid preview available to concurrent viewers
with the same preferences. Its final result replaces the preview as soon as it
arrives. Refresh the list in Nuvio to see it. Devices can cache a previous response.

A kids preview requires
measured Danish speech, which can come from the same season in the same upload.
The requested episode's own measurement wins, followed by episode one and then
another measured episode in that season. Inherited tracks say “Sprog fra sæsonpakken”.

Ready-first lists skip speculative preparation once the profile has a usable
choice. The kids profile requires Danish programme audio. List preparation
follows the profile's `STREMIO_MEASURE_ON_OPEN` or
`STREMIO_KIDS_MEASURE_ON_OPEN` setting. Scheduled
catalog jobs and next-episode preparation continue separately. A confirmed
damaged file is excluded from saved packs for two hours, even after restart.
Reusing exactly the same path for a repaired file can delay its reappearance.

Set `STREMIO_USENET_ENABLED=true` in the private `.env.stremio` and create `state`
owned by the addon UID before starting Compose. The addon holds **no AltMount
credential**: Media Manager prepares releases with AltMount. It reads
AltMount's API key with the login saved under Forbindelser and turns
AltMount's Stremio integration on, for your own AltMount as well as the one
installed with the Cosmos app. `ALTMOUNT_API_KEY` in `.env` overrides the key;
then turn AltMount's Stremio integration on yourself. The addon calls Media Manager in-process
with the player token (`PLAYER_TOKEN`; without one, the owner token). The
player token opens only the playback routes: library, title lookup and
requests, streaming and stream preparation.

It uses Media Manager's `/api/v1/streaming/search` and
`/api/v1/streaming/releases/{id}/prepare` APIs and searches through Media
Manager's commissioned indexers and shared request budgets. Opening a title
does not create an acquisition workflow. Preparing a release asks Media
Manager for that exact release; Media Manager answers
with the file's path on the read-only AltMount mount, and the addon serves it
from the mount with HTTP Range support. It does not publish into Plex.

Install the same private HTTPS manifest URL in Nuvio's addon settings. Version
3.2.0 keeps the existing addon IDs and private install URLs. In snapshot mode it serves curated catalogs only; playback searches indexers. If the app
has cached the old manifest or stream list, refresh/reinstall the addon.

### Device preferences and stream cards

In **Indstillinger → Stremio og Nuvio → Personer**, choose **Enhed** for a
personal install address. Every device using that address shares the preference.
For different priorities use separate personal addresses. Changing the setting
keeps the existing token, profile and playback history. Shared links and older
personal links default to **Automatisk**. The owner API accepts `device` in
`PATCH /api/v1/settings/stremio/viewers/{name}`.

| Enhed | API value | Order within the profile |
| --- | --- | --- |
| Automatisk | `""` | Keep normal profile order and the configured ready-first policy. |
| 4K-tv | `4k` | Prefer higher resolution, then HDR or Dolby Vision and Atmos. |
| HD-tv | `hd` | Prefer 1080p, then 720p. At equal resolution prefer AAC, Dolby Digital or stereo. |
| Mobil | `mobile` | Prefer smaller known HD files. Season totals are separate from single-file sizes. |

These are preferences. They do not transcode media or guarantee codec support.
The separate Dolby Vision choice still applies. Kids lists put measured Danish
speech (✓) before reported or inherited speech and then other languages.
An episode can inherit language evidence from the same season and upload.
Its measured resolution applies only to that episode.

Ready-first lists label the final first card **▶ Førstevalg**. **⚡ Klar** marks a
ready file. With 4K or 1440p first, an eligible HD alternative moves to second
place when speech priority allows it. **Mindre fil** highlights a lighter 1080p
WEB or Blu-ray copy at most 60% of the recommended release's size. When the
recommendation is 4K this copy can have less Danish evidence. A smaller file
without Danish speech or subtitle evidence says **Dansk tekst ikke bekræftet**.
The card never guarantees that an unprepared release can play.

The full resolution evidence takes precedence over filenames. After a definitive
failure, an automatic replacement for an HD or SD choice must have a known
resolution at or below the chosen one. This includes prepared files and other
indexers. The exact title, episode, Danish language and Dolby Vision safeguards
still apply. If no compatible alternative is known, the viewer can choose another card.

Subtitles are only mentioned for Danish: **Danske undertekster** (reported by
the indexer or measured), **Sandsynligvis danske undertekster** (release
name tag such as NORDiC), **Måske danske undertekster** (conflicting).
Unknown says nothing. The full filename and size remain in `behaviorHints`;
`bingeGroup` is `media-manager-<resolution>` so Nuvio's next-episode
autoplay keeps the resolution.

The manifest logo and Nuvio badge images are public files in `assets/`
(`/assets/logo.png`, `/assets/badges/*.png`, rendered by
`scripts/badges/render.mjs`). `assets/badges.json` holds Nuvio stream badge
rules. Keep their patterns in sync with `cards.go` and the player's decoder
tokens. The JSON is revalidated on request. Image URLs are versioned separately.
Nuvio stores imported rules, so reimport the JSON or sync the updated appearance
templates after changing rules.
Season-pack metadata is labeled as such and is not verification of every episode.

Selections expire after six hours or a provider configuration change. Current
Media Manager persists choices across API restarts. Refresh the list if a
selection expires. Prepared stream paths survive addon restarts for up to
24 hours; records from before 3.0.37 (AltMount stream URLs) still play and are
rewritten without AltMount's download key when loaded. An interrupted preparation is not automatically submitted again.
AltMount must return exactly one video for the requested movie or episode;
ambiguous packs fail visibly instead of playing the first file. Normal numbered
episodes and commissioned native OldBoys browsing are supported; specials are
not yet exposed by this picker. Existing library playback remains available.

Clients that prepare a release before their player starts (the Kodi add-on)
send `GET /{token}/usenet/{release}` with `X-MM-Prepare: 1`. The addon runs the
same preparation, fallback and health checks, answers `204` without sending
the file and does not record a playback; failures keep their 503/502 texts.
Requests without the header behave as before.

Tests use fake Media Manager responses and a temporary mount directory; they
cover subtitle provenance, preparation coalescing, restarts, legacy state,
credential boundaries and seeking.


### Curated Nuvio catalogs

`config/catalogs.json` defines the row layout and filters. `catalog/catalog-snapshot.json`
is the prebuilt catalog data served to Nuvio, generated from TMDB discovery
with IMDb ratings and votes from MDBList.
The addon serves that snapshot directly and never asks Plex or the Media Manager
library which titles exist. Selecting a title calls the stream handler, which
searches the Usenet indexers through Media Manager.

The snapshot is deliberately independent of local availability. Rows include
Danske film, Danske klassikere, Julefilm, Børnefilm, Engelske film, Danske
serier, Julekalendere and Engelske serier, with genre, decade, studio, network
and franchise rows where the metadata source supports them. Rows that need
Plex watch history, Plex availability, or unsupported score data stay disabled.

The manifest lists each row once, with its library's name as the catalog type,
so Nuvio's Discover offers one type per library. `"home": true` on a row sets
`showInHome` for it (`home_months` limits that to certain months); every other
row has `showInHome: false` and is reached through its library. Nuvio's TV app
never puts a row with `showInHome: false` on the front page, even when it is
switched on in the home settings, so a row meant for the front page needs
`"home": true`. Older Nuvio versions for phone and computer ignore the field
and list every row.

The adult snapshot uses `original_language_any` to include only Danish and English
originals. The English Action and Action & Adventure rows keep their discovery
order and add matching English titles from the rest of the snapshot. Nuvio
loads these rows in pages of 100. Playback release audio still depends on the
available files.

The live snapshot is `catalog/catalog-snapshot.json`, outside git, and a
nightly cron job rebuilds it, so new films and series show up in the rows by
themselves. It installs the new snapshot only if it kept at least 90% of the
rows and 80% of the titles; the running addon reloads it within 30 seconds,
without a restart. Its log is `catalog/refresh.log`.
The first run installs the first snapshot.

Rows with `"sort": "available_desc"` ("Nye danske film", "Nye børnefilm" and
the kids profile's "Nye" film rows) start with the films that most recently
became watchable at home: streamed, rented or bought in Denmark (JustWatch
data from TMDB, no indexer requests), newest week first and the best known
film first within a week. Films still only in cinemas come last, the
soonest known digital release first. `"available_in": ["DK", "US"]` also
counts the American home release (the teen row). TMDB does not say since
when a film has been on offer, so the refresh keeps `availability.json` in
the data folder, shared by both profiles: the night a new film first shows
up is its date. Films already on offer the first night get a guess (cinema
premiere plus about ten weeks, never later than that first night), and films
older than 18 months always count as available. The file is updated only
together with an accepted snapshot, and not at all when TMDB returns no
watch providers.

Media Manager rebuilds the main snapshot every night at 03:45 (see Setup, step 6). To rebuild
by hand, run `scripts/refresh-catalog-snapshot.sh main`; it takes the same lock, so it never
runs at the same time as Media Manager's own refresh. To update
the committed seed instead:

```sh
python3 scripts/gen_catalog_snapshot.py
```

To apply updated language and row settings to an existing snapshot without
contacting providers, run the generator with `--from-existing <snapshot>` and
write to a separate file with `--out <preview>` for verification.

The generator needs the private TMDB token (the same provider secret Media
Manager uses) and `STREMIO_MDBLIST_API_KEY` in `.env.stremio`. Set `STREMIO_CATALOG_SNAPSHOT` to another
path inside the container to use a different snapshot.

Compose mounts `config/` read-only at `/config` and `catalog` at
`/catalog`. Editing `catalogs.json` changes row names/order/enabled flags (restart
the addon); a new snapshot changes the titles. Nuvio
caches the manifest for an hour, so reinstall/refresh after a large change.

Release-health entries are now scoped to an individual indexer copy (title,
size and group), so one dead duplicate cannot hide a working copy. Titles with
`NORDiC`, `NorTekst` or `DANSUB` tags are shown as "Mulig dansk tekst · Filnavn"
rather than being treated as verified subtitle tracks. Indexer-reported Danish
subtitles show "Indekser"; an indexer listing only other languages shows
"Dansk ikke oplyst", which does not assert that Danish is absent.

### Kids addon

One container serves Main and Kids when `STREMIO_KIDS_ENABLED=true`, using separate
tokens, catalogs and state directories. Kids remains a separate addon
(`community.media-manager.kids`, "Media Manager Børn")
with its own install URL, so a kids profile or a kids Nuvio account can have
it without ever seeing the owner's URL.

- **Catalogs:** `config/catalogs-kids.json` defines eight libraries:
  Børnefilm, Danske børnefilm, Børneserier, Danske børneserier, Jul for
  børn, Julekalendere, and a teen section ("Unge") with Film for unge and
  Serier for unge. Each library has its own rows, plus an "Alle A–Å" row
  with every approved title. Search stays inside these catalogs. Candidates
  come from TMDB discovery, from the MDBList lists in a library's `mdblist`
  field (the owner's Common Sense Media lists "Børnefilm · 0–6 år" and
  "Børneserier · 0–9 år"), and from hand-picked TMDB ids. Every candidate
  passes the same age check.
- **Collection:** `collections.json` serves one Nuvio collection, "Børn", with
  a tile per library, the same way the owner addon serves "Biblioteker".
- **Without the teen section:** libraries with `"teen": true` (Film for unge,
  Serier for unge) can be left out per profile. Install
  `<base>/<kids token>/uden-unge/manifest.json` instead of the normal manifest
  URL, or give the person a **Børn** profile, whose own address always leaves the section out: the teen rows, search and tiles disappear, titles only the teen section
  has are dropped from every other row (also "Nye afsnit") and get no streams
  or metadata. History and settings are shared with the normal URL. The setup
  page (`/configure`) shows both URLs.
- **Playback:** streams are offered only for titles in the kids snapshot.
  A title reached any other way gets no streams: from Nuvio's TMDB
  recommendations, a studio page, a deep link, or a `tmdb:` id. Library files
  and Usenet releases play as usual for allowed titles. Set
  `STREMIO_KIDS_USENET_ENABLED=false` to allow only Media Manager's verified library
  files.
- **Left out:** request buttons and pages, the shared Plex server, and the
  catalogs that list the whole library. The owner's watch history isn't
  available either; kids get their own in `state-kids`.

### Age limit

The top-level `match` in `catalogs-kids.json` applies to every library
(Horror is excluded everywhere). Each library's `match` sets its own ages:

- `max_age` is the highest allowed age: 9 for children's series and 7 for
  children's films.
- `min_age` is the lowest age of a rated title. The teen section uses it so
  it doesn't repeat what the youngest already have: Film for unge is 8–13,
  Serier for unge 10–14. Unrated titles never pass `min_age`; the one
  exception is DR Ultra (`unrated_networks_ok`), whose shows are rarely
  rated. Teen series must be Kids/Family, Common Sense-approved Animation, or
  DR Ultra, from 1989 on, and not Crime, Reality, Talk, News or Soap.
- A `"union": true` row ("Alle A–Å" in the teen section) lists every title
  from its library's other rows instead of running its own TMDB query.
- When MDBList has a Common Sense Media age, the strictest of these decides:
  that age, the Danish rating, and MDBList's certification. Ratings from
  other countries don't count, since Common Sense reviews the exact age.
  MDBList's `age_rating` is only Common Sense's when `commonsense` is true.
  Otherwise it is often wrong, so it is ignored. The certification check
  catches the rest: an adult series with a Common Sense age of 2 but a TV-MA
  certification is excluded. The dynamic MDBList lists themselves contain
  such titles ("Louie", "Matador", "Ørnen"), which is why every list title is
  checked again here.
- Without Common Sense, a Danish rating decides on its own. Without that, the
  strictest rating from SE, NO, DE, GB, US or MDBList's certification decides,
  so one lenient country can't let a title through. US/GB PG counts as
  Danish 7.
- Titles without any rating are kept only when they have a genre in
  `unrated_genres_ok` (TMDB's `Kids`) and aren't from a network in
  `unrated_networks_not_ok` (`DR Ultra`, which is for ages 10–14).
- A series must have the `Kids` genre, or be Animation and either Family or
  Common Sense-approved, or be a Common Sense-approved Documentary. A Common
  Sense age only says a show is suitable, not that it is made for children.
  These rules keep out quiz, talent and property shows (Jeopardy!, America's
  Got Talent) and teen anime whose only rating is a US TV-PG.
- A row can be stricter (`"max_age": 4` for "For de mindste").
- Julekalendere is a hand-picked list of TMDB ids (`curated`). These may be
  unrated, but a rating above the limit still excludes them.

Titles without an IMDb id are left out, since Stremio and Nuvio need one.

The live kids snapshot is `kids-catalog/catalog-snapshot-kids.json`,
outside git, and Media Manager refreshes it every night at 04:15. It rebuilds the
snapshot, which picks up new titles on the MDBList lists. It installs the new
snapshot only if it kept at least 90% of the rows and 80% of the titles, then
the running addon reloads it within 30 seconds. It keeps the last valid snapshot
if a replacement is unreadable, and playback continues during reload. Its log is
`kids-catalog/refresh.log`:

To rebuild by hand, run `scripts/refresh-catalog-snapshot.sh kids`. To update the
committed seed instead, rebuild it after changing the config or when the MDBList lists
have grown. Public lists are read without a key; the Common Sense ages need an MDBList
API key (`STREMIO_MDBLIST_API_KEY` or the website's MDBList connection), without which only
TMDB ratings count:

```sh
python3 scripts/gen_catalog_snapshot.py --config config/catalogs-kids.json --out kids-catalog/catalog-snapshot-kids.json
```

### Designed collection tiles

`scripts/collection-art/render.sh` draws each collection tile (1280x720 JPEG:
three posters from the library in a fan, the name on a dark green background)
and a title logo (880x400 PNG; Nuvio shows the focused tile's logo above the
rows, at most 220x100 dp) into `state/art`. Library tiles use the titles
in `picks.json`; fight-sport tiles use the newest event posters, so re-run the
script now and then to refresh them. The addon serves the files at
`/<token>/art/`, points `coverImageUrl`/`titleLogoUrl` at them, and uses
`art.json`'s hero backdrop when focused. Tiles without files keep the plain
backdrop. The script needs python3, node and Playwright (`PLAYWRIGHT_DIR`,
default `~/tools/pw`). Nuvio keeps an imported copy of a collection, so
re-import the collections URL after the first run.

`PROFILE=kids render.sh` draws the kids profile's "Børn" tiles into
`state-kids/art` in a brighter style: a colour per folder
(`picks.json` `_colors`), posters as white-edged stickers and the round
Fredoka font (SIL OFL, `fonts/OFL-Fredoka.txt`). The kids catalog config sets
`"danish_titles": true`, so the kids snapshot uses TMDB's Danish titles and
descriptions ("Løvernes Konge"); children read and search in Danish. On the
kids profile, kids' series also get "Nye afsnit" rows; the main profile leaves
them out.

### New and upcoming episodes

The rows "Nye afsnit" and "Kommende afsnit" work like the owner's Plex rows
in personal-media-index. A series row with `"episodes": "new"` or
`"episodes": "upcoming"` in `config/catalogs.json` turns into an episode row.
`days` sets the window: 30 days back for new episodes and 365 days ahead for
upcoming ones. The addon also serves two home rows, `new-episodes` and
`upcoming-episodes`, which cover every series library that has episode rows.

How the data is fetched:
- For each series in those libraries, the addon asks TMDB's `/tv/{id}` (in
  Danish) for the last aired episode and the next announced one.
- Shows that still run are checked daily, the rest weekly, and failed checks
  again after an hour.
- A pass stops after five failures in a row.
- The schedule is saved to `episode-schedule.json` in the state directory.

What the rows show:
- New episodes are listed newest first and upcoming ones soonest first.
- When several shows have the same date, they keep library order, so Danish
  series come first.
- A Nuvio card is a series, not an episode, so the date and the episode go in
  `releaseInfo` ("I morgen · S2 E5").
- Nuvio prints `releaseInfo` under the poster when Settings → Layout → Poster
  labels is on.
- An announced episode moves to "Nye afsnit" the day after it airs, without
  another TMDB check.

### Provider alternatives and bounded playback diagnostics (3.2.0)

Since 3.9.0 the list shows each file once (see the stream cards above); every
provider's copy is still registered as a choice. Subtitle/audio evidence stays
with its provider: the card shows the evidence of the copy it plays. No universal device/codec
filter is imposed; Kids retains its Danish speech preference.

On a definitive retrieval or missing-article failure, the addon may prepare
**one** alternative provider for the same normalized release, title identity,
year, season and episode, preserving explicit Danish subtitle/audio requirements.
The attempt is saved before contacting the backup; retries and restarts cannot
walk through additional providers. Ambiguous submissions, timeouts, cancellation
and configuration errors do not trigger new preparation. An already prepared,
exact-target release with Danish subtitle evidence can also be reused. Successful
fallback binds the original URL to the actual file and provider across restarts.
There is no seamless midstream source switching.

Compose defaults `STREMIO_PLAYBACK_SOURCE_PROBE=true`. After actual playback starts,
small byte samples run asynchronously through Media Manager's
`POST /api/v1/streaming/probe`, so playback does not wait for them. Listing sources
and HEAD requests do not sample files. Recent samples are reused for seeks;
checks have bounded time and concurrency. A sample is diagnostic, never proof
that a complete file or every device codec works. Unavailable checks do not hide
or replace the source. Set the variable to `false` to disable sampling.

After AltMount prepares an upload (for playback, a list prewarm or measuring),
Media Manager reads the prepared file's tracks with ffprobe (header only) and
the upload's NFO, and stores the result for that exact indexer upload (per
episode for a series). A season pack is one upload with the same spoken and
subtitle languages in every episode (upload rules): one measured episode gives
those languages to every episode of the pack, and its other episodes are not
read. Stream lists then show its measured spoken and embedded
subtitle languages; a copy of the same release on another indexer keeps its own
facts, and a ready card that plays another copy's file shows no measured
languages. For the NFO to be read, AltMount's `allowed_file_extensions` must
include `.nfo`. When `STREMIO_KIDS_MEASURE_ON_OPEN` (default `true`) or
`STREMIO_MEASURE_ON_OPEN` is enabled, the addon chooses at most one upload
for an uncovered list. This includes preparing a previously measured file
that has left the mount. The addon shortlists five candidates and runs at
most two list preparations across profiles, with a 30-minute cooldown per
title and at most 100 per profile per day. A season pack is eligible.
Whole-series packs and treasure-maps copies stay excluded.

Measuring on open comes too late for the list a child sees first, and Nuvio
does not fetch an open list again. `STREMIO_KIDS_PREMEASURE_AT=HH:MM`
(Europe/Copenhagen, off when empty) makes the kids profile measure its films
and series ahead of time: once when the addon starts and then every day at that
time. A series is measured at its first episode (season 1, episode 1), the one
a child opens first; a season pack covers the whole season with one grab and is
measured from that one episode. A personal title on Min liste, or a series a
viewer watched in the last 14 days, is prepared at its next episode instead and
comes before the generic rows. A run goes first through those personal titles
and then the first screen of the home rows (the first
`STREMIO_KIDS_PREMEASURE_DEPTH`, default 8, films of each row in
`STREMIO_KIDS_PREMEASURE_ROWS`, comma-separated catalog ids; default the
catalog's home movie and series rows outside teen libraries), then the rest of
those rows,
and with `STREMIO_KIDS_PREMEASURE_SCOPE=catalog` every other film of the kids
catalog (teen rows last), each title once. The first
screen is rechecked unless covered in the last 12 hours. Other covered titles
are skipped while their files remain available. A missing title normally
returns after a week, or after 20 hours for budget limits and temporary errors. It works on two films at a time
from 22:00 to 07:00 and on one during the day.

A kids title is covered by measured Danish programme audio from the library
or a prepared, present upload that also passes the Dolby Vision check. A
commentary track, an indexer claim, an NFO or a name tag cannot confirm
speech. Season languages may be inherited within a verified pack. The card
identifies this separately. Each search can reuse fresh NFO languages by
exact provider configuration and GUID. A background kids search can request
one advertised NFO per provider for missing audio even with known subtitles.
Interactive lists never wait for that request.

The addon refreshes a local model about every 15 minutes using at most 5,000
unique NZB hashes from the last 180 days. New measurements retain the
pre-probe language claim and catalogue identity alongside the track data.
The model blends sparse groups with starting estimates for Danish audio,
readability and picture compatibility. It uses group, source, resolution,
provider, release tags and available catalogue and series information.
An explicit Danish audio claim starts ahead of a Danish original alone.
Foreign-language hints reduce priority. Missing language is inconclusive.

Within each phase, recent demand helps order the first screen and catalogue.
Up to eight kids titles take turns before retries. The night job reserves up
to two grabs per film or episode per Copenhagen calendar day, including
manual retries and exploration. Each visit stops after four attempts even
when cached NZBs are available. An interrupted or unreported retrieval keeps
its reservation. A confirmed cache hit releases it. A cache-only request
cannot silently spend a grab after eviction. A quarter of each indexer's
allowance stays reserved for viewers. Playback Shield still pauses the job.

After a complete search with no promising uploads left, the kids job can
explore one untagged choice, including after a single disproved hint. The
initial daily allowance of 40 adjusts between 8 and 40 after at least 20
eligible outcomes. When the learned and former exploration orders disagree,
the former has a 10% selection chance if it does not cost more. The two
rankings are compared on the same eligible choices without extra grabs.
Only measured outcomes count toward forecast accuracy. This selected sample
cannot establish how many untested releases would have worked.

The profile's `premeasure/` folder stores a bounded `selection.jsonl` log of
choices, estimates, disagreements and observed grab costs. Kids also keep
`night-budget.json` to enforce the allowance across restarts. The folder
keeps `report.json` (the current or last
run: every film's outcome, the reason a film is still missing, preparations per
indexer, the first screen's coverage and the measure set), a line per finished
run in `history.jsonl`, `covered.json` and `checked.json`, and
`measure-set.json`: the first run's first screen, with how many of its films had
a ready Danish upload before the first run; each report compares that with now.
Every kids movie list a viewer is shown adds a line to `first-lists.jsonl` saying
whether it had a ready upload with Danish speech (and whether the film is in the
measure set); the report counts the day's first lists of the last 24 hours.

The private `/{token}/sources` page (linked from configure) displays the last 50
searches' per-provider status, raw matches and eligible choices before the
version limit. It distinguishes no matches, quota, deferral and temporary errors.
It does not trigger searches or grabs. Main and Kids keep separate reports;
Kids rechecks its current catalog before showing them. Reports reset on restart.

Media Manager's persistent NZB cache avoids repeated provider grabs for the same
release across viewer choices and restarts. It does not preload media or
re-enable automatic library downloads.

