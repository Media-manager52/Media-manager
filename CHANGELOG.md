# Changelog

Notable Media Manager changes are recorded here. The structure follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions use [semantic versioning](https://semver.org/). Each release is a Git tag with a [GitHub release](https://github.com/Media-manager52/Media-manager/releases) that records its image digests.

## Unreleased

### Added

- **The Cosmos market source also lists Media Manager for Nuvio (beta)**, a separate, smaller program without Plex from [its own repository](https://github.com/Media-manager52/media-manager-nuvio). This app is unchanged.

### Fixed

- **New Cosmos installs keep AltMount and the database on the app's own network.** Cosmos also connected every container to Docker's shared `bridge` network, where other containers on the same server could reach AltMount without signing in. Existing installs can run `docker network disconnect bridge <container>` for each of the app's containers.

## [0.1.0-beta.98] - 2026-12-23

Beta.98 offers the right film, episode and language first. See the [release record](docs/releases/v0.1.0-beta.98.md) for verification details and rollback guidance.

### Fixed

**The right film and episode**

- **Another film with the same first word is no longer offered.** Without an ID from the indexer a name only had to begin with the title and hold the year, so *Logan Lucky* came up for *Logan* and *Wonder Woman* for *Wonder*. The year must now follow the title, with room for words such as *Extended*, *The Movie* or a language. A series of the same name and year is no longer offered as the film, and neither is a trilogy or a collection, where nothing says which file is the film.
- **Double episodes are found.** Uploads such as `S09E01E02`, `S10E17-E18` and `S02E32E33E34` were left out for every episode in them, which hid most cartoons with two stories in one file, and a clock time in a title (`S01E08-2-00.P.M`) hid single episodes. A range such as `S01E01-E08` is only offered for the episodes in it.
- **Extras are no longer offered as a season**, and *Part 1* or *Vol. 2* of a season no longer comes before the whole season.
- **More spellings of a title are recognised:** every accent (*Shōgun*, *Mārama*), abbreviations with and without dots (*S.W.A.T.*, *L.A. Confidential*), *&* written as *og*, and a title's English and Danish names (*Another Round* for *Druk*, *Vaiana* for *Moana*).
- An indexer's empty number for a title it does not know (`tvdbid=0`) no longer reads as another title.

**The right language and picture**

- **A foreign dub no longer comes first.** A copy that only has German, French or another foreign speech is placed below the copies with the original, English or Danish, also on a 4K device, and its card says **Kun tysk tale**. Copies with the original as well (*German.DL*, *MULTi*) and titles that are German or French themselves are not affected.
- **3D copies come last** and are marked; on a normal TV they show two squeezed pictures.
- **A foreign dub or a 3D copy never replaces a copy that fails,** and neither is prepared in advance.
- **Languages are read more exactly.** Words in an episode's title (*The German Doctor*) and languages that belong to subtitles (*ENG.SUBS*) no longer count as speech, and *German.AC3.DL* is now known to hold the original too.
- Two files of the same size in different languages are no longer shown as one.
- More kinds of cinema recordings are recognised (HDTC, telecine, HQCAM, DVDSCR and others), and the film *Cam* is no longer taken for one. `HDR10P` counts as HDR10+, and TV recordings in 1080i are ranked beside 720p instead of below everything.

## [0.1.0-beta.97] - 2026-12-23

Beta.97 corrects what would stop working at New Year and makes a backup safe to restore. See the [release record](docs/releases/v0.1.0-beta.97.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. With Docker Compose, a later release that changes the database now takes a checked copy of it first, so its first start can take longer.

### Fixed

**Before the new year**

- **New wrestling episodes are found from January 2027.** Until the title page knows a new season's exact times, WWE and AEW episodes were searched on the day before they were shown. When the first date has no upload, the other is now searched too.
- The rows **Film fra 2025** and **Nye serier fra 2026** are now **Film fra 2026** and **Nye serier**.

**Backup and restore**

- **Streaming starts after a restore without the second key.** One personal address that could not be read kept the whole Stremio and Nuvio addon from starting. The people are now kept, marked **Skal have en ny adresse**, and get a new address with one button; putting the old `secret-encryption.key` back makes the old addresses work again.
- **A restored backup is no longer overwritten.** A database restored from a backup made that same backup again shortly after its first start, over the file it came from and over its off-site copy. Backup files now carry the time they were made.
- **A saved backup key works on a new server.** `backup-decrypt` ignored `BACKUP_ENCRYPTION_KEY` when the new server had already made its own key file; both are now tried.
- **Docker Compose takes a checked copy before an update changes the database**, as the Cosmos app does (`BACKUP_BEFORE_MIGRATE`).
- **An upgrade that keeps failing no longer deletes the copy from before it**, and an interrupted one no longer leaves a temporary database behind each time.
- **You are told when backups stop.** A missing backup key gives a warning on the overview, and **Status** says when backups are off or the newest is more than 26 hours old.
- **System → Backup** also shows where the key for saved logins is, and the website and the Cosmos installer say to save both keys. The website no longer advises making a new key, or installing again, without mentioning what that loses.

## [0.1.0-beta.96] - 2026-12-23

Beta.96 corrects the errors found on a new installation and in a full review of the server and the website. See the [release record](docs/releases/v0.1.0-beta.96.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Fixed

**Start and set-up**

- **A mistyped address no longer keeps Media Manager from starting.** A Seerr address saved without `http://`, such as `seerr:5055`, was accepted on the website and then stopped the whole application at its next start, also after an automatic update, and could not be corrected on the website. The addresses of Plex, AltMount and Seerr are now checked when they are saved, and a Seerr connection that cannot be used is left out at start with a message in the log. The same goes for a Seerr connection set in `.env` and switched off on the website.
- **Playback works through an AltMount of your own.** Without `ALTMOUNT_API_KEY` in the environment every Usenet release was refused, although the connection test passed. Media Manager now reads the key with the login saved for the connection and turns AltMount's Stremio integration on, as it did for the AltMount installed with the Cosmos app. A key it has read itself is never sent to another AltMount.
- **The rows in Nuvio and Stremio start building as soon as a TMDB token is saved**, not up to an hour later. **Kom i gang**, **Kataloger** and **Status** say that the rows are empty without the token, and **Kataloger** why the newest build failed. The installation guides say that Nuvio and Stremio need the token; only with Plex alone is it optional.
- **Kom i gang asks for what you use.** It has a step for the address in Nuvio or Stremio, leaves out the Plex steps when the Plex library is switched off, and is linked from the streaming overview while something is missing.
- **Episode schedules are kept over a restart on new installations**, and switching the episode rows on again works without one.
- **A failed test restore before an upgrade leaves no copy behind.** Each new attempt left another full backup file on the disk; files left by an earlier version are not removed. **System → Backup** names the key file whenever its key is the one in use.
- **Moving viewers to the database keeps the end of a guest pass and "Børneprofil (uden Unge)".** Installations that added the encryption key later got permanent guest passes and children in the teen profile. Update first and add the key afterwards. If you added it with an earlier version, look through the profiles and guest passes under **Personer**: the old file cannot tell the two apart.
- Switching the children's profile off no longer resets the playback settings of the adult one.
- **An AltMount that does not answer is called just that** on the overview and **Status**, not a missing Usenet server.

**Personal addresses**

- **A person's own address only ever leads to that person's own address.** Written in an unusual way it could be answered with the address the whole profile shares, which has no limit on streams, does not end with a guest pass and shows the teen section. If you have given out personal addresses or guest passes, switch the shared addresses off under **Indstillinger → Stremio og Nuvio** when nobody uses them.
- A request can no longer be left out of the limit on simultaneous streams by saying that it only prepares a film.

**Children**

- **An address changed from Unge to Børn can no longer continue a film only teenagers may see** from a link its player already had, a teen section switched on later is left out of Børn without a restart, one that is switched off stays out of it until the new catalog is built, and **Populært i familien** no longer shows children a teen film that has left the catalog.
- **Somebody moved from Unge to Børn no longer meets the teen titles** on Min side or in the source overview, in a list the app had kept from before, or when TMDB does not answer the first time.
- A teen section stays hidden from Børn also when one of its rows is named "Search".

**Playback**

- **A stopped player leaves Afspilning after a few seconds.** Some stopped streams stayed there for up to four minutes. The log no longer calls such a stop a failed transfer, and calls a broken connection to a shared Plex server by its name.
- **A film can be continued after a restart of Media Manager** when the file was already prepared by somebody else, or belongs to a prepared season pack.
- **A file AltMount has found broken stays blocked after a restart** instead of being offered as ready.
- **One viewer leaving a stream list no longer empties it for others** who opened the same title at that moment.
- Series packs named "Complete Series" without season numbers, or with several seasons in other words ("Season 1-5", "S01.S02.S03"), are treated as whole-series packs.
- A release you have blocked, or one that has failed for the title, no longer takes over when another one breaks.
- **Klargør til i aften** finds the series on Min liste when somebody has saved many films, works when the calendar for Plex is empty, says when nothing airs tonight, and prepares the American episodes that are new in Denmark today, not tomorrow.
- Releases that are banned or have failed no longer count as ready in **Klar med det samme** and the personal ready row.

**Night job and catalogs**

- **An edit that changed no titles no longer lets a later TMDB outage empty the catalog**, and settings saved while a build runs are built after it.
- A new catalog is in use as soon as it is built, not up to half a minute later.
- A row of your own without an id no longer makes every later build fail.
- **The notice about a catalog that could not be built is sent again.** It looked for the English lines of an older version in a log that is written in Danish. A build that Media Manager itself stopped, because it was restarted, is not called failed.
- The unlisted rows `history-movies` and `history-series`, which showed everybody the whole household's history, are gone.
- The night job remembers how much of the day's exploring is left over a restart, gives back a place it did not use, and forgets old failures when it says it does. Its list of checked titles no longer grows without end.

**Website**

- **Katalogstudie keeps unsaved edits** when you switch to another window or browser tab and back. Switching between Voksen and Børn og Unge still discards them. The arrows work again as soon as a build is done.
- **Collection tiles show their pictures on Samlinger.** The page's security policy blocked every picture served from the addon's own address; the website now serves them from its own.
- **Papirkurv lists your own files that a better release has replaced.** They were kept on the disk but never shown on the website, so they could neither be put back nor deleted there. A deleted series with hundreds of files no longer hides everything else in the list, and deleting a title that has files of your own says why it is refused.
- **Status, Kataloger and Fejlrapporter work with the Stremio and Nuvio addon switched off** instead of showing an error.
- The search results are no longer cut off at the bottom of the side menu or squeezed to the width of the field, and a result can be opened in Safari.
- **Fortryd stays on the screen after a title is archived.** The page looked for the archived title again within a minute and replaced the offer with "Titlen findes ikke længere".
- **Status** names what it could not read, still shows what else needs you, and can try again.
- Archiving a title and approving a Prowlarr import update the lists at once; the menu and the search on a phone close each other; air dates keep their day west of Greenwich; "i går" is yesterday in the calendar, not 24 hours ago; Usenet traffic and quotas use the same units as the quota you typed; "Børn og Unge" is hidden without a children's profile; empty pages say what to do; the chosen tab of System and Indstillinger is in view on a phone; buttons that delete are red.

### Added

- `GET /api/v1/system/nuvio-collections/{profile}/tiles/{tile}/{kind}` serves the collection pictures to the website. The setup status has a `player` step, a catalog says when it is missing TMDB (`missing_tmdb`), and tonight's preparation can answer `nothing_tonight`.

## [0.1.0-beta.95] - 2026-12-22

Beta.95 lists every catalog once in Nuvio instead of twice or more, and lets rows meant for the front page be shown there on TV. See the [release record](docs/releases/v0.1.0-beta.95.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Fixed

- **Every catalog is listed once.** The addon listed its front-page rows twice, under the library ("Danske film") and again as "Film" or "Serier", and **Populært i familien** up to five times. Apps that show every catalog a manifest contains, such as older Nuvio versions for phone and computer, therefore showed the same catalogs more than once. Each catalog now has one entry under its library, with `showInHome` for the front page. Links to the earlier addresses of library rows still work.
- **Rows meant for the front page can be shown there on TV.** **Klar med det samme** and six rows for children and teenagers were marked as hidden from the front page, so Nuvio's TV app never showed them even when they were switched on.
- **Klar med det samme** is no longer listed on a child's address when the only ready titles are for teenagers.
- The runbook no longer recommends giving providers on one backbone the same AltMount `storage_group`: AltMount then skips providers that still have a missing article.

### Changed

- The separate rows `family-popular-movies` and `family-popular-series` are gone. **Populært i familien** (`family-popular`) shows the same titles, films and series together.

**After upgrading:** Nuvio treats a front-page row at its new address as a new row and puts it last. Move the rows, or switch off those you do not want, once under Nuvio's home settings.

## [0.1.0-beta.94] - 2026-12-21

Beta.94 fixes how releases AltMount cannot open are handled, stops the night job from repeating the same failing uploads, prepares the right episode after a season finale and lets collection tiles be redrawn again. See the [release record](docs/releases/v0.1.0-beta.94.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Fixed

- **Releases AltMount cannot open are treated as such again.** AltMount answers HTTP 500 both for its own faults and for a release it could not process. Since beta.92 every such answer counted as "temporarily unavailable", so a broken release stayed in the list and the viewer got no automatic replacement. Media Manager now reads AltMount's reason: proven dead releases are hidden for a week, other release failures (`streaming_release_failed`) are hidden for two hours, counted, and replaced once automatically, and outages still blame no release.
- **An import without a video is recognised.** AltMount reports an import complete when only its `.nfo` could be fetched. Media Manager looks at the import's file names and marks such a release dead. When a season pack plays but lacks the requested episode (`streaming_episode_missing`), only that request fails and another release is tried.
- **The night job stops repeating the same failing uploads.** It remembers per title which uploads failed, across restarts, and skips them for up to a week: after one night when the articles or the episode are missing, two when AltMount could not open it and three when the reason is uncertain. The grabs go to the next candidate, and the title is searched again the next night so that a new upload is found. The owner's own **Prøv igen** tries everything again. The reason shown for a missing title now says so, and no longer claims that no releases were found when they were tried and failed.
- **Uploads AltMount has found corrupted are no longer offered again after two hours.** Fresh preparations are checked against AltMount's own file health before they are called ready, in the night job and in advance preparation too, and a corrupted single upload is hidden for a week. A season pack is still hidden only briefly.
- **Next episode after a season finale.** The night job loads the episode list of series being watched, so it prepares the next season's first episode instead of an episode that does not exist. Watching the last episode of a season pack now prepares the next season as well.
- **Titles asked for as the wrong type** (a film opened as a series) answer 404 and are remembered for two minutes. The previous 502 made players repeat the request dozens of times, each costing two metadata lookups.
- **Collection tiles are redrawn again when shared links are off.** `render.sh` still read personal addresses from `viewers.json`, which moved to the database in an earlier release. It now asks Media Manager's API.
- Clearer Danish error texts when AltMount cannot prepare a release right now.

## [0.1.0-beta.93] - 2026-12-21

Beta.93 fixes search with release years and IMDb IDs/URLs in Nuvio and Media Manager, uses Nordic original titles on TMDB-only titles without IMDb links, and adds single-letter Nordic folding (`ø -> o`, `å -> a`) fallback for movie searches. See the [release record](docs/releases/v0.1.0-beta.93.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Fixed

- **Search with year and IMDb ID:** Nuvio's TMDB search, curated catalog search and Media Manager's *Tilføj* search now filter on trailing 4-digit years (`Chat 2026`, `Chat (2026)`) via TMDB `/search/movie` and `/search/tv` (falling back to `/search/multi` for titles such as *Blade Runner 2049*), and look up bare IMDb IDs or IMDb URLs (`tt53055487`) via TMDB `/find` with a Cinemeta fallback in Nuvio when TMDB has not linked the IMDb ID yet.
- **Nordic original title on `tmdb:` titles and folded spelling fallback:** TMDB-only titles without an IMDb link now use `searchName` so Danish/Nordic titles search indexers under their original title instead of the English translation; `releases.FoldedSearchQueryTitle` adds single-letter folded spellings (such as `Sondergaard` alongside `Soendergaard`) to scheduled search rotation and as one paced Newznab movie browse fallback when the digraph query returns no matching release.

## [0.1.0-beta.92] - 2026-12-21

Beta.92 is a hardening release fixing stream-selection, kids pre-measuring and Silo API v2 reliability and boundary bugs with no new features. See the [release record](docs/releases/v0.1.0-beta.92.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Fixed

- **Stream selection, failure hiding and kids pre-measuring:** Transient AltMount 5xx, auth, rate-limit and transport failures as well as unexpected HTTP/proxy responses now return `503 streaming_preparation_unavailable` and no longer count toward the 7-day automatic release blacklist; dead releases (422) are no longer double-recorded as blocked; in-memory failure counters prune expired entries with a hard cap; live viewers coalesced onto a background reserve deferral (`ErrBackgroundDeferred`) retry on their own instead of receiving 503; kids pre-measuring stops immediately on unreadable releases instead of waiting 100 seconds, paces measurement polling through `runPacedPremeasureSearch`, short-circuits exhausted explore budgets before Playback Shield, propagates the run deadline `until` into Playback Shield waits, retains known budgets across transient budget errors, refunds explore quota on aborted attempts and writes `night-budget.json` atomically with `fsync` and corrupt-file quarantine; kids learning ignores unknown adult titles for explore and untagged plain-audio rates, and inherited season-pack languages never clear `Unreadable`.
- **Silo API v2:** Fails closed (`nil`) when a kids/teen viewer has no kids profile configured; enforces `noTeen` (`Børn`) and adult-title boundaries across home sections, catalog browsing, search, item details, versions, seasons, episodes, watch screens, favorites/watchlist/progress and playback; routes `GET /api/v2/stream/{id}` through `playbackTracker` (concurrent stream limits, guest passes, owner termination, Playback Shield and live playback); revokes tokens and clears sessions on `POST /api/v2/auth/logout`; sends CORS and `Referrer-Policy` headers on regular responses; prevents `s.state.mu` deadlock on null progress entries and stops caching failed/canceled `ffprobe` runs; bounds `s.files`, `s.sessions` (evicting by `LastActive`) and `silo-state.json` maps with atomic `fsync` writes; fixes per-episode library progress keys (`episode:<imdb>:<S>:<E>`), AltMount mount visibility waits before probing and streaming, TMDB library lookup and fallback, season-pack `rememberPack`/`recordPlayback`, explicit `start_position: 0`, empty-body `DELETE /api/v2/playback/{id}`, omitted `season_number`, and past-end catalog cursors.

## [0.1.0-beta.91] - 2026-12-21

Beta.91 removes Media Manager's own Continue Watching row from the Stremio/Nuvio addon manifest and Silo home screen so players do not show duplicate rows. See the [release record](docs/releases/v0.1.0-beta.91.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Changed

- Removed Media Manager's own `Fortsæt` catalog row (`mm-fortsaet`) from the Stremio/Nuvio addon manifest and the Continue Watching section from the Silo home screen, avoiding duplicate rows beside the player's built-in Continue Watching. `/api/v2/progress` and Min side's continue-watching list remain intact.

## [0.1.0-beta.90] - 2026-12-19

Beta.90 adds a built-in Silo-compatible API v2 alongside the Stremio/Nuvio addon and makes stream measurement and selection learn from measured tracks. See the [release record](docs/releases/v0.1.0-beta.90.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Added

- **Silo-kompatibel API v2:** The addon listener also serves the Silo iPhone/iPad API under `/api/v2/` with sign-in through existing Media Manager viewers, library and search browsing, playback plans, direct Range streaming, progress, favorites, watchlist and watched state, and on-demand Usenet preparation with fallback to a library file.

### Changed

- Stream selection learns separately from measured programme audio, readability and Dolby Vision compatibility. Only measured programme tracks confirm Danish speech. The addon identifies language information inherited from another episode.
- With measuring on open enabled, one background choice serves each uncovered list. The children's night job shares its budget across retries, rotates between titles and can explore after a misleading hint. Viewer reservations and Playback Shield remain in force.
- Releases that fail three countable preparation attempts for the same title within 24 hours are hidden for that title for seven days; timeouts, network errors and unsettled retrieval errors do not count. Dead articles still hide immediately, and Silo falls back to the library file when a prepared Usenet release fails.
- **Klargøring** shows actual NZB requests, reuse, unresolved costs, forecast accuracy, reasons for individual choices and coverage over recent runs. The new observations use existing measurement JSON and bounded profile state. The database schema is unchanged.

## [0.1.0-beta.89] - 2026-12-18

Beta.89 restructures the Go backend and database layer into small, focused parts and adds a searchable Go file guide, without changing the interface or behaviour. See the [release record](docs/releases/v0.1.0-beta.89.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Changed

- Go services, adapters, API handlers and the PostgreSQL layer are split into smaller files and packages with one responsibility, enforced by the architecture test and a 500-line ceiling per production file.
- Playback rules live in their own package with a focused browser check and quick area test.
- Added a Danish searchable Go file guide covering every file, its responsibility and related tests, with an automatic completeness check and an HTML snapshot.

## [0.1.0-beta.88] - 2026-12-18

Beta.88 makes live playback respond quickly when a player cancels or closes its transfer, while keeping the existing buffering, history and QoS timing rules. See the [release record](docs/releases/v0.1.0-beta.88.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Changed

- Live playback now skips canceled/incomplete transfers from the active view after about 3 seconds instead of showing them as paused for up to 4 minutes; completed range responses keep the normal burst-buffering grace.
- Failed zero-byte retries cannot resurrect a stopped playback, and chunked 206 responses with Content-Range are recognised as complete.
- Afspilning polls every 3 seconds while active and labels inactive sessions “Ingen overførsel”; the overview and sidebar poll every 5 seconds.

## [0.1.0-beta.87] - 2026-12-18

Beta.87 adds plain-Danish live playback explanations and a conservative learning release engine that applies measured upload reliability across titles. See the [release record](docs/releases/v0.1.0-beta.87.md) for verification details and rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

### Added

- **Live-forklaring:** Active playback cards explain who is watching what, quality, source, indexer, first-byte wait, latest measured transfer speed and file progress. Failure codes and stopped sessions are explained in history, while pauses are described as observed inactivity with possible causes.
- **Lærende udgavemotor:** Release groups with at least 10 independent measured attempts across at least two titles are preferred when at most 10 % of uploads were unreadable and demoted at 30 % or more. The ranking is applied in stream lists, evening exploration and manual pre-measure retries; identical uploads count once with unreadable taking precedence, format suffixes are ignored, and the result is shown under Klargøring → Indexer-indsigt.

## [0.1.0-beta.86] - 2026-12-17

Beta.86 completes the old Plex queue cleanup by also retiring old search and retrieval events that were scheduled for later once they are older than the selected age. See the [release record](docs/releases/v0.1.0-beta.86.md).

## [0.1.0-beta.85] - 2026-12-17

Beta.85 makes the old Plex queue cleanup age configurable from 7 days and older (default 30). See the [release record](docs/releases/v0.1.0-beta.85.md).

## [0.1.0-beta.84] - 2026-12-17

Beta.84 adds the plain-Danish Status page and confirmed old Plex queue cleanup, streaming background lane controls, Nuvio profile status and backup link fixes. See the [release record](docs/releases/v0.1.0-beta.84.md).

**Upgrade:** this release keeps the database schema at 91. Take a verified backup before upgrading.

## [0.1.0-beta.83] - 2026-12-17

Beta.83 brings the three selectable designs closer to the demo layouts while
keeping every route, data loader and owner action shared. See the
[release record](docs/releases/v0.1.0-beta.83.md) for verification details and
rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified
backup before upgrading.

### Changed

- **Nordisk ro** uses a fixed left sidebar on desktop with navigation icons.
- **Biografmørkt** uses a cinematic overview hero with artwork and overlay, larger rounded cards and pill buttons.
- **Redaktionelt** uses a magazine header with a large serif name, navigation between rules, double rules under page titles, serif card titles and square corners.
- Corrected the OldBoys glossary and indexer conformance notes and recorded the provider-side treasure-maps request limit observed on 2026-12-17.

## [0.1.0-beta.82] - 2026-12-17

Beta.82 adds three selectable designs and improves indexer searches and the
owner website's everyday use. See the
[release record](docs/releases/v0.1.0-beta.82.md) for verification details and
rollback guidance.

**Upgrade:** this release keeps the database schema at 91. Take a verified
backup before upgrading.

### Added

- **Udseende:** choose between **Nordisk ro**, **Biografmørkt** and **Redaktionelt** under Indstillinger → Udseende and in the mobile menu. Each design starts with its recommended light or dark mode; light, dark and follow system remain separate choices, saved in the browser (`mm-design` and `mm-theme`) and applied before first paint.

### Changed

- Indexer search pages use the provider's stated offset and actual page size, read and normalise more Newznab metadata fields, skip unsupported detail/NFO endpoints, pick the best browse enrichment candidate, use air dates only as an episode-number fallback with no episode evidence, and tie-break newer uploads on `usenet_date`.
- The mobile streaming overview, summary cards, playback cards, support counts, workflow action dialogs and long text wrap fit narrow screens more reliably; failed reads never appear as zeroes, and segmented filters and buttons have improved keyboard and contrast behaviour.

## [0.1.0-beta.81] - 2026-12-17

Beta.81 is a large streaming release: personal Min side pages, guest passes,
Min liste, Unge profiles, self-healing problem reports, Stream Doctor and
playback statistics, catalog and collection management, a stream relay, and a
streaming-only mode that can hide Plex. See the
[release record](docs/releases/v0.1.0-beta.81.md) for verification details and
the [Danish owner guide](docs/owner-guide-da.md) for the new features.

**Upgrade:** this release moves the database schema from 74 to 91. Create and
verify a backup first and copy `.env`, `.env.stremio`, key files, active catalog
configuration, generated addon tokens, uploaded collection art and media
separately; schema 91 is forward-only. See
[installation and upgrade](docs/releases/v0.1.0-beta.81.md#installation-and-upgrade).

### Added

- Premeasure what the family will watch tonight first (Min liste and next episodes); gentle notice when one personal link streams from two places
- **Read-only production smoke check:** `scripts/smoke/prod-smoke.py` checks a running installation with GET requests and `docker logs`, without changing data or contacting providers; see the [smoke guide](docs/operations/prod-smoke.md).
- **Backup completeness and verified restore:** verified backups now cover viewers, reports, catalog versions, Min liste and settings, and an automated round-trip check proves the real backup restores them. The backup remains PostgreSQL-only: copy `.env`, `.env.stremio`, key files, generated addon tokens, active catalog configuration, uploaded collection art and media separately; see [what the encrypted backup does not contain](docs/operations/backup-roundtrip-test.md#what-the-encrypted-backup-does-not-contain).
- **Nuvio og Stremio on Oversigt**: a compact card now shows plays today and over the last seven days with a small seven-day sparkline, who watched most recently, Klargøring coverage per profile, open problem reports and the Playback Shield state, even when nobody is playing and whether or not the Plex module is shown.
- **Selvhelbredende fejlrapporter** (schema v85, `support_tickets.actions`, title-scoped `streaming_release_bans` and `streaming_release_failures`): a "Mangler dansk tale"/"Forkert sprog" report measures the last played release when unmeasured and, when the measured file has no Danish audio, hides that release for that one title for everybody and tells the person on Min side that another version comes next time. A "Starter ikke" report marks the release as failed for that one title so the next source list prefers another upload. Every automatic step is recorded on the ticket under Fejlrapporter and can be undone with one click (`POST /api/v1/support/tickets/{id}/actions/{actionID}/undo`).
- **Indexer-indsigt** on Klargøring (`GET /api/v1/system/streaming/insights`): what real ffprobe measurements taught about Danish audio and Danish subtitles per indexer, per release-name hint (NORDiC, DANiSH, MULTi, DK and no hint) and per release group, shown in three small tables. Night premeasure now explores release groups with a good measured Danish-audio record first among equally ranked uploads without a Danish hint.
- **Indexer-ROI** on Klargøring (`GET /api/v1/system/streaming/indexer-roi`, schema v86 `stream_release_failure_events`): for the last 30 days per indexer, searches made, current API limit use, uploads viewers actually played to the end, measured Danish audio and failures (missing Usenet articles and releases that could not start), with a plain Danish verdict per indexer: *Giver meget*, *Giver lidt*, *Bruger kun forespørgsler* or *Ingen data endnu*. Failures are kept in a durable history so a release that later prepares successfully, is deleted from the current health cache or expires still counts in the window. When two indexers share a name, playback and failure evidence is not split between them and the row says so.
- **Måling og klargøring** under Indstillinger → Stremio og Nuvio (`GET/PUT /api/v1/settings/streaming`): the Playback Shield, measuring on open and the night premeasure time per profile, which needed the server's `.env` before, now change on the website. They apply at once (the night run is only moved, never started extra), are kept in `runtime_settings` for the next start, and the `.env` values stay the defaults until something is saved.
- **Afspilningsskjold** now lets the live Playback Shield pause nightly premeasure (including ffprobe preparation), explore measuring and scheduled catalog rebuilds while anyone is streaming from Stremio/Nuvio, and resumes automatically after a 15-second quiet grace period. Speculative per-list preparation is skipped and measuring is capped while someone watches; the live state is shown on **Klargøring** (for example "Afspilningsskjold: aktivt, 2 ser lige nu – klargøring venter").
- **Stream relay** (`media-manager stream-relay`, `internal/relay`, optional): a stateless proxy in front of the Stremio/Nuvio addon, run outside updates, so a Media Manager restart no longer stops what people watch. Requests wait for Media Manager to come back, and a cut-off video continues from the exact byte it reached once the answer is provably the same file. Tested end to end on a copy with a real 1080p film: a 25-second outage mid-stream gave byte-identical output.
- **Nyt i Media Manager**: a one-time card on Oversigt that explains the new features in plain Danish with a link to each; closing it keeps it closed in that browser.
- **Skærmtid** on Afspilning (7 days or more): each child's (Unge and Børn) watch time per day for the last week, and the week's total.
- **Spær udgivelsen i Nuvio** on a problem report (schema v84, `streaming_release_bans`): bans a release from every Nuvio/Stremio list for good, matched by normalized release name so copies on other indexers disappear too; cached source lists are dropped at once. Bans are listed under Fejlrapporter and can be lifted (`GET/POST /api/v1/streaming/release-bans`, `DELETE …/{key}`). The menu shows the number of open problem reports.
- Backend features that had no website controls now have them: **System → Opgaver** (background work per kind in Danish: waiting, due, retrying, done), **Bibliotek → Filer** (every managed file, and titles still missing), **Arkivér** on a title without files (with undo), restore or permanently delete an **adopted file** in the recycle bin (deleting needs an explicit tick), **Titelsamlinger** (create collections of library titles from search, delete them), **IMDb lists** on Lister (create, upload the CSV export), and **Hent indexere fra Prowlarr** on Kilder (read a Prowlarr backup, add chosen indexers turned off). Workflows also offer **Afklar afsendelse** for an AltMount submission stuck for 15 minutes and **Genoplív afviste arkiver** once a round is exhausted.
- **Workflow recovery** now offers all five backend recovery routes on the workflow and title pages — **Kontrollér gemt fil igen**, **Undersøg film igen**, **Genoplív afviste arkiver**, **Afklar afsendelse** and **Flyt til andet bibliotek** — only when the server's own preconditions hold, each with a plain-Danish explanation and a confirmation step; moving links lets the owner pick another enabled library folder of the same kind and edition without touching AltMount content.
- **Ny adresse** per person under Indstillinger → Stremio og Nuvio (`POST /api/v1/settings/stremio/viewers/{name}/rotate`): the old address stops at once while the person keeps settings, Min liste, reports and history. A person whose address was used from 4 or more networks (IPv4 /24) in the last 7 days is flagged "er adressen delt?".
- **Min liste** (schema v83, `viewer_watchlist`): on Min side a person searches their own profile's catalogs (a Børn person never finds Unge-only titles), saves films and series and removes them again; the list appears as a personal "Min liste" row at the top of that person's own Nuvio/Stremio address (`mm-min-liste`). Up to 200 titles per person; only titles in the profile's catalogs can be saved.
- **Nuvio-profiler** on the Samlinger page: check or update every Nuvio profile (rows, collections, look, home screen) from the website (`GET/POST /api/v1/system/nuvio-profiles`). Media Manager only writes a request file into `<stremio data>/nuvio-sync/`; an optional helper on the host runs the profile tool and writes the result back, so Media Manager needs no Docker access. The card appears only when the helper has created `nuvio-sync/enabled`.
- **Samlinger** (`/kataloger/samlinger`): see every Nuvio collection tile per profile as Nuvio shows it, upload an own tile picture (JPEG) or logo (PNG), set the backdrop behind a focused tile (https only) or remove own art to fall back to the automatic picture — without the server-side render script (`GET /api/v1/system/nuvio-collections/{profile}`, `PUT/DELETE …/tiles/{tile}/cover|logo`, `PUT …/tiles/{tile}/hero`). Uploads are checked to be real JPEG/PNG images of 320–8000 pixels and at most 4 MB; the collections are rebuilt at once.
- With the Plex module hidden, **Oversigt** becomes a streaming overview: who is watching now, plays today, watch time and people the last 7 days, how much of the home screen starts at once, open problem reports, the week's most watched titles and Stream Doctor problems. The "Tilføj titel" button is hidden with the module.
- **Katalogstudie** (`/kataloger/studie`, schema v82 `catalog_versions`): edit the Nuvio/Stremio catalog rows on the website — move libraries and rows, rename rows, show or hide them, put them on the home screen, or edit the whole settings file as JSON. *Tjek* lists errors (block saving: invalid JSON, missing names, duplicate ids, bad types) and warnings (rows that were empty or nearly the same titles at the last build). *Gem og byg kataloget* applies the settings at once without a restart and rebuilds the catalog. Every save keeps the previous settings as a version (50 per profile) that can be restored, and *Brug de indbyggede igen* returns to the built-in settings, which then follow new versions again (`GET/PUT /api/v1/system/catalogs/{profile}/config`, `…/config/check`, `…/config/builtin`, `…/versions/{id}/restore`).
- **Katalogstudie linter** (`POST /api/v1/system/catalogs/{profile}/lint`): before saving, Media Manager checks the edited rows and lists plain-Danish warnings for rows that share more than 60 % of their titles, rows that are empty or show fewer than 5 titles, duplicate row names, talk shows or soap operas in kids rows, and kids titles above the age limit. Warnings name the affected rows and never block saving.
- **System → Server** and **System → Log**: CPU, memory, disk space (folders on one disk shown once) and Media Manager's own network traffic, refreshed every 5 seconds (`GET /api/v1/system/host`), and the newest 1000 log lines kept in memory with a level filter and search (`GET /api/v1/system/logs`). API keys, passwords, bearer tokens, URL passwords and long tokens such as personal addresses are hidden; record ids stay. The console log is unchanged.
- **Klargøring** page (`GET /api/v1/system/streaming`): per Nuvio/Stremio profile, how much of the catalog starts at once (first screen and whole catalog with a measured Danish choice, how many come from the library, how many were readied last night), why films are missing (grouped reasons), up to 100 missing titles, and the latest searches per indexer with found/selectable counts and quota status. Formerly only visible on the addon's hidden sources page and in files on the server.
- **Indstillinger → Moduler** (schema v81, `runtime_settings`): the Plex library module (Bibliotek, Film, Serier, Find manglende, Tilføj, Kalender, Kræver handling, Anmodninger, Arbejde, Lister) can be hidden from the menu for streaming-only use (`GET/PATCH /api/v1/settings/modules`). Nothing is deleted and hidden pages still open from a direct link. The menu is regrouped streaming-first: Oversigt, Afspilning, Fejlrapporter and Kataloger on top, then Bibliotek, Opgaver and Drift; with Plex hidden the phone bar shows Oversigt, Afspilning, Rapporter and Kataloger.
- **Rapportér et problem** (schema v80): on Min side a person can report a problem with one of their own playbacks in one tap (Mangler dansk tale, Mangler danske undertekster, Hakker eller stopper, Forkert film eller afsnit, Dårlig billedkvalitet, Andet) with an optional message, and follows their own cases under *Dine sager*. The report carries the server's own playback record (release, source, indexer, quality, start time, speed, progress; never the IP address) and is limited to 20 per person per day. The owner sees and answers them under **Fejlrapporter** (`GET /api/v1/support/tickets`, `POST /api/v1/support/tickets/{id}/resolve`), with advice per problem type; the reply shows on the person's page.
- **Afspilning** now has statistics for the chosen period: an *Udvikling* chart per day (plays, hours watched or median start time, with hover values and a table view), watch-time share by source and by quality, the most watched titles (a series counts once) and **Stream Doctor**, which lists playback that went wrong (failures, slow starts, a connection slower than the file needs, stops after a few seconds) with a plain-Danish explanation and advice.
- **Min side**: every person with an own address now has a personal page at `<base>/<personal token>/min-side` (Danish, dark green, no scripts): step-by-step Nuvio install help with a QR code, their own TV settings (device and Dolby Vision, saved only from the page itself) and what they watched in the last 30 days. It needs no extra login because the personal address already is the person's key, and it never shows other people or shared tokens. The owner finds a **Min side** link per person under **Indstillinger → Stremio og Nuvio** (`portal_url` on the viewer API).
- **Gæstepas**: a personal Stremio/Nuvio address can now end by itself (schema v79). Choose *Gæstepas, 48 timer / 7 dage / 30 dage* when adding a person (`expires_in_hours` on create, 1–8760); after the end the address answers like an unknown one. The website shows "Gæstepas til …" or "Gæstepas udløbet" and can extend the pass or make it permanent (`expires_in_hours` on `PATCH`, `0` = no end) without changing the address.
- **Unge** is now a first-class viewer profile beside **Voksen** and **Børn** (schema v78). A Børn person's own address always leaves out the teen section, whichever URL is installed; an Unge person's address always includes it. Owners pick the profile when adding a person and can switch a person between Unge and Børn under **Indstillinger → Stremio og Nuvio** (`profile` on `PATCH /api/v1/settings/stremio/viewers/{name}`). Existing kids viewers become Unge, so nobody's address changes on upgrade; the old `uden-unge` URLs keep working.
- **Playback Shield (QoS)** automatically pauses background premeasure sweeps and throttles speculative per-list measurements whenever viewers are actively watching (`STREMIO_PLAYBACK_SHIELD=off` disables it), exposed via `shield` on `GET /api/v1/system/playback`.
- Per-viewer `max_concurrent_streams` limit (`0` = unlimited, `1–20`) on `PATCH /api/v1/settings/stremio/viewers/{name}` (allowing seeks on the active stream and episode switches on the same show while rejecting extra simultaneous titles with HTTP 429) and immediate admin stream termination via `POST /api/v1/system/playback/terminate` (HTTP 410 reconnect cooldown).
- Stremio/Nuvio playback history (including Stream Doctor telemetry: `indexer`, `ttfb_ms`, `peak_bits_per_second`, `failure_code`) and Usenet release health (`blocked`/`dead`/`probed`) now persist in PostgreSQL (`streamingstore`, schema v76) via non-blocking async writers outside hot playback locks, with automatic one-time import from `playback-history.json` and `release-health.json` (`*.migrated.bak`).
- Personal Stremio/Nuvio viewers and shared-link settings now persist in PostgreSQL (`accountstore`, schema v75) with AES-256-GCM sealed tokens, O(1) SHA-256 token lookup, S17 restore-verified backup coverage, and automatic one-time import from `viewers.json` (preserved as `viewers.json.migrated.bak`).
- Verified database backups under **System → Backup** now offer a direct download link (`GET /api/v1/backups/{id}/download`, including off-site fallback when the local file was pruned).
- **Afspilning** now supports a 90-day history window in addition to 24 hours, 7 days and 30 days.
- **Indstillinger → Notifikationer** now shows the recent notification delivery log with delivery status, HTTP response code and failure details.
- Release blocklist management is now exposed in the web UI: owners can block candidates directly from a workflow's candidate list and review or remove active blocks under **Kilder → Blokerede udgivelser**.
- Personal Stremio and Nuvio addresses now have [device preferences](deploy/stremio/README.md#device-preferences-and-stream-cards) for automatic ordering, 4K TVs, HD TVs and mobile devices.

### Changed

- **Bibliotek** and **Overtag bibliotek** now ask the server for one page, search or title-matching batch at a time (`GET /api/v1/library`, `POST /api/v1/media/title-matches`) instead of paging through the whole catalogue (up to 10,000 titles in 50 serial requests): the library filters, sorts, pages and counts on the server, the adoption review matches deduplicated filename title guesses in bounded batches of up to 50 (one kind, exact title/year only) instead of searching the library for every visible row, and `GET /api/v1/media?imdb_ids=…` answers batch IMDb lookups beside `tmdb_ids` (up to 50 of each in one call).
- The night premeasure run now also measures, for a film with no upload hinting at Danish speech, the one upload most likely to have it anyway (1080p before 720p, retail/DK-subtitled and Blu-ray before web; never 2160p or Dolby Vision), up to 40 per run. Measured on production, 24 % of uploads without a Danish name tag had Danish speech (37 % at 1080p, 5 % at 2160p): Danish films and Nordic Blu-rays of animated films. The measurement decides as for every upload; no language rule changes.
- A restart or update no longer starts a full premeasure run when one finished in the last 20 hours; the next run waits for the night. On 14 December each restart had cost 400–900 indexer queries for no new ready title.
- The night premeasure run prepares the titles people saved on **Min liste** first (most saved first, per profile, up to 60, only titles in the profile's catalogs), so they start at once.
- Hot-path streaming scaling: restored kernel zero-copy `sendfile(2)`/`io.ReaderFrom` on `/play` and `/usenet` (in 4 MiB slices preserving TTFB & live bitrate), shared viewer-independent Usenet search results across `device`/`dolby_vision` preferences with singleflight coalescing, raised interactive browse concurrency from 4 to 12 while capping background premeasure searches at 4, and replaced `mm.Library()`'s paginated HTTP loop with direct bulk SQL reads.
- `/tilfoej` now looks up existing library matches by TMDB ID batch (`GET /api/v1/media?tmdb_ids=...`) instead of serially paging the full catalog on open; UI mutations now invalidate targeted query keys instead of resetting the whole cache, and the largest `internal/stremio` files (`playback.go`, `usenet.go`, `addon.go`) were split for maintainability.
- Split the largest Go files (Stremio playback, Usenet, addon and the Newznab, PostgreSQL search and acquisition search/browse code) into cohesive files, and moved JSON state-file writes for playback history, watch history, release health, choice records, UFC artwork and boxing days out of their global mutexes: data is copied under the lock and written afterwards in version order, so a slow write can never replace newer state.
- Separated core background maintenance (restore-verified database backups, off-site uploads, notification deliveries and expired-state DB cleanup) from the acquisition/Plex queue so `BACKGROUND_TASKS=off` keeps automatic S17 backups and notifications running without an external backup-worker sidecar (`CORE_BACKGROUND_TASKS=off` disables the core lanes too).
- Removed the duplicate **Afspilning** tab from **System**; `/system/afspilning` now redirects cleanly to `/afspilning`.
- Nuvio collection builds skip remote TMDB, Wikipedia and UFC artwork lookups when local tile art and hero backdrops already exist, and `ready-movies`/`ready-series` checks run outside the pre-measure lock with fast manifest probing.
- Background pre-measuring spaces consecutive searches past the indexer pacing interval across profiles so parallel runs do not collide into the browse soft deadline.
- Indexer allowance reads (`StreamingGrabAllowances`, `IndexerUsages`, and `GET /api/v1/streaming/budgets`) batch provider limit and reservation queries instead of querying per indexer.
- The overview counts covered seasons in bulk and loads workflow details only for the requested page. The overview, work and queue screens show when background processing is disabled.
- The catalog screen filters rows by name or library and fetches titles only when a row opens. Menu and overview polls request only live playback sessions.
- Upgraded NuvioTV stream cards to the Cinema Badges set (23 retina PNG badges including `★ ANBEFALET`, `⚡ KLAR`, `4K UHD`, `1080p`, `720p`, `DD+`, `TRUEHD`, `DTS-HD`, `WEB-DL`, `WEBRIP`, `BLU-RAY`, `REMUX`, Danish/UK flag badges, and fixed `SÆSONPAKKE` matching for `"Hele sæsonen i én pakke"`), organized into semantic groups for NuvioTV's in-player badge HUD, with `?v=3` cache-busting on badge URLs and cleaner `▶ Førstevalg` titles without repeating `▶ Afspil`.

### Fixed

- Phone and tablet layouts now keep every control at least 40×40px, let wide tables scroll inside their own region, keep the menu usable and pass dark-theme contrast, with Playwright coverage for every page at 390×844 and 768×1024 plus focused tests for the eight most-used pages. Hidden Katalogstudie rows and Stremio viewer actions no longer fall below a comfortable tap size or lose contrast in the dark theme.
- Failed notification deliveries now stand out with a marked row in **Indstillinger → Notifikationer**, and events such as *Backup fejlede*, *Overtagelse fejlede* and *Sprogkontrol fejlede* are shown in Danish instead of falling back to English. Under **Kilder → Blokerede udgivelser** the owner can now add a block directly from recently observed releases as well as remove existing ones, and **System → Backup** only offers *Hent fil* when a verified backup has a filename and an available local or confirmed off-site copy.
- Fase 1.5 stabilisation: admin stream termination now actually stops an active file transfer (cancel checks inside the copy loop plus an immediate write deadline), the per-viewer concurrent stream limit is decided atomically together with session registration and no longer lets a paused stream resume past the limit, playback history keeps a permanent `viewer_id` (schema v77) so a re-created viewer with the same name never inherits old watches, `ttfb_ms` is stamped on the first body byte instead of after the first 4 MiB slice, and PostgreSQL playback/release-health writes go through a bounded ordered queue with retries that never blocks playback. The owner UI can set 1–20 or unlimited streams per viewer and confirms viewer and title before stopping a stream.
- Nuvio's `Klar med det samme` (`ready-movies` / `ready-series`) now includes library titles only when they actually have a current playable AltMount library file (`playable_files > 0` on `GET /api/v1/media`), preventing unacquired wanted titles from appearing as ready.
- SQL season and episode variant matching in PostgreSQL (`readmodels.go`, `seerr_status.go`, `seerr_requests.go`, `servarrstore`) no longer truncates three- or four-digit season/episode numbers via `lpad(..., 2, '0')`.
- Background pre-measuring extends its post-search cooldown when an incomplete search leaves slow indexers finishing in the background.
- Healthy TMDB episode-schedule refreshes no longer log `(0 failed)`, avoiding false `WARN` entries in the addon log.
- Nuvio catalog rows no longer duplicate each other or surface late-night talk shows and soap operas in *Engelske serier*: `english-series` excludes `Talk`, `News` and `Soap`, `Mest populære` and *Anbefalet af Common Sense* use vote-count sorting (`most_voted`) instead of cloning `Nyt og populært`/`Populære`, and `Nyt og populært` focuses on recent releases.
- Pre-measured single-episode TV series (`S01E01`, etc.) now appear in Nuvio's `Klar med det samme · Serier` (`ready-series`) instead of being misclassified as movies and filtered out or leaked into `ready-movies`.
- Live playback sessions created without a title now stay open to metadata backfill on subsequent range requests.
- A small, isolated read near the end of a movie or episode no longer moves an early playback position to the end. Progress still reflects bytes read by the player and can include buffered media.
- Nuvio ready-first lists keep a valid preview available while the search runs. They wait up to 300 ms for ordinary ready files, up to 1.2 seconds when a higher resolution needs an HD alternative, and no extra time when both tiers are ready.
- Measured resolution wins over filenames. An eligible HD option can follow the first 4K choice. Automatic retries of an HD or SD selection respect its resolution ceiling. Kids profiles prioritize measured Danish speech.
- Cinema Badges now marks one final first choice, moves Danish badges forward, distinguishes DTS from DTS-HD and recognizes the player's 4K, DD+ and active language signals.
- Nuvio streaming hubs (DR, TV 2, Viaplay, Netflix) no longer show duplicate tab labels (`Nyt på DRTV`, `DR`, `Nyt på TV 2 Play`, `TV 2`, `Viaplay`): redundant `danish-series-*` rows were removed from `streamingHubs` in favor of the complete `streaming-*` rows, and `hubCollection` now deduplicates tabs with identical display names.

## [0.1.0-beta.80] - 2026-12-13

### Fixed

- Nuvio and Stremio can find older OldBoys seasons hidden behind newer uploads. Series searches share cached pages, narrow full results by season and episode, and reject spin-offs that only share the beginning of a title. See [OldBoys series searches](docs/operations/oldboys.md#series-searches-in-nuvio-and-stremio).

## [0.1.0-beta.79] - 2026-12-13

### Changed

- Nuvio and Stremio can open title pages faster. Media Manager prepares details for the first cards in catalog rows, reuses verified TMDB identities and loads Danish episode details while TVDB checks for missing episodes. Recent complete pages survive restarts within their six-hour lifetime. See [title cache settings](docs/operations/manual-install.md#nuvio-and-stremio-title-details).

## [0.1.0-beta.78] - 2026-12-13

### Fixed

- Stremio/Nuvio playback no longer loops on HTTP 503 when an already-prepared file has been marked `degraded` or `corrupted` by AltMount: `searchEntries` now verifies prepared-file health before binding ready choices, `evictPreparedByPath` and `dropStalePrepared` drop sibling cached choice records pointing at a quarantined file, `loadPreparedTitles` skips quarantined files across restarts, and `tryFallback` marks unhealthy fallback records dead instead of leaving zombie ready files behind.

## [0.1.0-beta.77] - 2026-12-13

### Added

- Dedicated **Kanaler & Studier** Nuvio collection (`media-manager-kids-hubs`) on the kids profile with 9 colourful channel and animation-studio hubs (DR Ramasjang, Disney, Pixar, DreamWorks, Illumination, Studio Ghibli, Nickelodeon, Cartoon Network, and DR Ultra on teen profiles) rendered with official TMDB logos.
- Dynamic live catalog rows: `ready-movies` / `ready-series` (**Klar med det samme**) showing instant-ready library and pre-measured titles, plus `family-popular-movies` / `family-popular-series` (**Populært i familien**) on the adult profile, all supporting Danish genre filtering.
- Seasonal `home_months` gating on catalog rows (`[11, 12]` on Christmas home rows in `catalogs.json` and `catalogs-kids.json`) so holiday rows automatically appear on the home screen in November–December and stay tucked inside their library folders the rest of the year.

### Changed

- Title metadata now prefers official Danish/HD TMDB PNG title logos (`logo`), localizes series episode titles and overviews to Danish via cached TMDB season lookups, and upgrades episode stills and TMDB fallback posters to `w780`.
- Kids `/uden-unge` collection filtering now strips teen-only sources from hub folders and omits hubs left empty (such as DR Ultra on young-kids profiles).

## [0.1.0-beta.76] - 2026-12-13

### Added

- Dedicated **Streaming** Nuvio collection (`media-manager-streaming`) on the adult profile with 10 platform hubs (DR, TV 2, Netflix, Disney+, HBO Max, Apple TV+, Prime Video, Viaplay, Paramount+, BBC) rendered with official TMDB vector/HD brand logos and matching ambient backdrops.
- Three new Nuvio stream badges (`BIBLIOTEK`, `SÆSONPAKKE`, `MINDRE FIL`) in `badges.json` and `internal/stremio/assets/badges/`.

### Changed

- Redesigned adult Nuvio collection tiles with per-library dark-cinema colour palettes, bespoke kickers, and matching transparent title logos (`collection-art/picks.json`, `prepare.py`, `render.mjs`).
- Upgraded Nuvio stream choice cards to a cleaner 2-line scannable layout (language/subtitles/HDR on line 1, audio/source/size on line 2) and refreshed all 14 PNG stream badges with sleek glass/cinema gradients.
- Upgraded TMDB artwork resolution (`w780` posters, `w1280` hero backdrops) across catalog snapshots and title metadata, upgrading low-resolution `metahub.space` artwork automatically, and added Danish descriptions and Danish genres to adult catalog responses.

## [0.1.0-beta.75] - 2026-12-13

### Added

- Main-profile scheduled pre-measuring (`STREMIO_PREMEASURE_AT`, `_SCOPE`, `_ROWS`, `_DEPTH`) so popular home-row titles on the adult Nuvio/Stremio profile prepare their top universal release ahead of time while protecting each indexer's viewer grab reserve.

### Changed

- Raised daily speculative prewarm limits (`listPrewarmPerDay` to 150, `nextEpisodePrewarmPerDay` to 200) so households with many viewers keep instant starts and seamless next-episode autoplay on busy evenings.
- Moved the 8+ animated collections (`De Utrolige`, `Zootropolis`, `The Croods`, `LAIKA`) from empty `max_age: 7` rows into `Film for unge` (`unge-film`) and removed the empty `Rasmus Klump` movie-collection row in `catalogs-kids.json`.

### Fixed

- Streaming browse searches (`/api/v1/streaming/search`) now filter untouched Blu-ray and DVD disc images (`DVDR`, `DVD5`/`DVD9`, `VIDEO_TS`, `BDMV`, `ISO`, `COMPLETE BLURAY`) via `releases.FullDiscRelease` before listing or pre-measuring releases.
- Playback tracking now expires idle sessions before checking `known(key)` and recovers title/source metadata from prior or historical sessions when resuming a stream after an idle timeout or restart, preventing blank rows on the playback dashboard.

## [0.1.0-beta.74] - 2026-12-13

### Changed

- Owner web UI polish across overview, global search, library, title detail, add title, Stremio/Nuvio viewer sharing, playback, Seerr requests, catalogs, calendar, work, attention, error log, sources, lists, and system/AltMount: keyboard navigation and clean clear buttons in search, mobile live indicator and desktop quick-add link, unified recent-additions cards, gap-free hero tiles, clickable upcoming episodes, calm healthy system summary, poster corner status badges with filter counts and one-click clear, season progress bars and smart auto-expand, in-library badges on add search, copy/open/share/reveal controls and Dolby Vision hint for family links, person-filter chip on playback history, pending-approval banner on requests, polished catalogs rows and framed build log, calendar filtering with relative day badges, active workflow step progress and candidate filters, clickable system-problem/repair links, open-error highlighting with inline copy, mobile-sized touch targets on sources/lists, and live per-server download speeds on AltMount.

### Fixed

- Backend stability and concurrency: avoid Simkl malformed-redirect panics, deep-clone cached observations in `BrowseService`, wait for HTTP/Stremio shutdown and playback flush before closing PostgreSQL, bound FUSE `LocalFolders` reads, cut support-bundle redaction at the earliest secret marker, reject JSON `null` in Servarr updates and integration configs, check `rows.Err()`, and ensure AltMount sessions log out.
- Stremio/Nuvio addon: restore `ReadyFirst` fallback for saved season-pack cards, prune expired completed and failed per-choice state files on disk, merge `CompleteSeries` packs across seasons, sync kids `coveredPack` entries with measurements and damaged-file eviction, clear stale Dolby Vision/track fields in `forgetMeasurement`, and bound `libraryDanish` to kids mode.
- Read-only AI proxy, UI and CI scripts: block `/api/v1/settings/stremio` routes on the loopback proxy, allow re-commissioning OldBoys in the UI, guard profile copy and default-enabled state, fix `MissingPage` per-tab state and bulk guard, refresh health after Plex fixes, fix live progress in `watchSummaries`, classify `downloading`/`pending` requests with complete Danish error and attention labels, and harden CI cleanup scripts.

## [0.1.0-beta.73] - 2026-12-12

### Changed

- Addon 3.14.0 for Nuvio in ready-first mode now offers up to four distinct choices and can show a ready library file or saved episode while the original search finishes. Reopening the list reveals additional results. Existing addon identities, catalog schedules and viewer links are preserved.
- Saved season packs reuse track measurements from the same upload and season, preferring the requested episode and then episode one. Inherited languages are labelled. A measured exception overrides the season sample.

### Fixed

- Concurrent list requests share work. A damaged release invalidates affected lists, and confirmed damaged episode files stay out of ready packs across restarts for two hours.
- Transient preparation failures no longer condemn an upload. Fallback choices respect the original list, playback target and subtitle evidence. Next-episode preparation shares a cooldown across search results.

## [0.1.0-beta.72] - 2026-12-12

### Fixed

- Addon stream lookups for TMDB titles now use the TMDB connection saved in Media Manager settings.

## [0.1.0-beta.71] - 2026-12-11

### Changed

- The addon leaves continue-watching rows to the player. Both profile manifests omit “Fortsæt film” and “Fortsæt serier”.

## [0.1.0-beta.70] - 2026-12-11

### Added

- The owner can browse curated addon catalogs by profile, inspect build results and warnings, and start the nightly builder from the Kataloger page.

## [0.1.0-beta.69] - 2026-12-11

### Security

- **Go 1.27.5.** The toolchain moves from 1.27.4 to 1.27.5, which fixes the standard library's HTTP and HTTP/2 vulnerabilities GO-2026-7049, GO-2026-7051 and GO-2026-7052 that `govulncheck` reports for 1.27.4. The build image moves to `golang:1.27.5-alpine3.25` (1.27.5 has no Alpine 3.23 build).

## [0.1.0-beta.68] - 2026-12-11

### Added

- **The built-in catalogs stay the built-in catalogs.** The addon's catalog settings now follow each new version's built-in settings, unless they were changed locally (then they are kept): a copy equal to any built-in version ever shipped (`deploy/stremio/config/builtin-history.sha256`) counts as unchanged, also across skipped versions. The snapshot is rebuilt soon after its settings change, and a smaller result that the changed settings ask for (rows a new version removed) is accepted. A refused MDBList key no longer stops the build (it is built without MDBList), and keys never appear in `refresh.log`.
- **Catalog rows from public MDBList lists need no key.** Without an MDBList API key the catalog generator now reads a list from its public JSON address (as Radarr and Sonarr do) instead of leaving the row out, so an installation without a key gets the same list rows.
- **MDBList connection on the website.** Indstillinger → Forbindelser has an MDBList card. The key is stored encrypted and "Test forbindelse" checks it with MDBList. The catalogs use it for IMDb ratings and the Common Sense age ratings the kids rows choose by; without it the kids rows use TMDB certifications only. `STREMIO_MDBLIST_API_KEY` still wins when set.

## [0.1.0-beta.67] - 2026-12-10

### Added

- **The addon's curated catalogs come with every installation.** Media Manager now builds the catalog snapshots itself (Danish films and series, the kids rows and the rest): it installs the default catalog settings when the addon's data folder has none, builds a profile's first snapshot about a minute after start, and rebuilds every night (main 03:45, kids 04:15, Danish time) with its own TMDB token; MDBList rows come with `STREMIO_MDBLIST_API_KEY`. A new snapshot replaces the live one only when it keeps at least 90 % of the rows and 80 % of the titles, as before. Until now only a cron job on the host built them, so an installation from the Cosmos market showed just the library rows. The API image now includes Python for the catalog generator. `STREMIO_CATALOG_REFRESH=off` leaves the snapshots to an outside job.

## [0.1.0-beta.66] - 2026-12-10

### Removed

- **Cleanup without behaviour change.** Dead Go and web code is gone (forwarding wrappers, unused errors and API client loaders, helpers only tests used; tests now call the production helpers), as are the superseded AltMount patch bundle (the [AltMount fork](https://github.com/Media-manager52/altmount) carries those fixes) and the unused share-bundle script. Docs now match the code on automatic rounds (per workflow, invariant S20), backup retention, the live acceptance suite, the built-in addon and CI.

## [0.1.0-beta.65] - 2026-12-10

### Changed

- **OldBoys searches films by title and year.** OldBoys matches every word of a search, so a common title spread over more pages than Media Manager reads, and the last page was lost. Uploads whose name lacks the year were already held.
- **OldBoys pacing is at least 2 seconds** (OldBoys states 30 requests per minute); other indexers keep 3 seconds. A pacing stored earlier is kept, also on recommissioning, and existing installations can lower it with `PATCH /api/v1/settings/integrations/{id}`.
- **DK counts as a Danish tag on OldBoys** between name parts (ENG.DK, DK.ENG); a -DK group suffix and MultiSubs alone do not.
- **OldBoys is used for films and TV series only**, never for sports events.
- **Pre-measuring spares small grab allowances.** When several indexers list the same release, the copy from the indexer with the most grabs left is prepared.

## [0.1.0-beta.64] - 2026-12-10

### Fixed

- **An indexer at its grab limit no longer hides uploads that need no grab.** Stream lists left out every release of an indexer whose daily grabs were used up, also uploads whose NZB Media Manager already holds (NZB cache, 7 days): uploads already prepared and measured, which play without a new grab. Those now stay on the list; releases that would need a grab are still left out.

## [0.1.0-beta.63] - 2026-12-10

### Changed

- **Dependencies updated.** Go: pgx 5.13.0, modernc sqlite 1.64.0, x/sync 0.25.0, x/text 0.44.0. Web: Vite 8.4.1, Tailwind CSS and its Vite plugin 4.3.5 (kept in step), TanStack Query 5.108.4, typescript-eslint 8.74.0, axe-core Playwright 4.14.1. GitHub Actions: checkout 7.0.1, cache and cache/restore 6.1.0, setup-go 7.1.0, setup-node 7.2.0, upload-artifact 7.0.2 (Node 24; the self-hosted runner is newer than the required 2.327.1). The API image's base moves from Alpine 3.23 to 3.25: ffprobe 9.1 (was 8.0.1) gives the same track facts as before on a sample of real files, and pg_dump stays 18.7.

## [0.1.0-beta.62] - 2026-12-10

### Changed

- **Season packs come first.** One grab of a season pack covers the whole season, and every next episode is then already prepared. A season pack of at least 720p (not a whole-series pack) now comes before single episodes with the same Danish evidence: in stream lists (before a higher resolution), in the "▶ Afspil" pick (Danish subtitles still come first for adults, Danish speech for kids), in the next-episode preparation (a pack in the autoplay group, else the group's episode, else a pack), in measuring when a kids list opens and in kids pre-measuring. A pack is never offered as the smaller copy.

## [0.1.0-beta.61] - 2026-12-10

### Changed

- **A season pack is measured once.** A season pack is one upload with the same spoken and subtitle languages in every episode (upload rules). Media Manager now gives the languages of one measured episode to every episode of the same pack upload (not its length or picture), and does not read the pack's other episodes. A saved season pack's cards show those measured languages for every episode; measuring when a kids list opens now includes season packs (not whole-series packs).
- **Kids pre-measuring covers series.** Series in the kids rows are measured at their first episode, preferring a promising season pack, which covers the whole season with one grab. Default rows now include the home series rows.

## [0.1.0-beta.60] - 2026-12-10

### Fixed

- **Pre-measuring leaves each indexer's reserve to viewers.** The kids profile's pre-measuring never prepares a copy from an indexer with a quarter or less of its daily grabs left (another indexer's copy of the same release is used instead; otherwise the film is tried again the next day), and it pauses while an indexer has a quarter or less of its daily queries left. A first night of pre-measuring had used an indexer's whole small daily grab limit. New player-token route `GET /api/v1/streaming/budgets` gives each indexer's grab and query limit, use and remainder (no credentials or addresses).
- **Pre-measuring never gets in a viewer's way.** Choices listed only by the kids profile's background pre-measuring are forgotten before any a viewer was shown, so a child's open stream list keeps working however much it searches; recording a shown list no longer reads the mount before the list is sent; a promising upload that was prepared but never measured (Media Manager's measuring was busy) is measured again instead of being skipped; the report's first lists cover the last 24 hours.

## [0.1.0-beta.59] - 2026-12-10

### Added

- **The kids profile measures its films ahead of time.** A child's first stream list could not show measured Danish speech: measuring when a list opens takes seconds to a minute, and Nuvio does not fetch an open list again. With `STREMIO_KIDS_PREMEASURE_AT=HH:MM` (off by default) the kids profile makes sure each film has one upload that is ready in AltMount and whose own file was measured with Danish speech (or a library file with Danish speech): once when it starts and then every day at that time, the first screen of the home rows first (`STREMIO_KIDS_PREMEASURE_ROWS`, `STREMIO_KIDS_PREMEASURE_DEPTH`, default 8), then the rest of those rows and, with `STREMIO_KIDS_PREMEASURE_SCOPE=catalog`, every other film of the kids catalog. It prepares the most promising unmeasured upload (Danish original, Danish voice track named, `NORDiC.ENG`, then a Danish name tag; 1080p first) and the next one when the file has no Danish speech, through Media Manager as for a viewer, so indexer limits and pauses and grab allowances apply; never treasure-maps copies or season packs. Two films at a time at night, one during the day. A covered film's card stays ready after a restart while its file is on the mount. `premeasure/report.json` in the kids state folder gives every film's outcome and why a film is still missing, the preparations per indexer, and the first run's first screen as a measure set (covered before the first run and now); every kids movie list a viewer is shown is recorded with whether it had a ready Danish upload.

## [0.1.0-beta.58] - 2026-12-10

### Added

- **Each person chooses whether their TV shows Dolby Vision.** Indstillinger → Stremio/Nuvio → Personer has "Tv kan Dolby Vision" (Ved ikke, Ja, Nej) per person, also `PATCH /api/v1/settings/stremio/viewers/{name}` with `dolby_vision` (`name` is now optional). With Ja, cards of measured Dolby Vision profile 5 files are neither marked nor moved; with Nej they are left out whenever the list has other cards; Ved ikke (and the profile's shared link) keeps the "Kræver Dolby Vision-tv" warning and order. Lists for the three choices are cached apart.

## [0.1.0-beta.57] - 2026-12-10

### Added

- **Dolby Vision without an HDR10 fallback is marked.** Media inspection now reads a video track's Dolby Vision configuration record (profile and base-layer compatibility). A measured stream file with profile 5 (no HDR10 base layer, common on streaming-service WEB-DLs) is shown in purple and green by players and TVs without Dolby Vision, so its card says "Kræver Dolby Vision-tv", it comes after a copy every TV shows right at the same resolution, and it is never the "▶ Afspil" pick or the "Mindre fil" copy when such a copy exists. Profiles 7 and 8 keep their HDR10 fallback and are not marked.

## [0.1.0-beta.56] - 2026-12-10

### Changed

- **NORDiC.ENG suggests Danish speech.** Scene uploads named `NORDiC.ENG` carry Nordic voice tracks besides the English one (measured: English plus Danish, Finnish, Norwegian and Swedish audio), while `NORDiC` on its own mostly marks Nordic subtitles over English audio. Until such an upload is measured, its card says "Engelsk og måske dansk tale" instead of "Engelsk tale", and the kids profile measures these cards first. It stays a hint: only a measured Danish track gives "Dansk tale" and the kids profile's Danish-first order.
- **Each profile has its own measuring budget** (100 a day), so adults browsing with `STREMIO_MEASURE_ON_OPEN=true` never use up the kids profile's measurements.

## [0.1.0-beta.55] - 2026-12-10

### Added

- **Stream cards say which languages a file really has.** When AltMount prepares an upload for a viewer, Media Manager now reads the prepared file's tracks with ffprobe (only the header, usually under a second, nothing is downloaded) and the NFO that came with the upload, and stores the result for that exact indexer upload, per episode for a series (migration 0074, `stream_media_measurements`). Stream lists then show that upload's real spoken and embedded subtitle languages, resolution and length. A measurement never describes another upload: a copy with the same name on another indexer keeps its own facts, a measured copy leads its card so the card plays the file it describes, and a ready card that plays another copy's prepared file shows no measured languages. Forced-only subtitles and subtitle files beside the video (which the player is not given) do not count as subtitles; commentary and audio-description tracks do not count as spoken language; an untagged track takes its language from the track title or the upload's NFO. Matroska reports a track without a language as English, so a track title naming another language ("Dansk") wins over that default, and a lone "English" track is not trusted when the upload's NFO names only other audio languages. Name tags such as DKDUB or NORDiC no longer overrule what the file holds.
- **The kids profile measures the top cards when a list opens.** Up to five cards per title whose upload was not measured are prepared in the background (two at a time, at most 100 a day, 30 minutes per title; never treasure-maps copies, never season packs, never another release instead); the next time the list opens, those cards state their languages and start at once. Other profiles can turn it on with `STREMIO_MEASURE_ON_OPEN=true` (`STREMIO_KIDS_MEASURE_ON_OPEN=false` turns it off for kids). Kids cards whose spoken language is still unknown now say "Ukendt sprog" instead of nothing.

### Fixed

- **Cover art no longer counts as the picture.** A 4K PNG poster stored as a video stream in a 1080p file made media inspection report 4K, so the 4K edition check could keep such a file, and an audio file with a cover image passed as video. Attached pictures are now ignored (Motion JPEG video still counts), and ffprobe also reports the `comment`, `visual_impaired` and `attached_pic` dispositions.
- **A stated resolution wins over the release name on stream cards**, so a "2160p" upload whose file is 1080p shows 1080p.

## [0.1.0-beta.54] - 2026-12-09

### Added

- **Afspilning: "Hvem har set hvad".** The person tiles became one card per person with what they watched in the chosen period, newest first: each title once, series with their episodes ("6 afsnit · S1 E1–6 · stoppet i S1 E6 ved 3 %"), films as "Set færdig" or "Stoppet ved 37 %", and what they watch right now marked "Ser nu". The period (24 t, 7 dage, 30 dage) now sits at the top of the page, applies to the whole page and starts at 7 dage. History rows without a known title say "Ukendt titel".

### Changed

- **"Nye" film rows start with what just became watchable at home.** "Nye danske film", "Nye børnefilm" and the kids profile's "Nye" film rows were sorted by year and popularity, so a film that had just reached the Danish shops (Dobbeltfejl) stayed behind more popular ones and films still only in cinemas sat among them. They now use the new `available_desc` sort: TMDB's watch providers (JustWatch data, already part of the nightly details request, no indexer queries) say whether a film can be streamed, rented or bought in Denmark, and the nightly refresh remembers in `availability.json` the night each new film first appeared. Newest week first, the best known film first within a week, cinema-only films last; pre-orders, TV reruns and re-releases of old films do not count. The teen row also counts the American home release. "Nye børnefilm" leaves out titles under an hour (TV specials such as Family Guy and Simpsons shorts).
- **Renaming a person moves their earlier playback to the new name**, so one person keeps one history instead of being split between the old and the new name.

## [0.1.0-beta.53] - 2026-12-07

### Added

- **"Nyt på …" rows for the Danish streaming services.** New MDBList lists of the films and series (new series and new seasons) recently added to Netflix, HBO Max, Disney+, Viaplay, TV 2 Play and DRTV in Denmark feed "Nyt på …" rows in Streaming og kanaler and switch on the planned rows in Engelske film, Engelske serier and Danske serier (TV 2 Play, DRTV). Services without new Danish series keep their Danske serier row off.
- **omgwtfnzbs stream cards learn audio and subtitle languages from the NFO.** omgwtfnzbs search answers name only one language and never mention their NFO, yet its `getnfo` lists every audio and subtitle track. For the first matching release per open, Media Manager now fetches that NFO in the background (at most one request per release per day, four at a time), so the provider's answer is never late; the next open shows "Danske undertekster" or "Tysk og engelsk tale". Release-group NFO lines such as `AUDiO....: German E-AC3 5.1` now count as audio languages.

### Fixed

- **"GERMAN.DL" cards no longer say only "Tysk tale".** German scene names use `DL` (Dual Language) for the named language plus the original; such cards now say "Tysk tale + originalsprog", and `GERMAN.ML` says "Tysk tale (+ flere sprog)". `WEB-DL` is unaffected.

## [0.1.0-beta.52] - 2026-12-07

### Changed

- **Nuvio rows use the owner's MDBList lists where they are better.** Rows that ranked by TMDB rating showed little-known titles with a few votes (a "10.0" documentary at the top of Danske film · Bedst bedømte). They now show curated MDBList lists in list order: Danske film · Bedst bedømte, Danske klassikere · Højest bedømte, Julefilm · Top 100, Danske serier · Mest populære, Engelske film · Populære film lige nu and Nye film, Engelske serier · Populære serier lige nu, Top 250 and Afsluttede serier. The rows the catalog plan kept switched off for lack of such data are on: Kritikerroste, Publikumsfavoritter, Letterboxd top 250, Nyt på streaming, Børnefilm 0–6 år and 7–10 år. New rows: Oscarvindere, Dokumentarfilm, Miniserier, Stand-up, Håndplukkede klassikere, Julefilm · Klassikere and Danske julefilm, Børnefilm · Med dansk tale and Hele familien, Filmserier · Første film i serien.
- **Topfilm and Topserier rows need enough votes.** The English "Bedst bedømte" rows, now the same titles as Topfilm and Top 250, are switched off. Topfilm and Topserier ask TMDB for the most-voted titles and keep those with at least 5,000 IMDb votes (Danish films), 1,000 (Danish classics and series), 25,000 or 100,000 (English), so the top is Jagten, Festen and Matador instead of titles with three votes.
- **Catalog generator:** a row's own `tmdb` parameters win over those derived from its filters, and an `mdblist` row with `"trust_list": true` skips its library's rule (a curated Christmas list keeps Nøddebo præstegård).

### Fixed

- **Kids catalog "Alle A–Å" rows are complete.** The four kids "Alle A–Å" rows (Børnefilm, Danske børnefilm, Børneserier, Danske børneserier) asked TMDB for the first 200 titles by original title, so "Danske børnefilm" stopped at H. Like the adult rows, they now combine their library's other rows with the 1,000 (Danish: 400–600) most-voted titles and sort them A–Å themselves.
- **More Danish films for teens.** "Film for unge · Danske film" no longer asks TMDB only for films rated exactly 11 in Denmark; the section's own age rule (8–13) decides, so films such as Olsen-banden, Gummi T and Vildheks are listed.
- **Cirkeline and Rasmus Klump in the kids catalog.** These unrated Danish films are hand-picked for "Danske børnefilm", Cirkeline also for its film series row. Kids films for the youngest leave out thrillers and the Detective Conan films.

## [0.1.0-beta.51] - 2026-12-07

### Fixed

- **Collection tiles are re-rendered again with shared links off.** `render.sh` (Nuvio collection art) asked the addon with the profile-wide shared token, which answers 404 once shared links are turned off, so the nightly tiles stopped updating. It now uses a personal viewer address of the profile (`ART_VIEWER`, default the profile's first viewer) while shared links are off.

### Changed

- **Nuvio Discover is sorted by library.** The built-in addon lists each library's rows under the library's name as their catalog type, so Nuvio's Discover screen offers the libraries (and WWE, AEW, UFC and Boksning) as Types, each with only its own rows, instead of every row under "Film" or "Serie". Titles keep their movie or series type; home rows are still offered under their media type for the home screen; requests by media type keep working for links saved earlier. Collections point at the new types, so re-sync profiles after updating (addon 3.13.0).

### Added

- **Genre filter in Nuvio Discover.** Rows with at least 15 titles get a genre picker with the genres they have, in Danish (Action, Gyser, Krimi …), for both the main and the kids addon.

## [0.1.0-beta.50] - 2026-12-07

### Fixed

- **Backups in playback-only mode follow updates.** The backup worker is now `media-manager backup-worker` in the API image, started by `deploy/systemd/media-manager-backup-worker.service` from the image the API runs. It exits when an update changes the database schema and is started again from the new image. Before, a separate binary stayed at the old schema after the schema 73 update and no backup was made from 2026-12-06 until it was rebuilt.
- **Nuvio rows keep Nordic, silent and Ghibli films.** The adult catalog's original-language filter also allows Swedish, Norwegian (no, nb, nn) and titles without a language (silent films). Danish libraries and the Studio Ghibli row (`"all_languages": true`) keep every language. `--from-existing` previews rebuild the "Alle A–Å" rows.
- **An open website tab survives an update.** A page file of the old version that no longer exists reloads the page once instead of showing an error.
- **Two screens on one profile.** A finished watch of another title is moved to the history only after 50 seconds without reads, so a second screen of the same household that is buffering is not ended. The next episode of the same show still replaces the previous one at once.

## [0.1.0-beta.49] - 2026-12-07

### Added

- **Playback in the main menu.** Afspilning shows live sessions, searchable history and watch time by person over 24 hours, 7 days or 30 days.
- **Shared-link controls.** Owners can turn shared Stremio and Nuvio addresses on or off and clear finished shared-link sessions. Personal links and their history are preserved.

### Fixed

- **Playback during buffering and episode changes.** Brief read gaps keep the playing state, bandwidth is averaged over 45 seconds, and a switch to another title or episode ends the previous session. Season-pack progress uses the actual episode file size.
- **Stremio and Nuvio skip degraded prepared files.** When AltMount marks a prepared stream file as `degraded` (missing Usenet segments zero-filled during streaming) or `corrupted`, the built-in addon now checks `GET /api/v1/streaming/health`, evicts and blocks the damaged release, and falls back to a healthy copy on initial playback or dead-release fallback instead of serving video corruption. Mid-stream seeks on an already open file are left undisturbed.

### Changed

- **More Usenet stream choices shown per title.** The built-in addon now shows up to 8 Usenet cards per title (up to 4 in 4K and 4 in 1080p, up from 6 total / 3 per tier) so viewers can pick another copy directly if one upload is incomplete.

## [0.1.0-beta.48] - 2026-12-06

### Added

- **Automatic daily backups.** Wherever background tasks run and a backup key exists, Media Manager takes a restore-verified backup every day (03:00 UTC by default, `BACKUP_HOUR`), keeps the newest 7 automatic ones and one from each of the 4 weeks before them, and deletes older automatic backup files. Backups you take yourself are never deleted. The backup page says when it runs and marks automatic backups. `BACKUP_SCHEDULE=off` turns it off.

### Security

- **Other sites cannot act through your browser.** Every request that can change data is refused when the browser marks it as coming from another site (or its Origin differs), and when it carries a form, multipart or text/plain body. Behind Cosmos the browser is signed in by a cookie, so before this a page you visited could send requests that arrived authenticated. The website, Seerr, the built-in addon and scripts are unaffected.

### Fixed

- **Stremio and Nuvio playback works on a new Cosmos install.** The AltMount installed with the app has no key to copy, so stream preparation answered 503. Media Manager now reads that AltMount's key from it (kept in memory only) and turns its stream endpoint on; `ALTMOUNT_API_KEY` is only needed for your own AltMount.
- **Saved secrets work on a plain Docker install.** `compose.yaml` now creates the keys for website secrets (Plex login, connection keys) and backups on the first start in a new `api-state` volume, as the Cosmos app already did. A key you set yourself is still used instead.
- **UI container stops cleanly and sports posters load.** `web/server.mjs` now handles `SIGTERM`/`SIGINT` cleanly (`init: true` in `compose.yaml`), and `img-src` in both the Node and Go CSP allows TheSportsDB artwork shown on the playback dashboard.

### Changed

- **The Cosmos app follows releases, not every commit.** It runs `media-manager-api:stable`, which moves only when a release is published, and before an update changes the database schema it writes a restore-verified copy of the database to the backups folder (`before-upgrade-schema-…mmbackup`, newest three kept). If that copy fails the database is not touched. The NZB cache now has its own volume, so updates no longer empty it.
- **The suggested Seerr webhook address uses a name that resolves**: `media-manager-api-1` in the compose install, the service name in the Cosmos app (`MEDIA_MANAGER_INTERNAL_URL`).
- **Faster, lighter website.** Global search queries the server (`GET /api/v1/media?q=...`) instead of downloading the whole catalogue in the browser; pages are code-split with `React.lazy`; playback polling slows down when nobody is watching and pauses in background tabs; the mobile navigation drawer is an accessible modal dialog with a focus trap; and OpenAPI TypeScript types (`web/src/api/schema.d.ts`) are generated and checked in CI.
- **Operational hygiene.** `DB_MAX_CONNS` (or `pool_max_conns` in `DATABASE_URL`) configures the PostgreSQL pool size, Stremio no longer relies on a package-global `inProcess` variable, `Dockerfile` pins `node:24-alpine` by digest, and Dependabot checks weekly updates.

## [0.1.0-beta.47] - 2026-12-06

### Fixed

- **One watch, one row on the playback dashboard.** When a player opens a second stream for the same title (a new source, or Nuvio's two connections), the live view shows one card for that person, address and title or episode (state playing if any stream plays, bandwidth summed), and history merges streams of the same watch less than three hours apart instead of listing them twice.

## [0.1.0-beta.46] - 2026-12-05

### Changed

- **A calmer Nuvio home.** Collection tiles with rendered art no longer repeat their name under the tile (`hideTitle`), self-explanatory home rows drop the library prefix ("Nye danske film" instead of "Danske film · Nye danske film", new per-row `"prefix": false`), and the adult tiles have a calmer dark-green design with a thin green rim and an unclipped poster fan.
- **Newest-first rows order by popularity within a year** (`year_desc`) instead of A–Z, in both the addon and the snapshot generator.

## [0.1.0-beta.45] - 2026-12-05

### Added

- **The addon prepares releases in advance.** When a stream list has nothing that can start at once, its top card is prepared while the viewer reads the list (once per title per 30 minutes, at most 30 a day). When an episode has played about two thirds of the way, the next aired episode's release in the same binge group is prepared, so the next episode and the player's autoplay start at once (at most 40 a day; season packs need nothing). One speculative preparation at a time; nothing is recorded as watched.
- **Danish title pages.** Title pages show TMDB's Danish title, plot and genres on every profile (Nordic originals keep their original name); the lookup runs in parallel with Cinemeta and TVDB under its own cache, so English search names stay English.

### Changed

- **A short stream list.** One **▶ Afspil** card (was ★ Anbefalet) and at most five alternatives; every other release stays registered behind them as an automatic fallback. ▶ Afspil prefers Danish speech or subtitles over a higher resolution (at 720p or better), and within a resolution Danish evidence comes first. Cards show the file size. A fight night keeps a card for each part.
- **Faster stream lists.** A list is answered after 2.5 s with the indexers that replied (up to 4.5 s while no Danish release has arrived or OldBoys is on its first page); slower indexers finish in the background and are included on the next open. Season searches are kept two hours and OldBoys title searches 30 minutes for binges.

### Fixed

- **A dead release moves on by itself.** Missing articles or an NZB the indexer refused now try the next release of the same movie or episode in list order (never weaker Danish evidence, never another fight-night part), still one extra attempt.
- **Season packs.** Packs named with episode ranges or complete-season words no longer replay episode 1 for episode 2; a pack's episode lookup skips sample/trailer/extras files and picks the largest match; a saved pack's card keeps its Danish facts and is not shown twice; AltMount answers with a sample next to the main video no longer fail.
- **Stale and forgotten choices.** A prepared file AltMount removed is prepared again instead of failing for a day; the remembered choices forget their oldest quarter at the cap instead of all of them. Viewer-facing preparation errors are in Danish.

## [0.1.0-beta.44] - 2026-12-05

### Fixed

- **Web UI reliability, `web/server.mjs` parity, and CI/Cosmos hardening.** Prevented `Dialog` native Escape dismissal from desynchronizing React state (`web/src/components/ui.tsx`); replaced `window.prompt`/`window.confirm` in Stremio viewer management with proper dialogs; switched `GlobalSearch`, `AddPage`, `CalendarPage`, and `TitlePage` to `useNavigate()` and proper query invalidation/refetching; clamped poster progress percentages and guarded NaN/invalid-date/zero-byte displays across overview, playback, and title screens; stopped `SystemBackupPage` from starting new restore checks while one is running; aligned `web/server.mjs` with the Go web handler (`index.html` fallback for SPA routes, 504 on upstream timeout, `no-store` for `index.html`, and hop-by-hop header stripping); fixed `publish-images.sh` multi-arch manifest digest parsing, `container-smoke.py` error handling, `setup-cosmos.sh` empty-directory quoting, and `cosmos-compose.json` memory limits.
- **Core pipeline safety, S03/S04/S16/S18 hardening, and graceful shutdown.** Detached adoption rollback from canceled handler contexts and checked rollback/load errors so interrupted adoptions still roll back cleanly (S16); added `internal/recycle` S03 target/fingerprint tests and closed the open S03 gap in `docs/invariants.md`; applied duration, 4K edition, required-resolution, and unresponsive-attempt gates to retained-movie reinspection (S04); checked media existence and protected `adopted_files` before cancelling open workflows on recycle; disabled HTTP redirects on `PlexDiscovery` so `X-Plex-Token` cannot leak cross-host (S18); bounded `altmount.Enumerate` directory depth and skipped symlinks; paginated Plex `SectionTitles` and `ItemsWithoutAudioLanguage` and reused already-fetched Plex items in `audioUpgradeSweep`; completed Seerr status sync cleanly when all linked requests are deleted or declined; drained background workers before closing the database pool with detached final outbox acks, logged periodic maintenance failures, and wired TMDB/Plex metadata fallback for unmanaged AltMount repairs.
- **Database concurrency, SQL performance, codec parsing, and OpenAPI/MCP guards.** Eliminated nested open `pgxpool` cursors and N+1 queries in `ListMedia` and `ListCollections` using batched `ANY($1::uuid[])` reads; moved `PersistSearch` indexer reliability and Danish release-group reads outside the `Serializable` write transaction to avoid relation-level SSI locks on `altmount_jobs`; fixed `workflows` → `altmount_jobs` lock ordering in `BeginAltMountSubmission`; added targeted indexes in schema 73 (`altmount_jobs`, `outbox_events`, `audit_events`, `workflow_transitions`, `release_candidates`, `search_runs`, `search_run_indexers`), native UUID predicate pushdown in `managedFilesPage`, and per-branch `LIMIT` in `ListActivity`; inferred dotted `H.264`/`H.265` and word-bounded `AV1` codecs in `InferTitleFacts`; documented non-JSON content types in OpenAPI (`application/x-nzb`, `text/plain`, `text/csv`) so the MCP server blocks binary/non-JSON responses, and accepted chunked empty POST bodies in `POST /api/v1/workflows/{id}/search`.
- **Stremio/Nuvio addon and viewer streaming reliability.** Fixed `openPrepared` running `EvalSymlinks` before `openWhenVisible` (which made the 5-second AltMount FUSE propagation retry dead code and blocked healthy releases for two hours); stopped indexing season packs in `preparedTitles` (preventing wrong-episode fallback) and evicted stale entries after AltMount cleanup instead of returning permanent 503s; ranked all provider results in `BrowseService` before capping at 300 choices so slower indexers (such as OldBoys) are not silently dropped; fixed `streamsCache` slice append race and context-cancellation cache poisoning; preserved `tmdb:` IDs in the kids `uden-unge` filter; saved viewer changes to disk before mutating in-memory auth state and rejected path-like viewer names; made `StreamPreparer.Prepare` honor client cancellation and defaulted write deadlines; fixed concurrent fallback joining, boxing availability head-of-line stalling, bounded `UsenetStateDir`/health/meta retention, and playback dashboard EOF-probe/error-status accuracy plus history flush on shutdown.

### Changed

- **Cleanup, part 3: layer boundaries and `publication.go` split.** Cleared every remaining entry in `internal/architecture/allowlist.go` (12 import crossings and the last oversized file). Split `internal/postgres/publication.go` (1,152 lines) into `publication.go`, `plex_scan.go` and `displaced_links.go`; moved pure release sanitization into `internal/releases`, indexer contracts/capabilities/OldBoys defaults into `internal/indexers`, storage input structs into `internal/postgres`, and Seerr/AltMount transport facades into `internal/intake` and `internal/acquisition`. No behaviour change.
- **Cleanup, part 2: startup split by purpose.** `cmd/media-manager/main.go` (800 lines, one 500-line function) now only picks the command; `serve.go` starts the server from `settings.go` (environment, secret files, generated keys), `seerr_setup.go`, `metadata.go`, `backup.go` and `background.go` (outbox handlers, worker lanes, feed watcher and periodic jobs). The periodic jobs that ran once at start and again on their timers share two functions instead of two copies. No behaviour change.
- **Cleanup, part 1.** Removed code nothing used: the addon's old availability preflight, the indexer scheduler's unused operation-scoped results, single-stream feed-interval wrappers, an unused codec helper, and unused frontend exports. API handlers read the `{id}` path value through one helper (`pathUUID`, 64 places), so every invalid id answers the same way; the Seerr routing routes now answer `invalid_id` instead of `invalid_request` for a bad integration id. Three identical workflow-action handlers share one helper, and two duplicate website-secret readers became one. The built-in addon logs through Media Manager's structured logger (`component=stremio`), with failures as warnings.

## [0.1.0-beta.43] - 2026-12-05

### Added

- **A live playback dashboard (System → Afspilning).** Every stream watched through the built-in Stremio/Nuvio addon shows live (refreshed every two seconds): poster, title and episode, who watches, quality, source, progress (as time when the running time is known), playing or paused, bandwidth, player and address, plus the last 30 days of playback per person and a "ser lige nu" card on the overview (`GET /api/v1/system/playback`). The addon counts the bytes of each video answer; a stream nobody reads for ten minutes moves to the history (`playback-history.json`, 90 days).
- **Own addresses per person.** Indstillinger → Stremio og Nuvio → Personer gives a person an own install address for the adult or kids profile (`/api/v1/settings/stremio/viewers`). It opens the same profile, every address the addon hands back carries the person's token, so playback is shown under their name; renaming keeps the address, and removing the person stops it at once.

## [0.1.0-beta.42] - 2026-12-04

### Added

- **Stremio and Nuvio in one tick from the Cosmos market.** The install form has **Stremio and Nuvio addon** (on by default): Cosmos creates the address `stremio-<app name>.<domain>` without login (route prefix `stremio-`, no injected owner token), and Media Manager creates and keeps the addon's secret token itself (`STREMIO_ENABLED=true` without `STREMIO_ADDON_TOKEN`; kept in the addon data volume, mode 0600). The public address is written the way Cosmos writes route hosts, so it matches the route.
- **Indstillinger → Stremio og Nuvio** shows the install address with copy and "Åbn i Stremio" buttons and the configure page (`GET /api/v1/settings/stremio`, owner only).

### Fixed

- **A broken addon setting no longer stops Media Manager.** The addon logs why it could not start and the settings page shows it, while Media Manager keeps running. A missing curated catalog file is no longer logged every 30 seconds.

## [0.1.0-beta.41] - 2026-12-04

### Added

- **The Stremio and Nuvio addon is built into Media Manager.** The addon that ran as a separate service (catalogs, Usenet releases for any title, playback from AltMount, requests, kids and teen profiles, curated catalogs, sports events, collection tiles) is now `internal/stremio` and runs inside the Media Manager process on its own listener (port 7000, no write timeout for playback) when `STREMIO_ADDON_TOKEN` is set. Its calls to Media Manager's API are answered in-process by the API handler (`handlerTransport`), so they need no socket, no second container and no token in another service. Settings carry the `STREMIO_` prefix (`.env.stremio`, read by Compose when present); its state, catalog settings and snapshots live in one data folder (`STREMIO_DATA_HOST_PATH`, mounted at `/var/lib/media-manager/stremio`). The addon reuses Media Manager's TMDB and TVDB keys. The catalog snapshot generator, nightly refresh and tile renderer are in `deploy/stremio/scripts`. An architecture rule keeps the addon an API client.
- **The addon answers catalogs without waiting for the library.** The library index (thousands of titles, about three seconds to read) is read once at start and then refreshed in the background when it is older than five minutes, while requests get the current index at once. The adult and kids profiles share one index.

## [0.1.0-beta.40] - 2026-12-04

### Added

- **Title search works through Plex without TMDB or Seerr.** With no Seerr and no TMDB token, searching for, adding and listing the seasons of movies and series use Plex's metadata service with the default Plex connection's token. A Plex title is used only when Plex names its TMDB id, and a title looked up by TMDB id only when Plex lists that exact id, so catalogue identities stay TMDB-keyed. Titles are asked for in English like the TMDB and Seerr sources, without the year Plex adds to tell same-named titles apart; the original title is kept, the original language is not known. Kom i gang marks title search as done through Plex, and TMDB becomes optional.

### Changed

- **The Cosmos install form no longer asks for a TMDB token.** It can be added on the website later for richer metadata.

## [0.1.0-beta.39] - 2026-12-04

### Changed

- **The Cosmos market install asks for one address and one folder.** Media Manager's website and API now run as one service (`WEB_ROOT` makes the API serve the built website, with the same files, client-route fallback and security headers as the UI image), so Cosmos creates one route instead of three and shows one address field. The form asks for one folder for movies, TV shows and backups instead of five; the owner token is generated without a field, and the AltMount choice moved under Advanced. The install creates three services instead of four. The separate UI image and the three-route setup keep working for existing installs and the Compose deployment.
- **Kom i gang lists the news-server login and fewer steps.** A new step shows whether AltMount has an enabled Usenet server with a password (read from AltMount, cached for a minute and refreshed after a change). The four library and profile steps show as one, which **Brug anbefalet opsætning** completes. Connections that were never tested, such as the AltMount installed with Media Manager, are tested once when the page opens.

### Fixed

- **A new AltMount's empty drive no longer shows as unavailable.** An empty AltMount root counts as attached when it is itself a FUSE filesystem, so a fresh install does not warn "AltMount er utilgængeligt" before its first download. A detached mount point still counts as unavailable.

## [0.1.0-beta.38] - 2026-12-03

### Added

- **Viewer stream lists find wrestling, UFC and boxing.** Uploads of sports events are filed as TV/Sport without an IMDb id and named differently from IMDb and TMDB, so the stream list found few or none:
  - WWE, AEW, NXT and other event titles are searched by name in the TV categories, in the same single request; pre- and post-shows, kickoffs, Zero Hour, Buy-In, countdowns, UFC Embedded vlogs, press conferences, weigh-ins and media days are left out, while a full show "with Zero Hour" stays.
  - Weekly wrestling shows (Raw, SmackDown) are searched by their US air date. The stream search accepts the episode's broadcast time as `aired_at`.
  - UFC cards are searched by number (UFC.334, its prelims and early prelims), Fight Nights and the 2025 "UFC on ESPN/ABC" cards by both fighters' surnames (accents folded, Jr. and rematch numbers skipped), and named cards such as UFC Freedom 250 by their name without a year.
  - A sports event without an IMDb or TMDB title can be asked for by `event_id` (for example `ufc:2026-11-21`). Boxing fights (`boxing:<date>`, title "A vs. B") are searched by both fighters in the TV and movie categories and matched when an upload names both fighters around "vs" with a date within a day of the fight, or its year, or neither; TV episodes are skipped.
  - An event asked for by `event_id` rejects uploads dated more than a day from it, so each of WWE's several Saturday Night's Main Events a year gets only its own uploads.
- **Viewer NZB grabs can be reused across choices and restarts.** A private, validated memory/disk cache retains successful payloads for seven days with bounded storage. Current provider configuration and OldBoys snapshot checks apply before and after cache reads; failures are not cached and no preloading is scheduled.
- **Playback clients can sample their selected file through AltMount.** The player-scoped probe reads at most three 512-byte ranges with a four-second deadline, bounded concurrency and a short cache. It starts no acquisition and returns no AltMount credential. A successful sample describes those ranges only.

### Fixed

- **OldBoys playback results keep movie versions separate.** Movies now pass the normal identity and release-year checks, so a 2003 film cannot appear under a same-named 2026 film. Previously saved OldBoys movie choices are checked again before any NZB grab.
- **OldBoys playback searches use the saved original title.** A translated Nuvio catalog title no longer hides releases uploaded under the original name. Search results still require the same title/identity and episode checks; paging invalidates cached lists for the same identity across translated names.
- **Ready queue work no longer waits for an idle poll after every event.** The worker continues immediately after acknowledging an event, including a paced deferral, and waits only when its lane is empty or a store operation fails. Events still run one at a time with the same lifecycle priority, alternating search/discovery order, leases, provider pacing and budgets.
- **Invalid output filename encoding no longer retries a database error forever.** A completed AltMount output whose exact paths cannot be represented in UTF-8 fails inspection through the guarded release-failure path. Its files remain untouched, and valid Unicode names are preserved exactly.

## [0.1.0-beta.37] - 2026-11-16

### Fixed

- **Partial indexer quota answers keep earlier counters.** Query and download counters and ceilings now retain their own observation times; missing fields cannot erase a known exhausted quota or keep an old counter alive indefinitely (schema 72).
- **Recovery probes stay an hour apart.** Their last actual reservation is stored under the request-budget lock, including across concurrent callers, restarts and the upgrade. Unused hours cannot accumulate a burst of probes.
- **A verified file lost just before publication can recover.** The missing-file sweep also monitors the current verified import before library links exist. After the existing repeated-missing and healthy-mount checks, the exact failed release is rejected through the normal guarded recovery path.
- **Concurrent Usenet changes preserve the last active server.** Changes are serialized per AltMount connection across API instances, so simultaneous disables or deletions cannot both pass the check.
- **An off-site backup cannot succeed by following a redirect to a login page.** S3 and WebDAV requests refuse redirects, including when supplied a custom HTTP client.
- **Queue timings exclude pre-upgrade events.** Measured completions must have been created after schema 71 was applied. The API and queue page show the measurement start and the number of older unfinished events separately; the page now shows median and p90 for each part of the wait.
- **Kilder shows the quota actually enforced.** Effective limits, estimated use, remaining requests and quota deferrals use the reservation decision. Local reservations and the provider's timestamped counters stay visible separately; editing still changes the configured budgets.
- **Henter nu can page through every active workflow.** One combined `state=acquiring` API filter replaces the nine independently truncated lists and keeps a shared deterministic order across pages.

## [0.1.0-beta.36] - 2026-11-16

### Changed

- **abNZB's newest uploads are read as a movie and a series request.** abNZB leaves the subtitle list and the NFO flag out of its general search answer and includes them in its movie and series answers (measured on the same uploads). Its newest uploads are therefore read with `t=movie` and `t=tvsearch` instead of one `t=search`. Each request keeps its own progress, remembered uploads and gap count (new table `indexer_feed_stream_state`); both use the indexer's one pacing lane and the same tenth of its query allowance, so each is read at most half as often as the one request was where the allowance sets the pace. On the first read each request goes on from the uploads the single request saw last. Every other indexer is read as before. Nothing is selected from the list, as before: a match still only brings the title's own search forward.
- **The usage counters an indexer states are used to be more careful, never less.** Some indexers state in every answer how many queries and downloads they have counted and what their maximum is (`newznab:apilimits`). Media Manager now keeps the newest such reading per indexer (new table `indexer_provider_limits`) and applies it when it reserves a request: the indexer's maximum replaces the configured limit only when lower, its count replaces Media Manager's own only when higher, and requests reserved after the reading are added to it. A reading that shows the allowance used up blocks requests until a newer reading shows room; when none can arrive, one request an hour is let through as a probe, no earlier than an hour after the reading. A reading is dropped only when a whole limit window old. Own reservations, pacing and cooldowns apply unchanged.

### Added

- **The queue says where the time goes.** Every background event now records when it first became due, how long it then waited for a worker, how long workers held it and how many attempts it took (schema 71, new columns on `outbox_events`). `GET /api/v1/system/queue` gains `timings_last_24h`: per event type the median and 90th percentile of the scheduled wait, the wait in the queue, the work and the delay before retries. An attempt whose worker never reported back counts as waiting, not as work. Only events created after the upgrade are measured.

## [0.1.0-beta.35] - 2026-11-14

### Changed

- **A green look.** The dark theme now has dark green surfaces with a faint green glow behind the pages, and links, highlights and the selected menu item are green instead of amber (light and dark). Text keeps at least the same contrast; the logo, buttons and status colours are unchanged.

## [0.1.0-beta.34] - 2026-11-14

### Added

- **Kassér udgivelsen og søg igen.** When Plex never confirmed a published release (attention `plex_timeout` or `publication_failed`), the owner can reject it: its unconfirmed library links are removed, the exact release and package are excluded, and the workflow tries the round's next release. `POST /api/v1/workflows/{id}/reject-published-release`, offered as `reject_published_release` in `available_actions` (never as a bulk action), audited as `workflow.published_release_rejected`.

### Fixed

- **A release that breaks before Plex confirms it no longer leaves the title stuck.** When AltMount reports the published file corrupted, or the missing-file check finds it gone, while the workflow waits on a timed-out Plex confirmation or a failed publication, the release is now rejected automatically (failure code `broken_before_plex`) and another release is searched. Before, only confirmed files were repaired, so these titles waited on a Plex confirmation that could never come.

## [0.1.0-beta.33] - 2026-11-14

### Changed

- **Media Manager looks tidy in Cosmos.** With the Docker Compose install, Cosmos' ServApps page now shows the Media Manager stack with the web UI as its card and Media Manager's icon (it picked the database and a grey icon before). The icon's white corners are now transparent, so it sits cleanly on Cosmos' dark homepage.

## [0.1.0-beta.32] - 2026-11-14

### Changed

- **The Cosmos install form is shorter and plainer.** It opens with what Media Manager does and needs, then the two choices (AltMount included; Also install Plex), four folders and the optional TMDB token; user and group ID, the Docker network (created when missing, not required to exist), the extra-libraries folder and the owner token are grouped under Advanced. After the install, Cosmos shows the four steps to get started, a note for an installed Plex or an own AltMount, and the key warning. The market listing text says what you need, what gets installed and how to start.

## [0.1.0-beta.31] - 2026-11-13

### Added

- **Skift til Media Managers AltMount.** System → AltMount shows which AltMount runs (`version`, `build`: `media_manager`, `standard` or `unknown`, and `can_switch` in `GET /api/v1/system/altmount`). For a normal AltMount no newer than 0.4.0 in Cosmos, the owner pastes a Cosmos API token (used once, never stored), sees the change and confirms: Cosmos recreates AltMount from `ghcr.io/media-manager52/altmount:mm-stable` with every folder, volume (also volumes the image created, by name), setting and limit unchanged, and Media Manager's build copies AltMount's database and settings before its first start. When it does not answer as Media Manager's build within two minutes, the old image is put back. A newer AltMount, or one without a release version, is refused. `POST /api/v1/system/altmount/switch`, audited as `altmount.image_switched`.

### Fixed

- **Media Manager now logs out of AltMount.** It called `/api/auth/logout`, which AltMount does not have (its route is `/api/user/logout`), so AltMount kept every session until it expired.
- **"Ret Plex" answers the page even when Plex takes long to restart.** The request could outlast the server's 60-second write limit, so the page got no answer although Plex was fixed.

## [0.1.0-beta.30] - 2026-11-13

### Added

- **The Cosmos install can add Plex too.** **Install Plex too** (off by default, for people without a Plex server) adds `<name>-plex` (`lscr.io/linuxserver/plex`, port 32400, optional claim code from plex.tv/claim) that sees AltMount's files at `/mnt` with `rslave` and Media Manager's library folders at Media Manager's own paths, read-only.
- **Brug anbefalet opsætning creates a missing Plex library.** When Plex has no ordinary movie or TV library but sees Media Manager's library folder at the same path (proven with a marker folder, as before), it proposes and then creates the Plex library (Film, Serier; Danish) with that folder and the default library root for it (`creates_plex_library` in the step).

### Fixed

- **Folders Cosmos creates for the install belong to the media user.** Cosmos creates a missing bind folder as root (mode 750) unless the service names a user, so with a service created before the API, Media Manager could not write its library folders. AltMount and Plex now name the media user (`UID`/`GID`).

## [0.1.0-beta.29] - 2026-11-13

### Added

- **"Ret Plex": Media Manager gives Plex the folders it needs, through Cosmos.** On Kom i gang (when Plex cannot see AltMount's files or Media Manager's library folders, or has no movie or TV library) and on System → Status (when Plex has lost AltMount's drive), **Lad Media Manager rette Plex** takes a Cosmos API token for one request, never stored, logged or audited. It shows what will change, then has Cosmos recreate Plex with the folder holding AltMount's drive (`rslave`, so Plex keeps the drive when AltMount restarts) and Media Manager's library folders, read-only; every other folder, volume, setting and limit of Plex stays as it was, and Cosmos restores Plex if the new one cannot start. The library folders are then added to Plex's first ordinary movie and TV library, or Danish libraries are created. Plex's container is found by the Plex connection's address, or chosen by the owner when several look like Plex. `POST /api/v1/setup/plex-access`, audited as `plex.access_fixed`.

### Changed

- **Brug anbefalet opsætning tries every standard folder of a Plex library.** Plex lists a library's folders alphabetically, so the folder Media Manager can write is no longer required to be the first.

## [0.1.0-beta.28] - 2026-11-13

### Fixed

- **System → AltMount no longer says AltMount did not answer about playback when nothing is playing.** AltMount answers an empty list of streams with `data: null`; Media Manager now reads that as "nothing plays" instead of an error.
- **The AltMount installed with Media Manager now mounts its drive on a fresh Cosmos install.** Cosmos creates the folder for AltMount's files as root with mode 750, which AltMount and Media Manager could not enter. AltMount ([Media-manager52/altmount](https://github.com/Media-manager52/altmount) `mm-v0.4.0-mm.2`, also `mm-stable`) now hands that folder to its own user when it cannot enter it. Existing installs get it with the next AltMount image update.

## [0.1.0-beta.27] - 2026-11-13

### Added

- **AltMount's status in Media Manager.** The new page System → AltMount shows AltMount's drive, how much it fetched in the last day, each Usenet server in the order AltMount uses it (connections, errors, missing articles, quota used and when it resets) and what is being played from the drive now, named by title when Media Manager made the download. The viewer's address and player are not shown. AltMount's own website is no longer needed for this. The page reads `GET /api/v1/system/altmount` and changes nothing.
- **A warning when Plex cannot see AltMount's files.** Media Manager compares the top folders of AltMount's drive with what each Plex server lists at the path its library folders name for AltMount, at most every two minutes and once more before it warns. When Plex has lost the drive, typically after an AltMount restart with Plex's folder added without `rslave`, the overview and System → Status say so and how to fix it (`plex_altmount` in `GET /api/v1/system/health`).

## [0.1.0-beta.26] - 2026-11-13

### Added

- **AltMount is installed together with Media Manager.** The Cosmos install has a new choice, **Install AltMount together with Media Manager** (on by default). It adds the service `<name>-altmount` from [Media-manager52/altmount](https://github.com/Media-manager52/altmount) (upstream AltMount plus Media Manager's fixes, MIT licensed), with settings written on its first start: no login on Media Manager's private network, a read-only drive in the folder chosen for AltMount's files. On its first start Media Manager adds it as the default AltMount connection (`BUNDLED_ALTMOUNT_URL`), unless an AltMount connection already exists; the addition is audited as `integration.bundled_altmount_added`. A new install then only needs the news-server login under Indstillinger → Usenet-servere. Turn the choice off to keep using your own AltMount as before.

## [0.1.0-beta.25] - 2026-11-13

### Added

- **Usenet servers can be managed from Media Manager.** The new page Indstillinger → Usenet-servere lists AltMount's news servers in the order they are tried and adds, changes, reorders, turns off and removes them; **Test login** has AltMount try a login before it is saved. The servers and their passwords stay in AltMount: Media Manager uses its existing AltMount login, passes a typed password straight through and never stores, logs, audits or returns it (an empty password field keeps the stored one). The only enabled server cannot be turned off or deleted. Changes are audited as `usenet_server.*` without the password.

## [0.1.0-beta.24] - 2026-11-13

### Changed

- **Untouched Blu-ray and DVD discs are skipped when searching.** A whole disc (BDMV/VIDEO_TS folders, DVD5/DVD9, ISO, "COMPLETE BLURAY", or "Blu-ray" with a disc codec and no x264/x265/REMUX) never holds one playable file, so every such download failed afterwards. They are now rejected before download, with the reason shown on the candidate. Encodes and remuxes of the same discs are not affected.

### Fixed

- **The work list no longer times out.** After the database connection had run the workflow list a few times, PostgreSQL switched to a generic query plan that cannot skip the list's optional filters; the list then took about a minute, ran into the server's 60-second write limit and came back empty. Media Manager now asks PostgreSQL to plan each query for its actual values (a few milliseconds of planning), unless the database URL sets `plan_cache_mode` itself.
- **A movie download with no video file now says so.** A release that held only subtitles, a sample or Blu-ray/DVD disc streams was reported as "several large video files" (`movie_primary_ambiguous`). It is now recorded as "no playable video file" (`no_playable_media`), with a Danish explanation, and is no longer sent through the retained-movie path meant for releases with several features.

## [0.1.0-beta.23] - 2026-11-13

### Changed

- **The internal work queue no longer grows forever.** Every finished task (searches, rescans, status changes, AltMount and Seerr checks) stayed in the queue table for good. Once an hour, finished tasks of those five kinds that are over a week old and have been replaced by a newer task for the same item are now removed, a few thousand at a time. The newest task for each item is always kept, because Media Manager uses it to avoid doing the same work twice; all other kinds of tasks are kept as before.

### Fixed

- **A backup interrupted by a restart no longer blocks every later attempt.** The restore check uses a test database named after the backup. A restart during that check left the database behind, so each retry made the whole backup again and then failed with "verification database creation failed". A new attempt now removes that leftover test database first, and removes temporary backup files older than 3 hours (including a decrypted copy of the database) that a killed attempt left behind.

### Removed

- **Code the program never runs is gone.** About twenty functions and one file that only tests still called were removed: old Newznab search and download shortcuts, an unused season-pack job state machine, unused naming, link and AltMount session helpers, two leftover commissioning helpers and an unused web helper. Their tests now exercise the functions Media Manager actually uses, so the same safety checks (download redirects, link containment, NZB validation, pack coverage) still run. The season workflow name is now built in one place. No behaviour changes.
- **Search capability profiles are removed (schema 70).** Only the removed commissioning v2 could activate a profile, so every search already used the dialect the normal commission check stored. The search planner, the profile store code and about 1,000 lines of profile validation are gone, and migration 0070 drops the profile and operation status tables (they held only empty drafts) and refuses to run if a profile was ever activated. Searches send the same requests as before, each indexer in a search makes one database read less, and searches waiting for a retry keep their stored intent.
- **Two dated status logs are gone.** `docs/status/implementation.md` (a feature audit from September) and `docs/status/release.md` (a running log that repeated this changelog) were removed; they remain in the Git history. The changelog and `docs/releases/` are the record of what changed.

## [0.1.0-beta.22] - 2026-11-13

### Removed

- **Stale documentation and unused code are gone.** Old AI session prompts, superseded design proposals, dated status snapshots and a one-time handoff note were removed from `docs/` (they remain in the Git history), and an unused AltMount cancel-and-delete client path was dropped. No behaviour changes.
- **Indexer commissioning v2 is removed (schema 69).** The owner-authorized multi-step commissioning runs were never used: their nine `/commissioning-v2/` routes, the `COMMISSIONING_V2_OWNER_ORIGIN` setting, the run and step tables and the unresolved-attempt gate on indexer pacing are gone. The migration refuses to run if any v2 run or step was ever recorded. Adding an indexer still uses the normal commission check, indexer pacing and quotas are unchanged, and each search no longer makes an extra database read for the gate.

## [0.1.0-beta.21] - 2026-11-12

### Security

- **A connection can no longer use one of the server's own secrets.** A connection that named the owner token, the database URL, a backup or encryption key, the Servarr key or the Seerr webhook secret as its secret reference would have that value sent to the connection's address by a connection check. Such references are now refused and never resolved; backups read their key directly.
- **A Prowlarr backup upload no longer returns the indexer API keys it found** (invariant S18).
- **Hiding a credential in a support text is safe with any characters.** A non-ASCII character before a marker such as `api_key=` could keep the start of the secret or crash the error log.

### Fixed

- **A handler that hangs again and again is moved behind healthy work** instead of being picked first every time.
- **Backup downloads are no longer cut off after 60 seconds.**
- **Work that is simply running is no longer shown as "retrying"** on the overview, the queue, the task list and the problem feed.
- **The title page knows each workflow's library folder, profile and allowed actions again.** Flyt, Hent and the other buttons on a title now work from the real workflow instead of guessing.
- **A cancelled duplicate season pack no longer hides the active one** on the title page, and the pack badge shows the same state as the rest of the app.
- **The calendar asks only for the last week and what is coming**, so a long history no longer pushes upcoming episodes out of the list.
- **A required resolution is now checked on the downloaded file, not only on the release name.** A release named 1080p whose picture really measures 720p fails under a profile that requires 1080p, and another release is tried. Preferred resolutions and unknown measurements are unchanged.

## [0.1.0-beta.20] - 2026-11-12

### Fixed

- **Deleting a title also moves its subtitle links to the recycle bin.** A deleted title's Danish `.srt` link stayed in the Plex folder; it now leaves with the video and comes back with it on restore. Restoring an adopted file also removes the replacement's subtitle links.
- **Archive and move wait until Plex has confirmed a title.** A link already in the library but not yet confirmed by Plex was left behind by archive and by a move. Both are now refused until Plex confirms (Slet still recycles such a link).
- **A move to a library of the wrong kind is refused at once** instead of leaving an unfinished move that blocked every later move of the title. A move also waits for an AltMount submission whose outcome is still unknown.
- **The import scan never offers files in the recycle bin**, and a second video in the same folder is no longer treated as a companion of the first.
- **An indexer whose API key was saved on the website can be commissioned** (schema 68); its endpoint fingerprint was empty before.
- **Recommended setup never makes a 4K-only Plex folder the standard default library.**
- **A Seerr series request that names no seasons asks the owner** instead of being shown as already available.
- **IMDb CSV files saved with a byte order mark import normally.**

## [0.1.0-beta.19] - 2026-11-12

### Fixed

- **A commentary or audio-description track no longer counts as the film's language.** A Danish subtitle titled "Commentary", a Danish commentary audio track or a `Movie.da.commentary.srt` sidecar satisfied a required Danish subtitle or Danish audio. Tracks and sidecars marked as commentary, audio description or synstolkning are now ignored as language evidence.
- **A quality profile whose policy is `null` is refused** with a normal validation error instead of crashing the request.

## [0.1.0-beta.18] - 2026-11-12

### Fixed

- **A subtitle for a sample or trailer no longer counts as the film's subtitle.** A file such as `Movie.sample.da.srt` next to `Movie.mkv` satisfied a required Danish subtitle and was published as the film's subtitle. Subtitles that name themselves a sample, trailer, extra or bonus are now ignored.
- **Deleting a title also recycles a link whose Plex confirmation never finished.** After a Plex confirmation timed out and the workflow was cancelled, deleting the title archived it as unpublished and left its link in the library. Such a link is now moved to the recycle folder like any published link.

## [0.1.0-beta.17] - 2026-11-12

### Fixed

- **A cancelled title stays cancelled.** If the owner cancelled a title while its download was still being checked, and the check then failed, the title was put back to waiting and searched again. A failure recorded after cancellation is now ignored.
- **Reviving old archive rejections no longer leaves a gap in the round's download slots.** The remaining downloads are renumbered, so the next download in that round gets a free slot instead of failing after its NZB was already fetched, again on every retry.

## [0.1.0-beta.16] - 2026-11-12

### Fixed

- **A repair no longer rides on a download for another library.** When a broken or audio-less file was repaired while the same film or episode was already being downloaded for a different library (or, for a missing-audio upgrade, with a profile that does not require that audio), the repair joined that download. Its confirmation could then remove the old file's link from its own library, for example a children's library, with the replacement placed elsewhere. Such a repair now waits until that download has finished and then opens its own.
- **A film whose title says "Samples" can be published.** Verification and publication now use the same sample rule, so a verified release of a film like *Free Samples* is no longer stuck as "not exactly one playable file".

## [0.1.0-beta.15] - 2026-11-12

### Fixed

- **A malformed number from MDBList is no longer read as an id or year.** A TVDB id such as `770001wrong` or a year such as `2024.5` became `770001` and `2024`, which could make a list title look like an unrelated series that is already in the library. Anything but a whole positive number is now ignored.

### Tests

- Fourteen new automated tests (written with OpenAI Codex, reviewed before merging) for list intake failures, AltMount upload retries and uncertain answers, indexer pacing after cancellations and budget errors, Plex identities used for confirmation, and subtitle/language policy checks.

## [0.1.0-beta.14] - 2026-11-12

### Fixed

Ten problems found by an automated code review of search, indexer pacing and downloading:

- **A download that could not reach AltMount no longer fetches the NZB again on every retry.** After AltMount could not be reached, the next attempt checks AltMount first and waits 5 minutes while it is down, so no extra indexer grabs are spent.
- **An indexer's Retry-After is bounded.** A very long wait (for example a year) is capped at the indexer's maximum backoff, and `Retry-After: 0` uses the normal backoff instead of no pause.
- **An indexer that keeps failing no longer makes titles search every 30 minutes for good.** After three quick retries of an incomplete search in a row, the next search follows the normal schedule; a complete search starts the count again.
- **New uploads are not starved by titles waiting for their own retry.** Titles whose unfinished search waits for its short retry no longer take the places of each pass over matched new uploads.
- **A search is only counted as complete when the indexer's stated total agrees.** A later page that repeats earlier results while the total says more remain now counts as incomplete, so a season answer is not shared from it.
- **An episode's next search asks the indexer.** An episode no longer answers its own later searches from the season answer it already used.
- **New uploads without an ID no longer stop the catch-up read early.** Only uploads with an ID decide whether a page reached uploads seen before.
- **Episodes that reuse a season answer keep the facts derived from the title.** The candidate now points at an observation with the facts its own evaluation used (source, episode numbering), as a fresh episode search would.
- **A held release returned again by a search is evaluated once.** It is no longer also re-scored from its stored copy in the same search.
- **HDR is recognised from whole words only.** "HDRip" is no longer taken as HDR, and "DV" between dots is recognised as Dolby Vision.
- **The remaining stored detail texts are cut on whole characters.**

## [0.1.0-beta.13] - 2026-11-12

### Fixed

Ten problems found by an automated code review of the language checks, publication and automatic recovery:

- **A re-check of a kept download applies the full language rules.** Re-checking a download kept for review used only its subtitle requirement, so a release that had failed for missing Danish audio could pass on subtitles alone and be published. It now uses the same policy as the first inspection, Danish audio included.
- **A publication interrupted after its first step finishes.** Preparing and starting a publication each move the workflow on, so a retry after a later step failed was ignored and the title stayed in "verifying" or "publishing" for good. The retry now continues the same publication; every step is safe to repeat.
- **A briefly unreadable AltMount mount or library folder no longer fails a publication.** It is tried again after 5 minutes instead of being marked failed for good.
- **No more endless retries.** Re-checking a kept download that can no longer be inspected (no video track, invalid or zero-filled file) now stops with a clear reason, and a download deleted from AltMount's queue while still queued moves on to the next release instead of being read again forever.
- **Languages other than Danish match their usual track tags.** A profile requiring `en`, `sv` or `no` now matches tracks tagged `eng`, `swe` or `nor` (and the other common three-letter codes).
- **A film with "Samples" in its name is no longer treated as a sample.** Only a folder named Sample(s) or "sample" as a word in the file name marks a sample, so a title like Free Samples can be verified.
- **Two subtitle files with the same language no longer fail a publication.** When a release has, for example, `Movie.da.srt` and `Movie.dan.srt`, one of them is published instead of the whole publication failing on the shared Plex name.
- **Long error texts with æ, ø or å are stored.** Texts were cut to their limit by bytes, which could split a Danish letter so the database refused the write on every retry; they are now cut on whole characters.
- **The owner can still retry Plex confirmation after the automatic retries.** The three automatic retries no longer use up the owner's own three.

## [0.1.0-beta.12] - 2026-11-12

### Changed

- **A list no longer fetches titles that are already in Plex.** Titles in Plex that Media Manager did not know (for example from before it was installed) were added again from a followed MDBList list and fetched a second time. Before a title from a list is added, Media Manager now looks it up in your Plex libraries by its TMDB, IMDb or TVDB id; a title Plex already has is left alone and shown as **Fandtes allerede** with "Ligger allerede i Plex". 4K libraries are not counted, so a title kept only in 4K still gets its ordinary copy. If Plex cannot be read, nothing is added and the list is read again an hour later.

## [0.1.0-beta.11] - 2026-11-12

### Added

- **Lister: follow MDBList lists, as in Radarr and Sonarr.** Paste the address of a public list from mdblist.com on the new **Lister** page (no account or key) and choose the film and series library and quality profile, or keep the defaults. Every new title on the list is added exactly as with **Tilføj** and searched at once: films with their TMDB identity, series with every season (specials left out), each season frozen from TMDB's episode list. The profile sets the language and quality requirements as for any other title. Titles you already have are skipped, titles you removed are never added again, and a title that leaves the list stays in the library. Lists are read every 6 hours or with **Læs nu**; the page shows what happened to each title. `POST/PATCH/DELETE /api/v1/import-lists`, `POST /api/v1/import-lists/{id}/sync` and `GET /api/v1/import-lists/{id}/entries`. Schema 64.

### Changed

- **A failed AltMount import no longer waits for you.** When AltMount could not import a download (most often "fast-fail validation inconclusive: context deadline exceeded" while it was busy), the title stopped at **Kræver handling** until you acted; on this server 56 titles waited like that. Media Manager now asks AltMount to import the same download again by itself after 10 minutes, then 1, 4 and 12 hours (twice for other errors), one retry every 90 seconds at most so AltMount is not flooded again. No new NZB is fetched from an indexer for a retry. If it still fails, that release is set aside and the next release is tried, as for any failed download. A message that clearly names a broken release still moves on at once. Titles already waiting are picked up automatically, 10 every 5 minutes. A title waiting for its next retry can still be cancelled or deleted as before. Schema 66.
- **The rest of Kræver handling resolves itself too.** A round where no untried release was left (every remaining release was the same NZB package as one already tried, or its NZB could not be fetched) stopped for you; it now waits for a newly uploaded release and the next round starts by itself, exactly like a round whose attempts are used up. Only an indexer refusing access (HTTP 401/403) still asks you, because the account must be fixed. A download media-info cannot inspect (for example "track codec is unavailable") can never be verified, so that release is set aside and the next one is tried; nothing is ever put in Plex without inspection. A Plex confirmation that timed out is asked again by itself after 1, 6 and 24 hours (at most three times as before). Titles already waiting for you are picked up, 10 of each kind every 5 minutes. Schema 67.

### Fixed

- **A Plex that hangs no longer stops everything else.** Plex stopped answering one night, and the half-hourly check for broken AltMount files, which asks Plex about some files, failed again and again. A new failing check was added every half hour, and because these were the oldest work in the queue the worker spent all its time on them: from early morning no search, download or publication ran for about three and a half hours. The check now runs in its own queue, a new one is not added while the last has not finished, and any work that has already failed five times waits behind healthy work.
- **List addresses with æ, ø or å work.** A MDBList address such as `mdblist.com/lists/søren/julefilm-på-dansk` was refused because only plain letters were accepted. Any letters are now accepted, pasted as they are or percent-encoded (`%C3%A5`), and sent to MDBList encoded exactly once. Slashes, spaces, `?`, `#`, `%` and `.`/`..` are still refused, also by the database (schema 65).

## [0.1.0-beta.10] - 2026-11-11

### Changed

- **A title that found nothing is searched on a schedule, and new uploads do the rest.** A new title that found nothing was searched about six times on its first day (after 30 minutes, then 1, 2, 4, 8 and 16 hours) and every waiting title at least weekly forever, which was most of the daily indexer queries, almost all empty. Of the titles found at all, about 97 % were found within the first three searches. The next search now comes after 30 minutes, 6 hours and a day, then monthly as a safety net (weekly for titles from this or last year). A title whose round is used up is rescanned after a day, a week, then monthly. A fitting new upload seen by the newest-uploads reader still brings the search forward at once, and a search you start yourself is unaffected.
- **The newest-uploads list misses less.** It remembers the uploads it saw last across restarts, so a read after a restart goes on from where the last one stopped instead of starting over. A busy indexer is read up to ten pages back instead of three until the reader reaches uploads it has seen, and a read that still does not reach them is counted as a gap and followed by a quick re-read; **Kilder** shows how many reads had a gap. New episodes waiting for their first scheduled search are now matched too, so an episode uploaded before its search is found at once (one such episode on this server waited two hours). Schema 63.
- **Old wrestling episodes are found by their date.** Episodes of date-named shows (WWE SmackDown, Raw and the like) needed about 65 searches on average before a release was found, because the date search asked with the long catalogue name ("WWE Friday Night SmackDown 2016 12 27") while releases use short names ("WWE.Smackdown.2016.12.27"). An old episode now also asks each indexer the standard way for daily shows, by the series ID and air date without any name, and its text date search uses the title's shortest name. Every answer is still checked under the same identity, date and quality rules.

## [0.1.0-beta.9] - 2026-11-11

### Changed

- **A failed download picks the next release without searching again.** After a release failed (for example no Danish in the download) the title searched every indexer again, on average a few minutes after the search that found it, about 1,600 times a day. It now picks the next release from that search's answers when they are at most two hours old and no new upload or owner search came since; the failed release stays excluded. Schema 62 adds `search_recent_answers`.
- **Releases that almost never have Danish are no longer downloaded to find out.** Nearly half of all downloads ended without the required Danish, and the release group behind a name predicts it well: on this server some groups had Danish in every one of hundreds of downloads, others in almost none. Media Manager now learns each group's record from its own measured downloads (the last 90 days, separately for Danish-audio profiles). Among releases whose name says nothing about Danish, groups that usually have it are tried first, and a group with at least 20 measured downloads and Danish in at most one in twenty is held instead of tried, with the reason shown on the release ("megusta havde dansk i kun 10 af 340 downloads"). Measured on the last week this would have avoided about 390 failed downloads while giving up 19 that succeeded. Releases with any Danish clue and titles originally in Danish are not affected; the Danish requirement itself is unchanged and still verified after every download.
- **Episodes of a season ask with the same name, so they can share one answer.** Episode searches rotate through a title's names one per search, so two episodes of a season usually asked with different names and could not share a season answer. The season search now uses one name per 12 hours for all its episodes and still rotates through the names over time.
- **One search per season instead of one per episode.** About four fifths of all indexer searches went to back-catalogue seasons with many missing episodes, each episode searched on its own on every indexer although the answer to "season N" holds all of them. When a season has at least three missing episodes, the first episode search now asks each indexer for the whole season and the other episodes reuse that answer for 12 hours. Every episode still keeps only its own releases and checks them under its own language and quality rules. A new upload seen by the newest-uploads reader, a search you start yourself, or a season too large to read in full still searches the indexer directly. Schema 61 adds `season_search_responses`.
- **A title whose round is used up starts its next round by itself when its own rescan finds a new release.** Until now only a new upload seen by the newest-uploads reader did that; a release found by the title's daily rescan waited for you to press **Start ny runde** (about 100 titles were waiting like that). It is the same step as your button, under the same rules: unchanged language and quality requirements, the retained-output limit, and at most one automatic round per title per day across both paths. When a rule says no, nothing is written and the same find is not asked again. `FEED_OPEN_ROUNDS=off` still leaves every new round to you.
- **Fewer pointless rescans.** A rescan of a used-up title that some indexers postponed (pacing or daily limit) waited at least two hours before trying the rest again, about 3,500 runs a day that mostly reused saved answers and were postponed again. It now waits at least 12 hours; the newest-uploads reader still brings it forward at once when a fitting upload appears.
- **Go 1.27.4.** The build and CI move from Go 1.27.3 to 1.27.4, which fixes the `net/http` vulnerability GO-2026-6859 reported by `govulncheck`.
- **Bibliotek and Find manglende load faster.** Looking up a title's workflows scanned every workflow ever made once per title; schema 60 adds an index on `workflows (media_id, variant, edition)`.

### Added

- **Find manglende** in **Bibliotek**: one page lists the seasons of your series that Media Manager neither follows nor has in Plex (new seasons after the newest one it knows, and older seasons you never asked for) and the films that have no file and no open work, for example because the work was cancelled. **Tilføj sæson** and **Hent** work exactly as on the title page (same folder and quality profile as the title's own work, the season frozen from TMDB's episode list); new seasons and films can also be added in one click, at most 25 at a time. Older seasons are added one series at a time, since skipping them may have been deliberate. Nothing is fetched before you press. `GET /api/v1/media/gaps` is the read behind it.

### Changed

- **The last pages in the HolyArrs style.** Main buttons are now dark (light in dark mode) across the site, as on HolyArrs; the amber colour stays for links, the logo and highlights. The section tabs on **Indstillinger** and **System** are pills like the other filters. A work page (**Arbejde** › a title) opens with the title's wide picture, the part and its state on it, and a way back to **Arbejde** or the title. **Kilder** gives each indexer a coloured initial, **System** shows each connection with an icon for its kind, and the shortcuts on **Tilføj** get coloured icons. Every button, tab and action is unchanged.

- **Kalender and Arbejde in the HolyArrs style.** **Kalender** shows each day's episodes as pictures with the show's wide artwork, the episode and its state on it; when a show has several episodes of one season on the same day (a season released in one go), they are one picture with the range ("S01E01–E08 · 8 afsnit") and every state is counted on it ("6 I Plex · 2 Venter"), so nothing is hidden. **Arbejde** is a dense list like a download list: a small poster, the title and part, a progress column (AltMount's own percentage as a bar while a download is queued, never an estimate; why work waits on you; when the next search is due), the state with a coloured dot and when it last changed. Tabs, filter and paging are unchanged.

- **Kræver handling and Anmodninger as picture cards.** Each case and each request is now a card with the title's wide picture (or its poster, blurred, when no wide picture is stored), the name and what it concerns on the picture, and the explanation and buttons below, as on HolyArrs' request page. Cases stay grouped by reason with the group buttons, and each card keeps **Detaljer** and every action it had; a long explanation is shortened on the card and shown in full on **Detaljer**. Requests show who asked and when, how far the request has come, and **Godkend**/**Afvis** right on the card (still asking for confirmation before anything is sent to Seerr). Both lists show 18 or 36 cards at a time with **Vis flere**. `GET /api/v1/workflows` and `GET /api/v1/requests` rows now include the title's `poster_url` and `backdrop_url` when metadata is stored.

- **Bibliotek and the title page in the same HolyArrs style.** **Bibliotek** is named after what it shows (**Film**, **Serier** or **Bibliotek**) with the count, the posters get a soft shadow and lift on hover, and a title's status (**Mangler**, **Mangler afsnit**, **Kræver handling**, **Ikke hentet**) is shown with a coloured dot under the poster instead of a label on it. A quiet note above the posters says how many series have new seasons you do not follow and how many films have no file, with a link to **Find manglende** (nothing is added until you choose it there). A title page now opens with the wide picture and the name, tagline, year, length or seasons, age rating and score on it, with the poster beside it on wider screens; below are the buttons, the plot with genres, who directed or created it, who is in it, the channel, the original language and the links, and a row of the cast with their photos. Status, seasons, episodes and files are unchanged. On **Oversigt** the four count cards no longer cut their names short. Every filter, sort, folder choice and action is still there; the Alle/Film/Serier switch on **Bibliotek** is shown on phones and small screens, where the menu with **Film** and **Serier** is folded away.

- **A cleaner look, inspired by HolyArrs.** White pages with soft grey surfaces, calmer text colours and softer shadows (light and dark), adapted from the open-source HolyArrs app (AGPL-3.0-only, see `THIRD_PARTY_NOTICES.md`); Media Manager keeps its amber colour. The menu is now grouped (**Bibliotek** with **Alle titler**, **Film** and **Serier** with their counts and **Find manglende**; **Opgaver**; **Opsætning**) and every existing page is still in it. On a computer the search field sits at the top of every page, and Ctrl+K (⌘K) or `/` jumps to it. **Oversigt** opens with a greeting, big picture tiles for the next episodes and the newest arrival, four count cards with a coloured icon, and **Senest tilføjet** as wide pictures; the lists below are unchanged. `GET /api/v1/media/recent` and `GET /api/v1/calendar` now include each title's `backdrop_url`.

- **Settings and system pages look more finished.** **Biblioteker** groups folders into Film and Serier and shows how many titles each folder holds (with a link to them in **Bibliotek**); row buttons stay aligned when a row has fewer actions; **Backup** opens with three short facts (latest backup, latest restore test, external copy) and folds away old backups whose file is deleted; **Arbejde** explains each empty tab; the indexer cards on **Kilder** line up their small figures; and **Tilføj** shows shortcuts to Find manglende, Seerr requests and taking over an existing library before you search.

- **A new upload can start the next round of attempts by itself.** Until now a title that had used up its round of attempts waited for the owner to press **Start ny runde**, even when a new release had been found for it. When a new upload on an indexer fits such a title and Media Manager's look for releases holds a new, eligible release that has not been tried, the next round now opens without a click. It is the same step as the owner's button and is refused in the same cases: the profile's rules changed since the round, the release was already tried or is excluded, or the limit for kept failed downloads is reached. A title gets at most one such round per 24 hours, each round has the usual number of attempts (`ACQUISITION_ATTEMPTS_PER_ROUND`), and the activity list shows it as done by **Baggrundsarbejde**. Language and quality requirements are applied unchanged, and files are measured after download as always. `FEED_OPEN_ROUNDS=off` in `.env` keeps every new round with the owner. Database schema 59 (one more outcome for recorded matches).

## [0.1.0-beta.8] - 2026-11-10

The eighth public beta: `main` at `94010c1`, database schema 58. Reading each indexer's newest uploads, larger result pages and better use of every indexer (#187, #188, #189). The rules for checking language and quality are unchanged.

### Added

- **Media Manager reads each indexer's list of newest uploads** every 5 to 20 minutes (more often on an indexer where much is uploaded) and compares it with every title that is waiting. When an upload fits a waiting title, that title's own search runs at once instead of at its next scheduled time, so a release is found minutes after it is uploaded. The list itself never selects or downloads anything: the search that follows asks the indexers as always and applies the profile's language and quality requirements unchanged. A title that was searched within the last half hour waits out that half hour first, and a title whose round of attempts is used up gets its paced look for releases brought forward; a new round still needs the owner. Reading uses the indexer's own pacing and at most a tenth of its daily search limit, counting every page of every read; an indexer that cannot list its newest uploads is asked again after an hour, then less often. **Kilder** shows when each indexer's list was last read and how many uploads fitted waiting titles in the last 24 hours (`new_uploads` in `GET /api/v1/indexers`). `FEED_WATCH=off` in `.env` switches the reading off.
- **Resultater pr. svar** on an indexer (**Kilder** → **Rediger**): how many releases one search request asks for, 1 to 500 (`page_limit` in `PATCH /api/v1/settings/integrations/{id}`). Without the setting Media Manager asks for the largest page the indexer advertises, as before.

### Changed

- **Searches follow the indexer's stated number of results.** An indexer that answers with smaller pages than asked for is read on from where its page ended, while its stated total says more remain (still at most three pages and 1,000 releases per indexer and search). Before, a short page always ended the search.
- **Stream lists for players** ask for at most 100 results per indexer, whatever the page size for searches is.

- **The same release on several indexers** is tried on the most reliable indexer first. Reliability is each indexer's share of downloads in the last 30 days that ended as verified files. It only decides between releases with the same score; before, the order between indexers was arbitrary.
- **Background searches may use 60 % of an indexer's daily search limit** instead of 20 %. The rest stays reserved for new requests and searches you start yourself.
- **A full result page is followed by the next page** (at most three pages per indexer and search), so releases beyond the first 100 results are seen.
- **Releases an indexer marks as a bad or password-protected archive** (`password` 2 or 10) are tried last among the usable releases.

The rules for checking language and quality are unchanged.

## [0.1.0-beta.7] - 2026-11-10

The seventh public beta: `main` at `8e4b844`, database schema 57. Delete and rename in the settings, a tidier title page and faster lists (#183, #184, #185). The rules for checking language and quality are unchanged.

### Added

- **Kvalitetsprofiler** have a **Slet** button. A profile that nothing uses is removed after a confirmation. For a profile that titles, files, an import list or a Seerr rule use, the dialog asks which other profile (same kind, switched on) they move to, and says in plain words that those titles must then meet the other profile's requirements; files already in the library stay, and titles still waiting search again only after **Brug på ventende** on that profile. The default profile is never deleted. `DELETE /api/v1/settings/quality-profiles/{id}` takes `replace_with` for this.
- **Slet for library folders, connections and indexers,** each only when nothing uses it. A library folder that has never held a title and has no Seerr rule can be deleted (the folder on disk and the Plex library are not touched). A connection or indexer must be switched off first and is deleted only when it has no history; one that has searched, downloaded or received requests stays switched off, because that history belongs to the titles. Library folders also have **Omdøb**, which changes only the name shown on the website.

### Changed

- **The title page** is tidier, mostly on a phone: the poster sits beside the title, a long plot folds behind "Læs mere", and the buttons line up in a grid. **Filer i biblioteket** shows a short name per file (`S01E03 · The Guest`, or the film and year) with its measured quality; a tap opens the library, the full path and "Erstat dårlig fil". Only the display changed: file and folder names on disk are untouched. More subtitle languages are named in Danish.
- **Aktivitet** under System names the title, and the season or episode, each entry is about, with a link to the title. `GET /api/v1/activity` returns `media_id`, `title` and `variant` for entries that belong to a title or one of its workflows.
- **Small tidy-ups across the website:** **Reparationer** shows which episode a repair is for. **Forbindelser** on the status page shows whole names with a plain word for what each connection does. **Baggrundskø** fits a phone screen without scrolling sideways. Library folders and connections in **Indstillinger** stack their buttons under the name on a phone. **Anmodninger** keeps posters in shape and drops "0 af 1 dele" for a single film. **Kilder** no longer repeats the same explanation on every indexer.

### Fixed

- **Kræver handling, Arbejde and other lists open in a fraction of the time.** PostgreSQL spent two to three seconds compiling each list query (JIT) before running it for a few milliseconds. Media Manager now turns JIT off for its own database connections; a `DATABASE_URL` that sets `jit` itself keeps its choice.

## [0.1.0-beta.6] - 2026-11-10

The sixth public beta: `main` at `5f1a890`, database schema 57. Everyday additions to the website. Language and quality requirements are unchanged.

### Added

- **Senest tilføjet** on the overview: posters of the titles that most recently got a verified file in the library. `GET /api/v1/media/recent` serves the same list (#181).
- **A search field in the menu** on every page finds a title in the library, and offers to look the words up as a new title when nothing matches.
- **Bibliotek** can be sorted by "Senest tilføjet" and filtered by library folder. `GET /api/v1/media/status` now also returns each title's folders and when it last got a file.
- **Kræver handling** has one button per group for an action that several cases share. It sends the same request as the single-case button, one case at a time and at most 25 per click, and then says which cases were started and which were not. Cancelling and actions that need a typed confirmation are never offered for a group.
- **Kilder** shows, per indexer, how many downloads from the last 30 days passed the check of language and quality (`downloads_30d` on `GET /api/v1/indexers`).
- **Kalender** shows a poster per episode and marks episodes that have not been sent yet as "Kommer". Progress, problems and "I Plex" keep their own label.

## [0.1.0-beta.5] - 2026-11-09

The fifth public beta: `main` at `db81e67`, database schema 57. A plain-text error log, a usability pass over every page and two more fixes for how releases are picked. Language and quality requirements are unchanged.

### Added

- **Fejllog**: a page in the main menu that lists everything that went wrong in the last 30 days in plain Danish, with search, filters by area, copy and download as text. Credentials are removed. `GET /api/v1/errors` serves the same data (#173).

### Changed

- For contributors: indexer approval and the migration runner moved to their own packages under `internal/postgres`, and the two largest files in that code were split. Behaviour is unchanged (#179).
- For contributors: five self-contained storage subjects (backups, notifications, import lists, the Radarr/Sonarr views and the error log) moved to their own packages under `internal/postgres`. The build fails if one reaches into another. Behaviour is unchanged (#178).
- For contributors: an area map (`docs/architecture/areas.md`) and `scripts/dev/test-area.sh` run the tests for one part of the product. The build fails if the map drifts from the code (#177).
- A pass over every page on computer and phone: English status text is now Danish (repairs, activity, background queue, indexer results, language rules), buttons on phones are easier to hit, the longest lists show a batch at a time with "Vis flere", open repairs come first, and a title or work page that no longer exists offers a way back (#175).

### Fixed

- The repairs page no longer scrolls sideways on a phone because of a long file path (#175).
- A work page whose attempts are used up now says that it watches for new releases and what you can do, instead of saying nothing is needed (#175).
- A name like `S01E01-E02` no longer counts as a whole season when the season is known to have more episodes. A true short season keeps working, and a season whose length is unknown is read as before (#176).
- "Start new round from known releases" skips a release that the current title parser no longer accepts or that a later search rejected, instead of spending a slot on an out-of-date approval (#174).

## [0.1.0-beta.4] - 2026-11-09

The fourth public beta: `main` at `f928173`, database schema 57. Finds more of the releases that already exist. Language and quality requirements are unchanged.

### Fixed

- IMDb numbers are compared without leading zeros, because indexers pad them to different widths (#171).
- A series release with no provider ID can be tried when its name is the exact series name, directly followed by a season, episode or date, and states Danish (#170, #171).
- The `dk` language tag means Danish, and `und` audio counts as untagged (#170).
- Names escaped as `&amp;` match their title (#171).
- Joined episodes and ranges that do not start at episode 1 are no longer treated as season packs (#171).
- Old date-numbered episodes search for their air date on the existing alternate scan (#170).
- A year shared by two other seasons no longer turns off annual numbering for a whole series (#171).

## [0.1.0-beta.3] - 2026-11-09

The third public beta: `main` at `c11b899`, database schema 57. Plex login, a recommended setup, title actions on the website, plain-language status and safer long-running work.

### Added

- **When something was last checked.** **Kom i gang** remembers the last connection test, the library shows when status was checked with a **Kontrollér igen** button, **System → Backup** shows the latest database restore test, and the work page says when a language is only claimed by the indexer.

- **Overtag bibliotek.** A step-by-step guide over the existing adoption API under **Indstillinger**: a read-only scan, a per-file review with the title, name, season and companion files, a preview of every change, and execution only after typing the exact confirmation. Title matches are suggestions and nothing is approved automatically.
- **Flyt survives interruptions.** A whole-title move is now planned in the database before any link changes. If the process restarts or a step fails, Media Manager finishes the remaining videos, subtitles and Plex refresh from the plan by itself, and a move that stays unfinished appears under problems.
- **Backups no longer hold up other work.** A backup can take most of an hour. It now runs in its own lane, one at a time, while searches, publishing and repairs continue.

- **Quality profiles can be edited on the website.** **Rediger**, **Kopier** and **Brug på ventende** on each profile. An edit keeps every rule the form cannot show, warns before a language requirement is removed, and applies to new searches unless the owner applies it to waiting work. The subtitle requirement is now labelled **Kræv tekst eller tale**, which is what it checks.
- **Status i klartekst.** The work page answers why a title is not there yet, what Media Manager does next and whether the owner must act, only from stored facts, and shows what the last file check really found (for example the Danish track number). **Vurder igen** replays the known releases against the profile without changing anything. **Hent supportfil** on the system page downloads the redacted support file, and redaction now also covers URL credentials, cookies and API key headers.

- **Intentional replacements and season intake.** Each eligible current AltMount file offers **Erstat dårlig fil**, with confirmation, exact publication ID/path, Danish outcomes and retained old files until replacement confirmation. The repair transaction also checks the publishing AltMount client. Adding a series defaults to its latest season, with explicit custom/all choices, a scope preview and unchanged exact episode snapshots; future seasons are not silently added.

- **Hent, Tilføj sæson and library status.** Starting new work on a title already in the library needed the API. The title page now has **Tilføj sæson** for a series: it lists TMDB's seasons and disables those already being fetched or complete in Plex. A film has **Hent** when it is neither in Plex nor being fetched, and **Find bedre udgave** when it is in Plex. New work defaults to the title's own folder and profile (`POST /api/v1/media/{id}/workflows`), and a second request for open work is refused with `workflow_already_open` instead of a database error. **Bibliotek** labels titles that are missing something, need action or were never fetched, and filters on it, using the new owner endpoint `GET /api/v1/media/status`. A season present as episode files, or an episode inside a season pack, does not count as missing. **Filer i biblioteket** shows each file's resolution, video format, audio and subtitle languages.

- **1080p and 4K in one Plex library.** Some setups keep one Plex movie library with two folders, for example `movies/1080p` and `movies/2160p`, and let Plex merge the two files into one film with two versions (the old Radarr + Radarr-4K setup). **Tilføj mappe** now offers such a library again after its first folder is in use. It suggests the free folder, picks *4K* for a 2160p folder and names it "<library> 4K", so each folder becomes its own library folder. The 1080p folder is the standard copy and the 2160p folder the 4K copy that Seerr's 4K server (`/radarr4k`) fills. The broken-file repair and the Danish-audio upgrade now leave a file to the library folder that holds it, so a broken 4K file is never repaired as a 1080p copy. *Brug anbefalet opsætning* picks the library's non-4K folder for the standard copy.

- **Flyt and Slet on the title page.** *Flyt* moves a whole title, every season included, to another library folder of the same kind and edition, and asks Plex to rescan the old and the new folder (`POST /api/v1/media/{id}/relocate`). *Slet* stops waiting and monitoring work and puts the title's links in the recycle bin for 30 days (`DELETE /api/v1/media/{id}?cancel_open_work=true`). The new **System → Papirkurv** lists deleted titles with a *Gendan* button. Only symlinks move; AltMount files are never touched, and nothing moves or is deleted while part of the title is downloading or publishing.

- **A shorter Cosmos install form, backups on by default, and a list of known indexers.**
  - **Install form.** The form no longer asks for the Plex token, a Newznab key, the AltMount secret or a backup key. The secrets are entered on the website, stored encrypted and tested there (*Log ind med Plex* needs no token at all). The environment variables still work when set by hand.
  - **Backup key.** Media Manager now creates the backup key itself on first start, as a random base64 32-byte key in the API's private state volume (`BACKUP_ENCRYPTION_KEY_FILE`, mode 0600). Market installs therefore have working, encrypted backups from the start instead of none. The key is never replaced: if the file is missing after backups were made, backups stay off and the log says why.
  - **Backup page.** **System → Backup** shows where the key is, so the owner can save a copy (never the key itself), and says plainly when backups are off.
  - **Known indexers.** **Tilføj indexer** has a list of known indexers (abNZB, altHUB, DrunkenSlug, msgnews, NinjaCentral, NZBFinder, NZBgeek, Nzb.life, treasure-maps). Picking one fills the name and the API address used in production; only the API key is left to paste. Limits are not prefilled, because they depend on the account.
  - **Tested** on a fresh install set up like Cosmos: the key was created, a backup verified, a restart reused the key, and a deleted key file turned backups off instead of being replaced.

- **Brug anbefalet opsætning.** After connecting Plex and AltMount, a new user still had to create a library folder per media kind with three paths. One of those is the same folder as Plex sees it, the classic mistake. Then they had to build a quality profile. **Kom i gang** now offers *Brug anbefalet opsætning* (`POST /api/v1/setup/recommended`):
  - **Libraries.** For each media kind without a default library it takes the first ordinary (non-4K) Plex library. It proves which folder Media Manager writes as that library: an empty marker folder in every folder Media Manager may write, then Plex's own folder browser (`/services/browse`), keeping the folder whose marker Plex lists. Every marker is removed again.
  - **AltMount.** It proves where Plex sees AltMount's files by comparing the folders both list.
  - **Profiles.** For each media kind without a default profile it creates *Dansk tekst eller tale*: the Balanced preset, with Danish subtitles or Danish speech required.
  - **Preview first.** The proposal is shown before anything is created. Existing settings are never changed. A step that cannot be proven says why in Danish and is left for the manual forms.
  - **Tested** on a fresh install against a real Plex Media Server that sees the folders under different paths (`/data/movies` and `/data/tvshows` for Media Manager's `/libraries/movies` and `/libraries/tv`). Both libraries and both profiles were created correctly, and no marker was left.

- **Log ind med Plex.** Connecting Plex needed its address and an `X-Plex-Token` copied out of Plex's XML view, the step new users found hardest. **Indstillinger → Forbindelser** now has *Log ind med Plex*: a Plex window opens, the owner signs in and allows Media Manager (Plex's PIN login, as Seerr and Tautulli use), and Media Manager lists the account's own Plex Media Servers. It checks every address Plex advertises, and the Plex container name `http://plex:32400`, from the API itself; an address counts as reachable only when the server with that identity answers there. It recommends the best one (container name, then local, then internet, a relay last), saves the connection with the token sealed and tests it. Logging in again refreshes the same connection. The Plex token is held in memory for at most 20 minutes and never reaches the browser. The manual form stays as *Tilføj manuelt*. Checked against plex.tv with the production account: the server, its three addresses and their reachability were found.

- **Title search works without Seerr.** Searching on **Tilføj**, a title's page with its seasons and episodes, and *Opdater oplysninger* used only Seerr's TMDB proxy, so a new install without Seerr could not add a single title, even with `TMDB_ACCESS_TOKEN` set. With no Seerr connected, Media Manager now asks TMDB directly, in the same shapes and language as Seerr (compared with Seerr on Grey's Anatomy, Cilla and The Matrix: same titles, identities, seasons and episodes), and labels the identities `tmdb_metadata`. TMDB is also a connection on **Indstillinger → Forbindelser** now: paste the free *API Read Access Token*, it is stored encrypted and tested, and search, posters and descriptions use it at once, without a restart (`TMDB_ACCESS_TOKEN` still wins when set). With Seerr connected nothing changes. Without TMDB or Seerr, **Tilføj** says so with a link instead of spinning.

- **CI now guards the Stremio/Nuvio addon's use of the API.** The addon runs beside Media Manager (private repo `Media-manager52/stremio-media-manager`) and calls ten routes with the player token. New contract tests fail if one of those routes disappears or stops accepting the player token, or if a JSON field the addon reads or sends is renamed or removed. That covers media lists and title pages, files, discovery, request bodies, streaming search and prepare, and the inspected-file facts behind the stream labels. The discovery title response is now a typed struct so its fields can be checked; its JSON is unchanged.

- **Archived media can come back.** `POST /api/v1/media/{id}/unarchive` returns archived media to the active catalogue; the workflows the archive cancelled stay cancelled with their history, and media in the recycle bin is refused (it is restored from there). A Seerr request made *after* the archive now revives the media and starts a fresh workflow by itself (audited as `media.unarchived` by `seerr`), because the request is the owner's newer decision; requests made before the archive keep being refused. Before, a re-requested archived title (Lucky Strike) stayed in *needs attention* with no way out.

- **Releases whose NFO shows no Danish are skipped before download.** When a release must have Danish subtitles or speech and the indexer gave no language information of its own, Media Manager now reads the release's NFO first if the indexer offers one (Nzb.life, abNZB, msgnews, NinjaCentral and altHUB through `getnfo`, DrunkenSlug through its own `t=info`). Only when the NFO completely lists the subtitles and they lack Danish, and the audio has no Danish either (or the audio is unlisted and the release name gives no hint of Danish), is that exact release excluded, without a grab, AltMount job or round slot, and the next release is searched at once. An unclear, partial or missing NFO changes nothing: the release is downloaded and inspected as before. Replayed over 159 releases Media Manager had already downloaded and inspected, 27 of the 65 failures whose NFO would be read would have been skipped, and none of the 93 releases that had Danish. Each release costs at most one extra query. The measured unsupported treasure-maps HTTPS `/api` NFO endpoint is skipped for both advertised links and the `nfo=1` fallback, without spending a request or budget; normal NZB retrieval and output-language verification remain required.

### Changed

- **Backup evidence and Danish onboarding.** Backup configuration is separate from completed external-copy evidence. Database restore verification is explicitly distinguished from a full installation recovery. A Danish beginner/recovery guide covers the actual setup screens, first-title acceptance and the two encryption-key roles; the database reference points to the source schema gate instead of a stale copied version.

- **Faster verification and deployment.** The backend tests run on six GitHub-hosted machines at once instead of the VPS runner, which capped them at five CPUs, competed with Plex and queued behind deployments. On `main`, tests are skipped only when a passing run of a byte-identical tree exists (normally the merged branch); images are still built and smoke-tested for the `main` commit, and the deployment broker finds and checks that earlier run itself. A merge to `main` during a deployment no longer rejects it after the nine-minute backup: the broker deploys any verified commit on `main` that moves production forward, checks this before the backup as well as after, and leaves newer commits for the next deployment. The pre-deployment dump uses zstd, about half the size of the previous gzip dump at the same speed, and after a successful deployment only the ten newest deployment backups are kept (each holds a multi-GB dump; they had filled the disk to 92 %). The PostgreSQL test binary is built once per machine instead of once per parallel group, and branch runs start from a Go build cache written only by `main`.
- **Library and quality profile are chosen from described choices.** On **Tilføj film eller serie** and in Seerr rules, the two plain menus are replaced by a field that shows the choice with one explaining line and opens a list (a sheet from the bottom on a phone): each library shows its Plex folder, a *Standard* or *4K* badge and 4K folders in their own group; each profile says in Danish what it demands (Danish subtitles or speech, Danish speech, no language demand, required resolution, chosen automatically for a language). *Automatisk* names the library and profile it means today. What is sent to the API is unchanged.

### Fixed

- **A deleted backup no longer looks checked.** **System → Backup** showed a verified backup as checked after its file was removed, and counted it as the latest restore test. It now says *Filen er slettet* and leaves it out of that line, unless a confirmed external copy still exists.

- **Language and library evidence.** Forced-only embedded or bundled subtitles no longer satisfy a required language; full SDH subtitles and Danish audio still do, and forced tracks remain in the evidence. An embedded track that only carries the forced flag is checked against its content first, because some releases flag their complete track so players show it by default: a few short windows are read and running dialogue counts as a full subtitle. A track named "forced" and a bundled `.forced.` file are taken at their word. Library status loading, errors and incomplete responses stay visibly unknown with retry. Setup describes saved configuration rather than tested connections, and **Test forbindelser** shows per connection whether it answered just now. **Seneste sæson** picks the newest season that has aired, not one that is only announced. Season completion uses confirmed distinct frozen episodes in the selected edition, with stable file root/edition metadata instead of display names or file counts.

- Dialogs are announced with their title to screen readers.
- **A release from a switched-off indexer no longer blocks its workflow.** When an indexer was switched off after one of its releases was selected, fetching that NZB failed and was retried forever, and the workflow never moved on. It is now recorded as a retrieval failure without contacting the indexer, and a known alternative on an enabled indexer is tried, the same way as when an indexer refuses access.
- **Small errors on the remaining pages.**
  - Common server errors are shown in Danish everywhere (database down, not found, changed meanwhile, server not reachable, and more). Unknown errors keep the server's text.
  - *Kræver handling*: no longer says "Intet kræver dig" while system problems are listed. A search with no matches says so. System problems are in Danish, and a bare Go error type is no longer shown as the detail. A failed load of system problems is shown.
  - The most common waiting and attention reasons are in Danish, including "no release met the profile yet".
  - *Bibliotek* says "Ingen serier endnu" instead of "Biblioteket er tomt" when only the type filter is empty.
  - *Oversigt*: a failed calendar load is shown instead of "Ingen nye afsnit". An empty recent-work list says so. Mount counts use the right singular or plural.
  - *Kilder*: shows a hint when no indexer is set up. Editing limits refuses empty or mistyped numbers instead of sending them.
  - Saving a key is no longer reported as failed when only the connection test after it fails.
  - Escape closes the mobile menu.
- **Small errors on the title and work pages.**
  - Why a workflow button is unavailable, and the note in its confirmation, are now shown in Danish (the API keeps its English text).
  - Why a release was excluded is shown in Danish for the common AltMount and indexer reasons.
  - A season pack held for review no longer says "0 expected episodes are missing"; it names the first problem, such as a duplicate episode or a file outside the season.
  - *Søgninger* and *Fundne udgivelser* show an error with a retry button when loading fails, instead of "Ingen … endnu". The release list says when it shows only the best 60.
  - Cancelling says "er annulleret" instead of "sat i gang". Ratings use a Danish decimal comma, and "1 ny udgivelse" is singular.
- **Small errors on the other pages.**
  - Adding a film or series that is already in the library showed a raw database error. It now opens the title you already have. A title removed earlier, a missing indexer and missing defaults each get a Danish explanation.
  - *Anmodninger*: after you decide the last request waiting for approval, the page goes back to *I gang* instead of an empty list.
  - Counts use singular and plural correctly ("1 anmodning", "1 hændelse", "1 opgave").
  - *Notifikationer* shows "Slået fra" on a switched-off destination. *System* shows login in plain Danish, an empty activity log says so, and an unknown backup state is no longer a blank badge.
  - Seerr rules are sorted without changing the cached list.
- **More small errors.**
  - *Brug anbefalet opsætning* no longer adds a second root folder for a Plex library that already has one which is not the default. It says to pick that folder as default under Biblioteker instead.
  - *Log ind med Plex* keeps waiting when plex.tv fails to answer once, instead of stopping with an error. The approval hint names both "Allow" and "Tillad", and saving errors are shown in Danish.
  - TMDB season data is rejected when TMDB returns a different season than asked for.
  - The Add page tells you which TMDB token to use ("API Read Access Token").
- **Small errors after the beginner work.**
  - *Log ind med Plex* sent a server without any address as `null`, which could break the server list. It is now an empty list.
  - Its error messages and those of *Brug anbefalet opsætning* are now in Danish.
  - The Cosmos README no longer says the installer asks for Plex and Newznab keys.
  - The getting-started guide explains the TMDB connection on the website and the generated Cosmos backup key, and uses the menu names the website shows (**System → Backup**, **Tilføj**).
  - The OldBoys guide points to **Kilder → OldBoys-nøgler**.
  - The runbook explains the "backup key file could not be used" message.

- ***Kom i gang* no longer shows TMDB as done when it is not.** The step was ticked whenever any TMDB state existed, including `not_configured`. It is now done only with a TMDB token or through Seerr, and it is required while no Seerr is connected, because title search needs it.

- **A Cosmos market install can save keys from the website.** The Cosmos installer generates four passwords, but the template took the secret encryption key from a fifth, which rendered as an empty string: every new install showed the yellow "mangler en krypteringsnøgle" warning and could not save a Plex token, AltMount secret or indexer key. The template now names a key file in a private `<app name>-api-state` volume instead (`SECRET_ENCRYPTION_KEY_FILE`), and Media Manager creates a random 64-character key there on its first start (mode 0600, written whole or not at all). An existing key file is never replaced, and when the file is missing while secrets saved with an earlier key are stored, no new key is created: secret storage stays off and the log names the key file, because a new key could never open them. Without a dedicated OldBoys key, the same server key now also protects the OldBoys credentials, so the OldBoys form works on a market install. A template test fails if it ever uses more than the four generated passwords. The warning now tells older Cosmos installs how to set the key, and the Cosmos README explains why a reinstall under the same name cannot log in to the kept database.
- **A saved profile whose rules did not change no longer looks changed.** Saving a profile writes every language list, empty ones as `[]`, while profiles and round snapshots from before those lists existed simply omit them; the rule comparison now treats an empty list and a missing one as the same, so renaming the first production profile no longer made its 77 open rounds look stale.
- **Renaming a quality profile no longer stops its searches.** Every profile edit raised the policy version, and open acquisition rounds compare their frozen version with the profile's, so a rename alone sent every open workflow of that profile to *policy review* as if its rules had changed. The version still goes up on every edit (it guards against two people editing at once), but a round whose frozen rules are identical to the profile's current rules now counts as current everywhere: searching, fetching the NZB, retrying an access-refused release, reopening an exhausted round and opening a round from a known release. A real change to the rules still sends work to policy review. Seerr also lists the default profile first.
- **NFOs from more indexers are understood.** DrunkenSlug's NFO (HTML with `<br />`) and release-group lines such as `SUBTiTLES....: DE`, `Subtitle(s) : English` or numbered `Subs : 1: English` lists were not read; the stream list's enrichment also used `getnfo` on DrunkenSlug, which it does not support. An indexer answering "No such item" to an NFO request is no longer counted as a failing indexer.
- **Indexer MediaInfo is read correctly.** Frame sizes are classed by their full width as well as their height, so cinema crops such as `1920x800`, `1910x804` or `3840x1600` count as 1080p/2160p instead of unknown (about 1,300 treasure-maps and msgnews results a day lost their resolution score). MediaInfo codec IDs (`V_MPEG4/ISO/AVC`, `V_MPEGH/ISO/HEVC`, `V_AV1`, `avc1`, `hvc1`) map to the same codecs as release names, which removes treasure-maps' codec conflicts; frame rates drop the `fps` suffix; and treasure-maps' bare `tmdb` attribute is read as the TMDB id (it matched the catalogue in all 13,982 recent results).
- **A failed download is followed by the next good release, not a week's wait.** Each search uses one of the title's names in turn (original, canonical, aliases), and the releases found under one name are rarely returned under the next. After the best release failed, the next search used another name, found nothing and waited, so the other good releases were tried only when the rotation came back to the same name, about a week later (Sons of the Desert had 60 eligible releases and tried one a week). A targeted search now also re-evaluates the eligible releases a provider returned in the last 14 days, with every exclusion, block and attempt check unchanged.
- **A release's list line shows only what held it back.** Under each found release the workflow page showed the first failed rules, including preferences that only rank releases, so a correctly chosen 2160p release read "observed evidence does not satisfy the rule" twice (it did not match the 1080p and 720p preferences). Only failed required rules (and unknown ones on a held release) are shown now, named and in Danish.

- **Episodes are judged by their own runtime.** The check that excludes a video far shorter than expected (a fake, sample or cut-off release) used one runtime for a whole series, so real 12-minute episodes of a show TMDB lists at 30 minutes were excluded as fakes (The Garfield Show), and so were older episodes of shows whose format grew longer. A single-episode workflow is now judged by TMDB's runtime for that exact episode when it is shorter than the series runtime, matched by the episode ID in its frozen snapshot. Because release numbering can differ from TMDB's, the episode runtime only ever relaxes the check, never makes it stricter; without TMDB the series runtime is used as before. Movies and season packs are judged as before.
- **Release files with a colon in their name can be imported.** The path guard refused any file whose name contained a colon as if it were a Windows drive (`C:`), so AltMount output such as `Miraculous:.Tales.of.Ladybug….mkv` was reported as unavailable even though it was there (12 episodes waited in *needs attention*). Only a real drive prefix (a letter followed by a colon) is refused now; every other path check is unchanged.

## [0.1.0-beta.2] - 2026-11-04

The second public beta: `main` at `bb24c65`, database schema 55. Setup from scratch now happens on the website.

### Added

- **Seerr can be connected without `.env`.** When no `SEERR_*` values are set, the API starts Seerr intake from the enabled default Seerr connection saved on the website (its API key resolved like every connection secret, its webhook secret derived from `SECRET_ENCRYPTION_KEY`); a restart is needed once after saving it. The new **Webhook** button (`GET`/`POST /api/v1/settings/integrations/{id}/seerr-webhook`) points Seerr's webhook at Media Manager: Seerr sends a test notification with the new settings first and saves them only when this API answered it, then they are read back; other notification types and custom headers are kept and the authorization header is never returned. Seerr's test notification is now answered with 204 instead of being rejected as an invalid event. Environment configuration keeps working and takes precedence.

- **Setup from scratch happens on the website.** A new **Kom i gang** page (`/kom-i-gang`, also in the menu) lists every required step from `GET /api/v1/setup/status`, marks what is done and links to where each step is set up; the overview shows a banner until the required steps are done. **Indstillinger → Forbindelser** adds and edits Plex, AltMount and Seerr connections, saves their token, API key or login encrypted and tests them. **Kilder → Tilføj indexer** saves a Newznab indexer, its API key and limits and commissions it in one go; an indexer whose commissioning failed shows **Godkend** and **Nøgle**. **Biblioteker → Tilføj mappe** picks a Plex library, suggests the paths from the existing roots and offers the 4K edition. **Kvalitetsprofiler → Ny profil** starts from a preset or a copy and sets the required subtitle and audio languages; **Notifikationer → Tilføj** adds a webhook. Existing settings, profiles and roots are not changed by any of these forms.

- **Connections can be set up from the website.** A Plex token, an indexer API key, a Seerr API key or an AltMount login can now be saved with `PUT /api/v1/settings/integrations/{id}/secret` instead of editing `.env.integrations` and restarting: the value is stored AES-256-GCM encrypted and bound to its connection (migration 55), its `secret_ref` becomes `sealed:integration:<id>`, and no route ever returns it. Environment references keep working unchanged. The key is `SECRET_ENCRYPTION_KEY` (64 hex characters or a passphrase of at least 32 characters; the setup script and the Cosmos template generate it, and an existing OldBoys key is used when it is not set). New owner routes edit a Plex, AltMount or Seerr connection (`PATCH …/connection`), check that it works without changing anything (`POST …/check`), list a Plex connection's libraries (`GET …/plex-libraries`) and report what is still missing (`GET /api/v1/setup/status`).

- **A title can be kept in two editions: standard and 4K.** A library root now has an `edition` (`standard` or `4k`, migration 54), and a workflow takes its root's edition, so a movie or series can have one active workflow per edition. Each edition is searched, published, upgraded, repaired and reported to Seerr on its own: a 4K publication never replaces the standard file. A 4K edition only acquires releases that are clearly 2160p, and its downloaded file must be 4K wide or high, or the release is excluded (`resolution_mismatch`) and the next candidate is tried. Once a title has a 4K edition, its standard edition acquires at most 1080p; files already published are kept. A 4K root is never a default and only receives 4K requests: Seerr's 4K button (its 4K Radarr/Sonarr servers point at the new `/radarr4k` and `/sonarr4k` endpoints, which report only the 4K edition) or a manual add into the 4K root. Adopted files stay standard. The UI marks 4K roots and 4K workflows.

- **The owner can replace a published file that plays badly.** A file can play yet seek slowly when many of its Usenet articles must come from a backup provider; AltMount does not report it, so no sweep replaces it. `POST /api/v1/repairs` with the file's AltMount path opens an `owner_requested` repair (migration 53) that acquires a replacement exactly like a corrupted file's: the current release is excluded and the old file keeps playing until Plex confirms the new one. The System page labels it "Ønsket erstattet".

### Fixed

- **A downloaded file that is not a playable video is replaced automatically.** When ffprobe could read a file but found no valid media container (for example an MP4 without its moov atom), the workflow stopped in `output_inspection_failed` and waited for the owner, although no player could open the file. It is now a release failure (`no_playable_media`): that release is excluded and the next candidate is tried. A read error from the AltMount mount still raises attention. Production had a WWE Raw repair stuck this way.

- **Titles whose file AltMount removed are repaired.** When AltMount finds a file's Usenet articles missing during playback, its own repair moves the file aside and asks Radarr or Sonarr for a replacement. With Media Manager nothing replaced it and AltMount stopped reporting it as corrupted, so the Plex item pointed at nothing and never played again. The half-hourly repair sweep now also checks that every current publication's AltMount file still exists, and opens a replacement (`missing_file`, migration 52) for one that is missing on two sweeps in a row. Nothing is repaired while the mount is unavailable, when a file does not answer, or when more than 25 files and more than 2 % of publications vanish at once. Production had five such titles.

## [0.1.0-beta.1] - 2026-11-04

The first public beta: `main` at `0041902`, database schema 51. Everything Media Manager has gained since the project started is listed below.

### Changed

- **A cleaner public repository.** The README now explains what Media Manager does, how it works and how to install it, with screenshots of the new Danish UI made from invented demo data (`npm run screenshots` in `web/`). The detailed configuration and operations reference moved unchanged to [docs/operations/manual-install.md](docs/operations/manual-install.md), and the safety rules moved to [docs/architecture/acquisition-safety.md](docs/architecture/acquisition-safety.md). The Cosmos market screenshot shows the new UI. The unused GitLab pipeline is removed: the GitLab mirror has not been updated since 2026-09-15, and GitHub Actions is the only CI. The server's public address and Cosmos host name were removed from two evidence documents.

- **A new website, in Danish.** The owner UI is rebuilt from scratch in `web/` (Vite, React 19, TypeScript, Tailwind CSS 4) and replaces both the old console and the `/v2` preview. It is organised around what the owner does: *Oversigt* (what needs you, system status, the coming week), *Kræver handling* (every stuck item grouped by reason, with its actions), *Bibliotek* (posters, film/series, search) and a title page with season and episode status, *Tilføj*, *Anmodninger* (approve or decline Seerr requests), *Arbejde* (workflows by state, each with steps, searches and the releases found), *Kalender*, *Kilder* (indexer limits, use and pacing, editable), *Indstillinger* and *System* (health, background queue, backups, repairs, activity). Workflow buttons come from the server's `available_actions`, so the UI offers exactly what the server allows, explains what each action does, and asks before sending. It has light and dark themes, works on phones (bottom tab bar), meets WCAG AA contrast, and old English addresses redirect to the new pages. The production image now holds only the built files and a dependency-free Node server with a strict Content-Security-Policy (245 MB instead of about 375 MB, no `node_modules`). The Next/Vinext/Cloudflare/Drizzle template code, its unused components and its tests are removed. The pure logic and its tests moved to `web/src/lib`.

- **Viewer playback preparation moved into Media Manager.** `POST /api/v1/streaming/releases/{id}/prepare` (player token) fetches the chosen NZB and submits it to AltMount's stream endpoint with `ALTMOUNT_API_KEY` (category `nuvio`). It answers with only the prepared file's path on the read-only AltMount mount, so the Nuvio/Stremio addon no longer needs any AltMount credential. Dead releases answer 422, an expired choice 410, a deferred NZB request 503 and an unfinished preparation 504.

- **Danish stream lists appear at once.** A title with more than one page of OldBoys results still held the whole list for five seconds per extra page. The list now waits only for OldBoys' first page; the remaining pages (at most three more) are fetched in the background and included the next time the title is opened.

- **Stream lists no longer wait for an empty OldBoys page.** A stream list asked OldBoys for the next results page until one came back empty, and OldBoys allows one request every five seconds, so a title with fewer than 25 OldBoys results still waited about five extra seconds, and one with 26-50 about ten. Per-provider timing logs showed every Newznab indexer answering in under a second while OldBoys took 5.7-21.5 s. Paging now stops after the first page shorter than a full page (25 rows); no result is lost.

- **Stream lists load faster.** A stream list asks every indexer at once, but it shared the four global in-flight request slots with background searches, so ten indexers were asked in two or three rounds (6-11 s for a new title in production). Viewer stream lists now have their own pool of 16 slots. Each indexer still gets one request at a time, at least its minimum interval apart, within its query budget.

- **Stream lists survive a Media Manager restart.** Release choices behind the addon's stream list lived only in memory, so after every deploy a list the player still showed answered "release choice expired" until the viewer reopened the title. Choices are now also stored in `streaming_choices` (migration 51) for their six hours. A row holds no credential: the indexer id and a fingerprint of its configuration, the release's native id and title, and the sanitized locator reference. Editing or disabling the indexer still invalidates its open lists, and a failed database write leaves the list working in memory as before.

- **`media-manager prune-observations`** removes stored release observations that are exact repeats of an earlier, kept copy and that nothing refers to, archiving every removed row first. It makes backups (and so deploys) much faster; see the runbook.

### Fixed

- **Episode titles written `S01.E02` are read as that episode, not a season pack.** Release titles with a separator between season and episode (`S01.E02`, `S01 E02`, `S07_E02`; 666 distinct candidate titles in production) only matched the season token, so they were classified as season packs. The addon's S01E01 stream list therefore also offered single releases of E02–E06, and library acquisition could treat such an episode as a pack. The title parser and the OldBoys stream matcher now accept one separator; ranges such as `S01.E01-E03` stay season packs.

- **Worker panic logs no longer print the panic value.** A recovered handler panic was logged with `fmt.Sprint(recovered)`, so a panic message or error carrying request, provider or credential data could reach the logs, while persisted failures only ever store safe codes. The log now records the event type and ID, the panic value's type, its validated safe code when it is a coded error, and a stack trace bounded to 16 KiB. The event is still retried as `handler_panicked`. A test panics with a sentinel secret as a string, an error, a coded error and a struct and asserts it never reaches the log.

- **Indexer-reported audio languages now count as audio evidence.** NZBgeek, Nzb.life, msgnews and treasure-maps send the audio track languages of a release in the Newznab `language` attribute (filled from the release's MediaInfo; subtitles go in `subs`), but Media Manager only stored it as a raw `language` fact. A profile that requires Danish audio therefore held MULTi releases whose name does not say "Danish" even when the indexer listed a Danish track: in the seven days before the fix 1,651 releases had an indexer-reported Danish audio track and none of them reached the audio check. The attribute now also produces `audio_languages` (observed), so those releases satisfy required Danish audio and a required-Danish subtitle-or-audio profile, and releases whose reported tracks lack Danish are rejected instead of downloaded and inspected. Nzb.life's `audio` attribute, which holds the same language list, is read as languages instead of an audio codec; msgnews' `audio` values such as `E-AC-3 6` are split into codec and channel count. Regional tags (`en-US`, `bg-BG`) collapse to the language.

- **Waiting titles no longer spend the indexers' daily budgets.** A targeted search that found nothing backed off from 30 minutes to at most 12 hours, so the roughly 2,000 waiting titles (mostly episodes of older series) were searched on every indexer twice a day forever: about 3,000 queries per indexer per day, almost all empty, which left five indexers with no background budget. The backoff now keeps doubling to at most a week; titles from this year or last year stop at a day, and new episodes still start at 30 minutes because their workflows are only created after the air date. Recovery rescans that were cut short by pacing or an exhausted budget waited only for the next pacing slot, so about 930 titles rescanned every few minutes (about 60,000 runs a day); they now wait at least two hours.

- **Streaming search accepts a TMDB id when a title has no IMDb id.** `POST /api/v1/streaming/search` required `imdb_id`, so titles TMDB has no IMDb link for (common for new Danish series) could not be searched from the addon. `tmdb_id` is now accepted when `imdb_id` is empty and is searched as a verified TMDB identity; an IMDb id still takes precedence.

- **The deployment broker accepts the current Verify runner layout.** Verify runs `frontend` and `browser` on GitHub-hosted runners, but the broker still required every job to run on `media-manager-vps`, so it rejected the successful evidence for current `main` (confirmed against the real jobs of Verify run 41235746613). The broker now checks an explicit per-job placement: `frontend`/`browser` must be GitHub-hosted `ubuntu-24.04` (hosted runner name and group, exact label set, no `self-hosted` label), and `backend`/`containers`/`publish` must be the VPS runner. Missing runner evidence, skipped or duplicated required jobs, other self-hosted runners and image-building jobs on hosted runners are all rejected. Broker tests now use the real jobs-API shape, and a contract test fails if `verify.yml` and the broker's placement disagree. The installed broker is root-owned and changes only when the owner reinstalls it (`sudo bash deploy/github/install-host-services.sh`).

- **The profile editor no longer drops hard quality gates.** A Balanced preset's preference ladders looked like "Best available" to the editor, so saving the profile for any reason replaced every `resolution` and `audio_codec` rule and removed a required resolution or audio-codec gate; the other three presets lost their five-rung resolution ladder the same way, and a multi-value required resolution was narrowed to its first value. The editor now models a required gate and a preference separately ("Required resolution", "Resolution preference", "Required audio codec", "Audio preference"), shows both for the effective profile, and edits only what the owner changed: an unchanged choice leaves the stored rules byte-for-byte alone, and removing or replacing a gate is an explicit choice. A preset's source ladder is kept until a source is picked. The form is also bound to the policy version it was opened on, so an edit that predates a preset application is refused instead of overwriting it.

- **Profile edits are optimistic on the server.** `PATCH /api/v1/settings/quality-profiles/{id}` ignored the `policy_version` it was sent and always wrote over the stored policy, so an editor that had read an older version could silently remove newer required rules (confirmed against the store before the fix). `policy_version` is now the version the editor read and is required (`400 invalid_request` without it); `Store.UpdateQualityProfile` compares it under the row lock before any write, including the default-profile flip, and a stale version is `409 quality_profile_changed` with nothing written. The UI already sent the version it opened the form on and now re-reads the profile after a refused save. Scripted callers must send the `policy_version` they read, as the preset endpoint already required.

- **Usenet newsgroups are no longer presented as release groups.** Newznab's `group` attribute is "NNTP Group(s)" (for example `a.b.group, a.b.teevee`); the release group is a different attribute (`team`). The Release Groups screen read `group` as the release group, so the previous fix made newsgroups appear as groups. It now counts release groups only from a `release_group` fact, which the adapter does not produce yet, and lists newsgroups (split on commas, case-folded, counted once per newsgroup) in their own table. The adapter itself is unchanged.

- **Release Groups reads the stored fact array.** The screen read `facts.group` from `normalized_facts`, which the store writes as an array of `{name, values, state}`, so every candidate counted as "Unknown". It now reads the array, keeps unknown evidence in "Unknown", and counts conflicting or multi-valued evidence under "Conflicting evidence" instead of attributing it to one group.

- **The dry-run limitations describe what is replayed.** They now say workflow release exclusions, including exact-title subtitle exclusions, are replayed, and that indexer-wide checks (an open-round HTTP 401/403 denial skips the whole indexer at selection time) are not fully replayed.

- **Cosmos routes are host-bound and owner-only.** The `/api`, `/health` and UI routes no longer use `useHost:false`; all three now carry the intended Media Manager hostname and require a Cosmos admin/owner (`AdminOnly:true`). Cosmos 0.23.4 only registers a host matcher when `UseHost` is true, so the previous API and health routes could match on another Cosmos app's hostname; the API route's server-side owner bearer injection would then make the shared API reachable to any signed-in Cosmos user. The API and health paths still take precedence over the UI catch-all on the intended host. A disposable install and cross-host validation remain required before this is treated as live-verified. This changes the install template only; already-installed Cosmos routes, including production, need the same manual `UseHost=true`/`AdminOnly=true` correction before they inherit the fix.

- **Known dependency advisories are patched.** The UI now uses Next.js 16.4.3, Zod 4.6.7, Vite 8.3.5 and the current Cloudflare Vite/Wrangler toolchain, with patched pins for `sharp`, `source-map-js`, `undici` and `fast-uri`. The previous graph had two critical and seven high GitHub advisories; `npm audit` and `npm audit --omit=dev` now report zero. The audit and residual image-optimizer risk are recorded in the 2026-10-30 dependency audit. No API or acquisition behavior changed.

- **Cosmos installs preserve AltMount FUSE propagation and read-only mounting.** The market template keeps the Cosmos-wizard-compatible lowercase volume keys (`type`, `source`, `target`, `readOnly`) and adds `bindOptions.propagation: rslave` on the AltMount parent. Docker's API decoder accepts those keys case-insensitively, while the Cosmos wizard requires lowercase `source`; the previous uppercase `Source` shape crashed the market wizard. The parent bind is read-only and propagation lets an AltMount restart reach the running API. This only protects output that AltMount itself exposes read-only: the owner must enable AltMount's `fuse.read_only` and expose the parent through a shared host mount. A CI static test locks the wizard-compatible shape, propagation, route targets/authentication, writable library mounts, integer healthcheck units and documented amd64 architecture. A live wizard/FUSE-remount check has not yet been performed.

- **Partial searches retry only incomplete indexers.** A budget- or pacing-deferred provider no longer causes every earlier successful provider to be queried again on the next partial attempt. Schema 50 adds `search_partial_retries`, a durable state keyed by workflow, acquisition round, targeted/recovery mode and a full search-intent fingerprint. Completion records both candidate IDs and immutable observation IDs; a candidate whose observation pointer has moved invalidates the chain instead of silently reusing different evidence. Successful empty responses are recorded explicitly. A full/complete search closes the state so a later discovery cycle queries every provider again. An owner search supersedes an older automatic continuation: the continuation cannot reuse completed-provider evidence against a pending owner request. State expires after seven days, the existing hourly maintenance pass removes expired rows, and changes to policy, metadata, episode mapping, query rotation, provider plan/configuration or capability profile invalidate it.

- **Release Intelligence uses candidate last-seen time.** Semantic observation reuse keeps the immutable evidence timestamp at the original poll while `release_candidates.last_observed_at` advances. The release feed now orders by `last_observed_at` (with candidate ID as the tie-breaker), returns both `observed_at` and `last_observed_at`, and labels the UI columns **Last seen** and **Evidence**. Schema 49 adds the matching `release_candidates(last_observed_at DESC,id ASC)` read-model index. The migration runner executes migrations in transactions, so this is a normal transactional index build rather than `CREATE INDEX CONCURRENTLY`; it can briefly block writes during a future deployment.

- **Repeated provider polls reuse semantically unchanged observations.** Search persistence now compares the candidate's current immutable observation with the newly evaluated evidence and ignores only volatile fetch/processing `observed_at` timestamps. Provider raw fields (including publication timestamps), fact values, states, evidence indices, title, operation, parse version and problems still create a new version. `release_candidates.last_observed_at` continues to record freshness, so an unchanged poll does not imply the provider was not checked. This prevents normal polling from growing `release_observations` while preserving held-candidate and OldBoys idempotence, audit history and acquisition behavior.

- **Re-scored held candidates no longer collide on the observation primary key and derived evidence is stable.** A held observation is re-evaluated when a frozen episode mapping becomes available. If its inferred facts changed, persistence tried to insert the existing observation UUID again and PostgreSQL rejected the search transaction. Changed observations now become new immutable `release_observations` versions while the candidate keeps its stable identity and the old evidence remains intact. Episode-numbering and OldBoys binding/range facts are rebuilt deterministically from the original evidence, so repeated unchanged evaluations do not accumulate duplicate derived facts or insert another version; a genuinely changed mapping creates exactly one new version. This fixes the production `release_observations_pkey` retry loop without changing eligibility, language, quality, attempt or publication rules.

### Added

- **Explainable release decisions.** Persisted policy decisions now carry additive `rule_kind`, `category` and `evidence_state` metadata, and the release read models return a deterministic `decision_explanation` with every stored reason and the currently linked observation's evidence. The explanation distinguishes hard requirements, quality preferences, resolution/codec, dynamic range, audio codec, Danish language, identity, upgrade and exclusion reasons. Unknown evidence stays `unknown`; legacy decisions without metadata never have their rule kind guessed; a missing category is derived deterministically from the stored rule and fact names. Verdicts, scores, ranking and selection behavior are unchanged.

- **Evidence explorer labels unrecorded state honestly.** When a candidate has no structured decision evidence, the explorer reads the raw stored facts: a fact array keeps each fact's own state and never produces index-numbered or nameless rows, and the legacy object shape, which stores no state, is shown as "Not recorded" instead of "Unknown".

- **Soft quality-profile presets.** Balanced, Maximum quality, Storage efficient and Compatibility first presets replace only preferred rules for their managed facts. Required rules, scope, identity gates, required languages and unrelated preferences are preserved. Applying a preset uses an expected policy version and a locked policy-only write, so a concurrent profile edit is rejected rather than silently overwritten; existing acquisition rounds keep their snapshotted policy until the owner applies it.

- **Read-only release dry run.** `GET /api/v1/workflows/{id}/candidates/dry-run` replays stored candidates through the same evaluator as the worker, returns the ranked list, best eligible replacement, per-candidate explanation, policy source, provenance and truncation state. It never searches, downloads, submits to AltMount, publishes or changes a block/exclusion. Novelty and final-selection gates are explicitly not re-applied.

- **AGPL-3.0-only licensing.** The owner selected GNU AGPL v3 only. The unmodified license text, SPDX metadata in `package.json`, image license labels and bundled license/notice files, third-party notices, README and Cosmos wording, and owner-console license/source links are now consistent. No third-party component was relicensed; sharp/libvips LGPL notices and bundled font/CSS notices remain in force. The release still requires an owner/legal chain-of-title review because the repository has no CLA or copyright-assignment document.

- **Release installation and encrypted-backup recovery path.** `compose.release.yaml` installs an immutable API/UI image pair without a local source build, and fails closed if either image reference is missing. `media-manager backup-decrypt` validates and decrypts an authenticated `.mmbackup` artifact into a PostgreSQL custom dump for the fresh-database restore procedure. Version/image identity, supported platform, schema-50 deployment, license decision and release readiness are documented under `docs/releases`, `docs/operations` and `docs/status`. No release tag has been created.

- **Large owner lists load in explicit server pages.** Workflows, Wanted, managed files and Seerr requests no longer stop at the first 300-record window. The UI starts with a bounded page and offers **Load more** using the exact server offset; the managed-files API now accepts `offset` as well as `limit`, and invalid values return `422` instead of being silently normalized. Append operations deduplicate by the stable workflow/file/request identity, so stable data cannot produce duplicate rows; Wanted adds the workflow ID as a unique tie-breaker for equal state/timestamps. A refresh aborts an in-flight **Load more**, ignores its stale response, and on a failed first page clears the old snapshot and refuses to append against its offset. Wanted fetches exact workflow context for loaded rows outside the first 300-workflow hint, so old attention rows keep their candidate/actions instead of disappearing. Initial page loads stay small, and auto-refresh pauses after the owner has loaded more than one page so a background tick cannot silently discard later pages. Filters, counts and empty-state copy remain scoped to the records currently loaded, and the footer states how many records are loaded and whether more are available. Library joins cap each source at 10,000 records and show a visible partial-view notice with the loaded count rather than failing the whole Movies/Series screen.

- **Read-model indexes (schema 48).** Production-sized `/api/v1/requests` and `/api/v1/intelligence/releases` reads fell from about 15 seconds and 36 seconds to about 0.3 seconds and 0.08 seconds. Schema 48 adds indexes for the newest search run per workflow and for recent release observations/candidates; no API or data semantics change. The existing live acceptance suite now passes all 135 checks against the production data model.

- **Cosmos market distribution.** The publish job now also tags `latest` and makes the public GHCR packages pullable for the Cosmos market. The Media Manager market listing and install template live in [Media-manager52/Media-manager](https://github.com/Media-manager52/Media-manager) (`deploy/cosmos`); its images come from `ghcr.io/media-manager52/media-manager-{api,ui}:latest` in the new GitHub project. The custom source is live now, and the built-in store submission is [PR #336](https://github.com/azukaar/cosmos-servapps-official/pull/336).

- **Cosmos Cloud setup for a new owner.** `./scripts/setup-cosmos.sh` asks for the library folders, AltMount parent, shared Docker network, Cosmos public origin, optional container names, and optional Plex/Newznab/TMDB secrets. It writes mode-600 `.env`/`.env.integrations`, generates the database/owner/backup/OldBoys/Servarr secrets, pins `COMPOSE_PROJECT_NAME=media-manager` so the Cosmos targets `media-manager-api-1`/`media-manager-ui-1` stay valid, creates and joins the shared network, validates Compose, builds and starts the stack, waits for the API, and prints the three Cosmos routes to add. It does not modify Cosmos itself. The friend-facing [`docs/getting-started.md`](docs/getting-started.md) covers the Cosmos edge and routes, AltMount/Plex/indexer/metadata/root/profile setup, folder permissions, updates, backups, security and troubleshooting. `./scripts/make-share-bundle.sh` produces a tracked-source tarball without `.env`, media, runtime data or Git history. The Cosmos-only public architecture and the GitHub VPS deployment remain the supported production path.

- Title pages show the latest workflow's **Search evidence**: each persisted search run, its mode/state, the number of new candidates, and every planned indexer's outcome (succeeded, deferred with the retry time, failed, or not asked) with the safe reason code. It is a read-only view of persisted evidence and never contacts an indexer.

- A **Problems** page groups owner-actionable conditions instead of making the owner read raw logs: workflows needing attention, retrying worker events, failing integrations, failed backups and off-site copies, notification failures, repairs needing attention, schema/database state and low disk space. Repeats collapse to one row with a count and the latest detail; each row links to the owning screen. `GET /api/v1/problems` is the read model. A **Copy for support** / **Download text** bundle includes version, schema, grouped problems, component state, recent backups and queue counts, with token/authorization/password patterns redacted. The feed is derived from persisted state and disappears when the cause is fixed; it writes nothing.

- Encrypted backups can be copied off the server. Set `BACKUP_OFFSITE_KIND` to `s3` (path-style S3-compatible storage) or `webdav`; after the local backup passes its isolated restore verification, Media Manager uploads the already-encrypted `.mmbackup` artifact, never a plaintext dump. The `/system/backups` screen shows the destination, each verified backup's copy state and error, and a retry action. A failed copy leaves the verified local backup intact. `GET /api/v1/backups/{id}/download` falls back to the off-site object when the local file is gone and verifies the recorded size and SHA-256 before serving it. Credentials stay in `.env.integrations` (or `*_FILE`); the destination path is validated against traversal and unsafe characters.

- Self-repair of broken published files. Every 30 minutes Media Manager reads AltMount's list of corrupted files (Usenet articles disappeared, so playback fails). For each one it published, it acquires a replacement for exactly that movie or episode (an episode inside a season pack gets its own episode workflow), rejects the broken release, does not require the replacement to beat the broken file, and retires the broken link once Plex confirms the replacement. Older content (library symlinks Media Manager did not publish, in any folder of a library root's Plex library) is identified through Plex: the title is catalogued from TMDB when unknown, an episode is repaired only when Plex and TMDB agree on its air date, and after confirmation only a symlink that still points at the corrupted file is removed. AltMount content is never modified. `GET /api/v1/repairs` lists repairs (`open`, `repaired`, or `needs_attention` with the reason, for example a file covering several episodes). Schema 45 adds `altmount_repairs`. AltMount's own repair needs Radarr/Sonarr, which this stack does not run.

### Changed

- **More AltMount archive failures now exclude the release and try another candidate.** Clear release-attributable failures such as `no valid files found in RAR archive`, password-protected/listing-less 7z archives, `no valid first 7zip part`, and `incomplete NZB data` are classified as archive/release failures instead of owner-only AltMount attention. Genuine provider/filesystem errors (timeouts, permissions, sockets) still stay infrastructure attention.
- **The owner-attention bell now loads the complete attention read model.** The shell previously loaded only the newest 300 active workflows, so 108 waiting workflows with a ready release never reached the bell. A dedicated `/api/v1/workflows?attention=true` page load now supplies all owner-decision rows; the existing wanted feed still supplies the per-title detail. The bell and sidebar badge therefore agree with `/api/v1/problems` and `/api/v1/dashboard`.
- **An unresponsive AltMount file now becomes visible attention after 24 hours.** `ErrSourceUnresponsive` deferrals keep their durable outbox attempt count instead of being reset, and after 144 ten-minute deferrals the job raises `output_inspection_failed` with an owner-review detail. Ordinary mount/pacing deferrals keep the old reset behaviour so a transient outage does not count as a release or file failure; the queue can now show the retrying unresponsive event.
- **The ID-only dated-release alternate is limited to recent targets.** A date/year-named workflow only drops season/episode filters when its selected air date is within 180 days. Old seasons keep the scoped request, so Raw's 2025/old-season scans no longer spend half their requests fetching and storing hundreds of 2026 candidates that cannot match.
- **A search re-evaluates stored held candidates when a date mapping is available.** Newly available frozen episode facts now re-score existing observations with the same policy, identity, exclusion and upgrade rules, so exact matches observed before the date-mapping fix are no longer held forever just because indexers no longer return them. No provider call or duplicate candidate is created.
- **`/api/v1/wanted` is paged and no longer silently truncates.** It accepts `offset`, validates `limit` 1–500 (default 300), and returns `limit`/`offset` metadata; `limit=5000` now returns `422 invalid_limit` instead of a silent 300-row response.
- **Date/year-named television releases now map from the selected season's frozen snapshot (2026-10-27).** `WorkflowEpisodeNumbering` no longer requires every catalogue season to have a workflow. It still requires every available frozen season to have a distinct air year, and each selected snapshot keeps exact episode keys; preempted gaps are allowed so a dated release such as `WWE.Monday.Night.Raw.2025.07.21...` maps to S33E29 instead of being held as unknown. Fixes long-running daily/weekly shows (Raw has 34 catalogue seasons but only a subset of season workflows) consuming search budget on exact matches. Verified against the production Raw S33E29 workflow.
- **The Problems feed and Dashboard attention count now use one predicate.** `GET /api/v1/problems` includes blocked, quarantined, transport-unknown and waiting-with-ready-discovery workflows, so the feed's workflow counts add up to the Dashboard's `needs_attention` count (205 on 2026-10-27) instead of omitting 108 rows.
- **Workflow listing can be paged and filtered by attention.** `GET /api/v1/workflows` accepts `offset`, `state` and `attention=true`; `attention=true` lists exactly the owner-decision rows behind the Dashboard count. Limits above 500 now return `422 invalid_limit` instead of silently returning 100 rows.
- **An ffprobe timeout is retried, not turned into owner attention.** A probe deadline now returns the existing `ErrSourceUnresponsive` deferral, so the same AltMount job is inspected again later (`altmount_output_unresponsive`) instead of parking the workflow as `output_inspection_failed` for a slow file.
- **The read-only AI inspector is actually restricted to read operations.** It now builds its allowlist from the live OpenAPI `x-mm-effect: read` operations, refuses provider GETs, backup downloads/off-site copies, notification destinations and the Seerr webhook, rejects doubled/encoded separators and dot segments, and never follows upstream redirects. It reloads the owner token after a `401` and fixes file logging in the ES module. Documented with a paste-ready review prompt.
- The Overview date is formatted in UTC on both server and browser. The server previously rendered the previous day while a browser in another timezone rendered the current day, which caused a React hydration error on `/` and prevented the live screen from settling.
- A stopped or unreachable PostgreSQL database now returns `503 database_unavailable` from owner read endpoints instead of a misleading `500`. `/health/ready` already reported the correct 503. The live browser acceptance suite now waits for loading placeholders instead of `networkidle`, because the console intentionally polls persisted state.

- Output inspection now rejects a file that is far shorter than the movie or episode it claims to be. After the existing bounded ffprobe pass, each selected video's duration is compared with the title's TMDB runtime: under half the expected length is a fake, sample or truncated download, so the exact release is excluded as `release_incomplete` and the next candidate is tried. A season pack fails on its short file instead of publishing a broken episode. Unknown runtimes only reject a movie under 10 minutes or an episode under 3 minutes; titles whose expected runtime is under 12 minutes, season-zero specials and files whose duration cannot be read are never judged. No extra probe or provider call is made.

- One stuck task can no longer stop Media Manager's background work. The worker handles one event at a time, and on 2026-10-17 a read blocked inside the AltMount mount (a FUSE read no timeout can interrupt) held it for two hours: no searches, downloads, publications, repairs or Seerr updates. Each handler now runs under a time limit (30 minutes, 3 hours for backups). Past it, the handler is cancelled; if it still does not return within 30 seconds it is abandoned, its event is retried 10 minutes later, and the worker moves on. A panicking handler is retried instead of stopping the process. Opening and sampling a media file for inspection is bounded by the probe timeout: a file that does not answer is inspected again 10 minutes later (`altmount_output_unresponsive`). It is never treated as a bad release, and ffprobe output pipes no longer keep a killed probe waiting.

- Quality profiles can require **audio** languages (`required_audio_languages`, the "Required audio languages" field in Settings → Quality profiles). A profile requiring Danish audio accepts only a Danish dub: subtitles do not count. Release selection holds a release until its name shows Danish audio (`DKaudio`, `DANISH.DUB`, `Dansk.Tale`, or a bare `DANISH`/`DANSK` tag that does not also say subtitles), and output inspection fails any file without a Danish-tagged audio track, so the next release is tried. A tagged audio track in another language beats a name hint. A title made in the required language needs no tag: its releases are accepted and its untagged audio track counts as that language. Seerr's Auto route sends kids titles to a profile requiring Danish audio when one exists.

- Existing files in a library that requires an audio language are upgraded by themselves. The 30-minute repair sweep asks Plex which files lack the language (`audioLanguage!=dan`) and opens an upgrade for each, through the same machinery as broken-file repairs (`GET /api/v1/repairs` now reports `reason` and `retry_after`). The old file keeps playing until Plex confirms the dub. Upgrades are paced: at most 40 search at a time, 10 new per sweep, movies first. One that finds nothing in 7 days is closed as `not_found`, and its file is retried after 60 days. Titles made in the required language are `skipped`, and only AltMount symlinks are ever replaced. Schema 46 adds `reason`, `created_workflow` and `retry_after` to `altmount_repairs`.

- A Seerr request for a season TMDB does not list (for example a newer season only TheTVDB knows) no longer fails its intake forever. Seerr answers HTTP 500 for such a season; intake now skips the lookup, and an actionable season without an episode list is reported as needing attention, naming the season. Request 368 had retried 3,500 times since 2026-10-07.

- A required language (for example Danish) is now satisfied by a subtitle **or an audio track** in that language: a Danish dub needs no Danish subtitles. Output inspection checks audio-track languages next to subtitles, release selection treats explicit Danish-audio names (`DKaudio`, `DANISH.DUB`, `Dansk.Tale`) as positive evidence, and an already published dub is not treated as missing the language when looking for upgrades. A bare `DANISH` tag stays unknown, as before.

- Moving a title to another library (`POST /api/v1/workflows/{id}/relocate-links`) now moves its published subtitle sidecars too (only "verified" ones moved before, so relocated titles lost their Danish subtitles in Plex), keeps the scheduled search of a waiting workflow (relocation bumps the revision and the pending search used to be dropped as stale), and also accepts open workflows that have nothing published yet, so the waiting episodes of a moved series publish into the new library. New `PATCH /api/v1/settings/library-roots/{id}` makes a root the default for its media kind or disables a root that nothing uses any more.

- An AltMount restart or FUSE remount no longer leaves the API with a dead mount. Compose binds the directory containing AltMount's mount point (`ALTMOUNT_HOST_PARENT_PATH`, default `/mnt`) read-only at `/mnt` with `rslave` propagation instead of binding the mount point itself, so a new mount reaches the running API. `ALTMOUNT_HOST_PATH` is no longer used. While the read-only root is unreadable, AltMount reconciles and output inspection wait and retry (`altmount_mount_unavailable`) instead of failing workflows as `altmount_output_unavailable` or `output_inspection_failed`; no release is excluded for a mount outage. System health reports each AltMount output mount, and the Overview tile and sidebar warn when it is unavailable. AltMount companion patches fix the crash behind the 2026-10-06 outage (a race in the AES decrypt reader), keep the mount up when any single FUSE request panics, and add a read-only kernel mount. On 2026-10-06 a dead bind failed 118 workflows over eleven days.

- Acquisition budgets are configurable at startup: one–six attempts per new round (default two) and one–twelve retained failed outputs (default four). Schema 43 widens slot constraints without rewriting historical limits; UI and owner recovery use the configured budgets. Failed outputs, exact exclusions and provider pacing stay enforced.

- The Compose API container explicitly disables IPv6 so indexer requests use the host's IPv4 egress identity even if its external Docker network later enables IPv6. Per-provider pacing, budgets, redirect pinning, and credential boundaries remain unchanged. Other containers and host IPv6 are unaffected.

### Added

- Workflows offers “Retry access-rejected release” after provider access is repaired. The owner confirms the exact selected release and workflow revision; only pre-submission HTTP 401/403 exclusions in the existing open round can be lifted, including the exact historical failure messages from before schema 41. The action preserves the original rejection in audit history and queues normal paced retrieval without searching or opening a round. Payload, output, owner-block, policy, retained-output and submission guards remain in force.

- Read-only console screens now keep themselves current. Overview, Library, Requests, Wanted, Calendar, component health, tasks, and title pages re-read Media Manager's persisted state every 15 seconds (Workflows every 8), pausing in a background tab and catching up when it is visible again, so download progress and request decisions show without pressing Refresh. Form and settings screens stay manual.
- The Requests page follows Seerr's own state for requests intake saw before approval: "Awaiting approval" while pending (still under Needs attention), "Approved in Seerr" once approved (active, not success, until intake admits it), and "Declined" once declined, which no longer counts as needing attention.
- Owner actions in the console: Approve and Decline for Seerr requests that are still pending there (the decision is made in Seerr, audited, and followed by normal intake; declining asks first), and "Re-check Plex" for titles whose Plex confirmation timed out, which re-queues the existing exact-path confirmation for each of them within its retry limit and never requests a library-wide scan.
- Real download progress and per-episode detail in the owner console. Media Manager now keeps the percentage and stage AltMount reports for the in-flight attempt (schema 42) and shows it as "AltMount 74%"; nothing is estimated, and no percentage is shown when AltMount reports none. TV title pages list every expected episode with its air date and status (acquired, acquiring, needs attention, not yet acquired, unaired), and the Overview core tile shows API uptime from the new `started_at` system-info field.
- An owner-console redesign: a dark indigo palette with the Inter typeface bundled locally, a regrouped sidebar (Overview, Library, Intake, Operations, Sources, Settings, System, Advanced) with search and a live system-status chip, and rebuilt Overview, Movies, TV Shows, title, Wanted, Requests, and Workflows pages. Attention items now explain in plain language what happened, whether Media Manager retries on its own, and what the owner can do; progress is shown as an eight-step stage stepper driven only by persisted state. The backend and API are unchanged.
- A redesigned owner console. Every screen now colours itself through semantic design tokens with a dark (default) and a light theme, selectable per browser as dark, light, or system and applied before first paint. The shell gains an icon-collapsible sidebar with live attention and active-work counts, breadcrumbs, an attention bell that shows its count before opening, and a mobile tab bar; movie and series pages become a hero with Overview, Seasons, Workflows, and Files tabs. Geist fonts are bundled locally, so no font CDN is contacted.
- A browser route tour that visits every route in the dark and light themes and on mobile, asserting no console errors, no unexpected requests, no horizontal overflow, and no serious accessibility violations; GitHub Actions now runs the browser suite alongside GitLab CI.
- Seerr sees a single root folder, `/srv/media/Auto`, from Media Manager's Radarr/Sonarr API. Media Manager routes Auto requests from metadata: kids content to `Børn Film`/`Børn Serier` with the profile that has no required subtitles, documentaries to `Dokumentar`/`Dokumentar Serie`, Christmas titles to `Julefilm`/`Julekalender`, Danish originals to `Danske Film`/`Dansk Tv-Serier`, and everything else to the kind's default root. A missing themed root falls back to the default root; requests carrying an explicit legacy root keep their existing routing.
- A Seerr request for a movie or season that is already Plex-confirmed attaches to the existing workflow and queues the Seerr availability sync instead of downloading it again (delivery outcome `already_available`); mixed requests create workflows only for the missing seasons.
- `POST /api/v1/workflows/{id}/relocate-links` moves a published workflow's current Plex-facing links and verified subtitle companions to another enabled library root of the same media kind, updating `library_links.root_id`, the workflow root, and an audit event (`library.links_relocated`). Link targets and AltMount content are never touched, destinations are never overwritten, and a partially applied move is completed by a rerun. It exists so a movie published into the wrong Plex folder (for example before Seerr root routing existed) can be corrected without re-downloading.
- `POST /api/v1/workflows/{id}/acquisition-rounds/from-known` opens one two-slot round from releases already observed and judged eligible under the profile's current policy, ordered by explicit Danish-subtitle evidence, then a Danish/Nordic title marker, then score, and selects the best known candidate directly. It unblocks the 23 workflows that used both attempts and were waiting for a genuinely new post while untried eligible releases (6 with explicit `da`) sat known.
- `POST /api/v1/workflows/{id}/revive-rejected-archives` revives archive releases the pre-flight screen refused before AltMount ever saw them (60 exclusions), removing their attempt markers, package guards, and exclusion rows with an audit event; queue-time archive failures stay excluded.
- A completed season that is entirely missing but whose searches have only ever observed episode releases (no season pack) now dispatches per-episode acquisition through the existing airing path, because Danish TV is posted per episode. This unblocks Forbrydelser der rystede Danmark, Extreme Makeover, Rivalerne, and Reacher.
- A Radarr/Sonarr-compatible API (`/radarr/api/v3`, `/sonarr/api/v3`, guarded by `SERVARR_API_KEY`) so Seerr can use Media Manager as its only server: it exposes Media Manager's library roots and quality profiles, acknowledges adds without creating a second catalog, and reports Plex-confirmed availability for scans. Existing requests keep working through the Seerr root-folder routes.
- Seerr request routing: the service root folder and profile chosen in Seerr are persisted as request provenance and resolved through owner-created mappings in Settings → Connections; an unmapped folder pauses the request with an exact reason instead of publishing into the wrong library, and saving a mapping requeues paused requests immediately.
- A complete documentation set under `docs/` (onboarding, architecture, operations, reference, status, archive) with an index, package-level Go doc comments for every package, and a `docs:check` link/anchor validator wired into CI.
- A loopback-only authenticated gateway smoke helper that prompts securely without storing the owner password.
- A credential-safe live Playwright acceptance suite for every deployed route across desktop, tablet, and mobile viewports.
- Movie and exact TV season-pack creation acceptance coverage across the live read-only form, browser request payload, owner HTTP API, and isolated PostgreSQL lifecycle.
- A responsive TV Shows library with real series metadata, season-level workflow/file state, filters, selection, and exact series-detail navigation.
- A concise repository code map and local movie-library benchmark for developer and AI-assisted maintenance.
- Owner-only live screens for library, workflows, wanted media, files, sources, settings, health, audit history, adoption review, and release evidence.
- Seerr discovery and intake with exact provider identities and immutable TV-season expectations.
- Provider-aware Newznab commissioning, conservative persisted budgets, request pacing, exact release selection, and Prowlarr backup import.
- AltMount submission, ambiguous-result reconciliation, bounded completed-output inspection, and retained owner-visible failures.
- Complete-season pack acquisition as one job with exact episode coverage.
- Required and preferred subtitle-language policy, canonical Danish `da` normalization, embedded and strict sidecar inspection, and two bounded acquisition attempts.
- Plex-safe managed symlink publication, generation-linked subtitle companions, exact identity/path verification, safe upgrades, and rollback support.
- Direct TMDB, TheTVDB, and Simkl metadata enrichment with persisted provenance.
- Reviewed existing-library adoption, cross-root execution, reversible retention, collections, import lists, notifications, and verified database backups.
- Dense responsive movie library with persisted metadata, real filters, pagination, selected-item inspection, and keyboard operation.
- Local Playwright and axe browser coverage for desktop, mobile, accessibility, interactions, and unexpected-network blocking.
- GitLab CI verification for the frontend, browser suite, and PostgreSQL-backed Go race tests.

### Changed

- Danish subtitles remain **required** for foreign content on the two `Best Available Danish Subs` quality profiles (`required_subtitle_languages: ["da"]`); a same-day experiment that relaxed them to preferred was reverted at owner direction before any relaxed-policy output was verified or published. Output verification enforces the union of the attempt's round snapshot and the profile's current required languages, so a later tightening also applies to a job already in flight. Danish-original routing is unchanged.
- AltMount packages are screened before submission: an NZB whose manifest contains only archive sets, ISO/DVD structures, or other non-playable containers is rejected without an upload. AltMount queue failures caused by archives, unplayable manifests, or missing Usenet segments now exclude the exact release and package and retry another candidate inside the open acquisition round instead of parking the workflow as infrastructure attention. If AltMount has already pruned the failed queue entry, the persisted failure detail drives the same decision instead of retrying the reconcile forever.
- Movie-library assembly now indexes related files, wanted items, and workflows once and reuses precomputed search text, avoiding quadratic work as the catalog grows.
- Catalog loading now retrieves every API page in bounded 200-record batches instead of silently presenting a truncated library.
- Library contrast, typography, responsive sizing, and inspector readability were improved without changing the approved composition.
- Newznab search requests now honor each commissioned provider's supported dialect and independently persisted query/grab budget.
- Equal-score release selection uses deterministic durable identities rather than response timing.
- Indexer cooldown work is deferred without blocking the worker or consuming an acquisition attempt.

### Fixed

- treasure-maps NZB downloads work again. Its `t=get` redirects to a separate file host with the API key in the URL; Media Manager strips keys from redirects, so every grab since 2026-08-31 failed with HTTP 403. treasure-maps now has its own verified direct-download contract, `https://file.treasure-maps.com/getnzb/<32-hex release ID>?r=<key>`, requested directly without a redirect and built from the stored release ID, so existing candidates recover too. `/details/<32 hex>` permalinks resolve to the same ID. The redirect credential policy and every other provider's download path are unchanged.
- The Add media page's season box starts empty in both modes (it was prefilled with `1:10` for manual entry and `1` after choosing a Seerr result), shows format errors inline, and keeps Add disabled until the seasons are valid, matching the title page's Add season box.
- The title page's "Add season" box starts empty instead of prefilled with `1:10`, so one click can no longer add a blank ten-episode season 1 that searches at once (this created a duplicate Reacher season 1 that re-searched for two weeks). A season that already has an active season workflow is refused with a pointer to that workflow; a season already in Plex, partly in Plex, or with episode work in progress needs an explicit "Search again anyway" confirmation.
- A request Seerr has completed no longer stays under Needs attention because of an intake outcome recorded by older builds ("the request changed after retrieval started", written when Completed was read as a revocation). Once no linked workflow needs anything, it shows as Available; requests whose workflows still need attention, and approved requests whose intake needs attention, are unchanged.
- TV title pages no longer call a season "currently airing" or its episodes "unaired" just because the stored episode snapshot has no air dates (Reacher season 1 showed "10 unaired" with every episode in Plex). Episodes without an air date are now counted and shown as "air date unknown" (`undated_episodes`); only dated future episodes are unaired. Season counts now come from the same newest snapshot the episode list shows, and a cancelled duplicate season workflow no longer replaces the live one on the title page.
- The Workflows table fits a 1440 px screen and keeps text inside its cells. Table cells never wrapped, so long attention details were drawn across the Recovery column and the table grew to over 2,000 px, hiding Updated and Actions behind a sideways scroll. State and Recovery text now wraps within fixed column widths (long release names included) and action buttons wrap.
- The Calendar lists each episode once. An airing season's episodes are expected by both the season workflow and their own episode workflow, so every episode appeared twice (for example "Waiting" and "Plex confirmed"). The row now shows the most informative workflow: a live one before a cancelled one, a Plex-confirmed one first, then the episode's own workflow.
- The owner can cancel a workflow that needs attention once none of its AltMount jobs is active. The console already offered Cancel for these workflows, but the API refused every one of them with "workflow can no longer be cancelled safely". Pre-retrieval work cancels as before, work that is retrieving, verifying or publishing is still refused, and a cancelled workflow's jobs and retained output stay untouched and owner-visible.
- A Seerr request that Seerr itself marks Completed (status 5, set when it sees the media available through its Plex or *arr scan, or Media Manager's own availability sync) is no longer treated as revoked. Intake previously ran the revocation path for every status except approved, so waiting workflows were cancelled, failed ones were flagged `seerr_request_revoked`, and the Requests page showed the request as "Awaiting approval" under Needs attention. Completed requests are now recorded as `already_available`, their workflows keep their state, and requests recorded by older builds show as Available (Seerr Failed shows as Failed).
- A title page names the quality profile its workflows acquire under before any file exists, instead of "Not assigned" (found in the production upgrade rehearsal).
- Review of the owner-console work: Approve and Decline on the Overview no longer navigate away (the row was a link around the buttons); a downloading workflow shows on the Download step, not Submit; a long non-ASCII AltMount stage label can no longer make PostgreSQL reject the job update; the title page lists only the newest episode expectation, so an episode removed by a correction no longer shows as missing; and "Re-check Plex" can no longer be starved by workflows at their retry limit, and reports real failures as failures instead of skipped items.
- The API process no longer crashes when a Seerr request arrives and any of the optional direct metadata providers (TMDB, TVDB, Simkl) has no credential. The default Compose secrets are empty files, so an unconfigured provider was wired as a nil client and the first metadata enrichment dereferenced it; unconfigured providers now stay unwired and intake falls back to Seerr's TMDB data as intended.
- An owner decision on a Seerr request now stores the status Seerr confirmed straight away, so the request's Approve and Decline buttons disappear as soon as Seerr accepts the decision instead of staying visible until intake re-reads the request. Intake still re-reads it from Seerr.
- The local Playwright web server could not start after the `cloudflare:` loader was added only to the container; it now registers the same loader.
- Seerr routing selects and season progress bars had no accessible names, the overview scrolled horizontally by a few pixels on phones, and native selects with long release titles overflowed their forms.
- Revoking a Seerr request (deleted or no longer approved) now also stops the single-episode workflows dispatched from its season: pre-retrieval episodes are cancelled and retrieving ones need owner attention. Previously only the season workflow was cancelled, and its episodes kept searching and downloading. Episodes of a season another approved request still tracks are kept.
- Seasons acquired episode by episode (airing seasons and Danish TV posted only per episode) now reach Seerr: a season is reported available once every expected episode is Plex-confirmed, and confirmed episodes of an incomplete season mark the media partially available. Previously only a Plex-confirmed season workflow counted, and episode workflows never triggered a sync, so these requests stayed "requested" indefinitely. The 5-minute bootstrap backfills existing confirmed episodes once per media.
- A Seerr request attached to content that was already synced for an earlier request now queues its own availability sync; it previously collided with the earlier sync event for the same workflow revision and was silently dropped.
- Seerr snapshots whose payload changed without a newer `updatedAt` cursor are now accepted instead of failing as a conflict on every poll (36 requests, ~17k deliveries). Approved requests whose current snapshot never produced a workflow are re-evaluated, and polling retries them with a 24-hour backoff.
- The UI container runs the Workers-targeted bundle under Node by resolving `cloudflare:` imports to an inert module (`NODE_OPTIONS=--import=...register-cloudflare-loader.mjs`).
- NZB retrieval failures now select a known eligible alternative within the same open round, bounded to four failed candidates separately from the two download slots. HTTP 401/403 avoids the rejected provider for that round; storage, round, policy and blocklist admission run before a grab. Danish-required searches prefer explicit subtitle evidence, then Danish/Nordic clues, without changing eligibility or output verification. Additive schema 41 does not retry parked requests automatically.

- The package manifest is screened **before** the AltMount submission intent, so a zip/tar/ISO/non-playable rejection excludes the release and queues the next search without creating a job or spending one of the round's two attempt slots (`RecordPreSubmissionRejection`).
- RAR and 7-Zip releases are submitted to AltMount instead of being rejected before upload. AltMount streams stored and nested RAR itself (77 of 84 RAR analyses succeeded in 72 hours, including Media Manager's own DKsubs and NORDiC uploads); the screen had rejected 60 releases, many of them the Danish scene posts being searched for. Archives AltMount cannot stream remain release-attributable failures; zip/tar and ISO/DVD are still rejected.
- A movie release whose provider identity exactly matches the verified IMDb/TMDB identity is no longer held for lacking the metadata year in its title (1,041 held candidates across 23 workflows, all with a matching identity).
- Danish titles are matched and searched in scene spelling (`Forræder` → `Forraeder`, digraph and single-letter folds, `&` as `and`, apostrophes dropped). No title containing æ/ø/å had ever been confirmed; genuine `Forraeder.Under.Kutten...DANiSH` releases were rejected as the wrong title.
- Searches that select nothing back off (30 minutes doubling to 12 hours per round) instead of re-querying all nine indexers every 30 minutes; repeat empty searches had exhausted every indexer's daily query budget.
- A selection whose indexer has exhausted its grab budget moves to the identical release on an indexer with budget left instead of idling until the window resets (44 of 46 pending selections were waiting on one indexer).

- Acquisition selection no longer strands known eligible releases behind a round's novelty cutoff. The selector still prefers releases first observed after the cutoff, but now falls back to any eligible release that was never attempted or excluded instead of parking the workflow as held forever. The submission-intent gate and the duplicate-package fallback apply the same preference. This unblocks 67 open rounds where every eligible candidate (5,154 releases, many with explicit Danish-subtitle evidence) predated a restored cutoff.
- The Radarr/Sonarr add and command handlers now accept the real client payloads Seerr sends (`profileId`, `minimumAvailability`, `addOptions`, `searchNow`, `seasons`, `seasonFolder`, `seriesType`, `tags`, `movieIds`, ...). Strict JSON decoding rejected every add with HTTP 400, so Seerr marked new requests FAILED before Media Manager's intake ever saw them.
- Msgnews download locators now request the canonical `www.msgnews.live` host directly. The provider 308-redirects the bare host while carrying the API key in the path, which the cross-origin credential policy correctly rejected; requesting the canonical host keeps the key on the same registrable site without weakening redirect pinning or credential stripping.

### Security

- Every Newznab NZB request, including each of at most two redirects, rechecks the workflow revision and selected candidate immediately before sending.
- Cross-origin NZB redirects use per-hop public-address validation and literal-IP pinning while preserving TLS hostname verification and stripping credentials, Referer, and origin-specific headers.
- Newznab observation URLs are sanitized before persistence, including nested and percent-encoded credential parameters; historical observations were corrected without deleting evidence.
- Secret files, environment files, runtime data, generated output, and deployment credentials remain excluded from version control.

### Verified

- One real movie workflow and one real complete-season-pack workflow completed exact Danish-subtitle, publication-generation, and Plex identity/path verification.
- A subtitle-failed season output remained unpublished, undeleted, and visible for owner review as required.
- The supported Docker stack, schema 30, production UI build, Go race suite, browser suite, and GitLab pipeline have passing evidence.

[0.1.0-beta.98]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.98
[0.1.0-beta.97]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.97
[0.1.0-beta.96]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.96
[0.1.0-beta.95]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.95
[0.1.0-beta.94]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.94
[0.1.0-beta.93]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.93
[0.1.0-beta.92]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.92
[0.1.0-beta.91]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.91
[0.1.0-beta.90]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.90
[0.1.0-beta.89]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.89
[0.1.0-beta.88]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.88
[0.1.0-beta.87]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.87
[0.1.0-beta.86]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.86
[0.1.0-beta.85]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.85
[0.1.0-beta.84]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.84
[0.1.0-beta.83]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.83
[0.1.0-beta.82]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.82
[0.1.0-beta.81]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.81
[0.1.0-beta.80]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.80
[0.1.0-beta.79]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.79
[0.1.0-beta.78]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.78
[0.1.0-beta.77]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.77
[0.1.0-beta.76]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.76
[0.1.0-beta.75]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.75
[0.1.0-beta.74]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.74
[0.1.0-beta.73]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.73
[0.1.0-beta.72]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.72
[0.1.0-beta.71]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.71
[0.1.0-beta.70]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.70
[0.1.0-beta.69]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.69
[0.1.0-beta.68]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.68
[0.1.0-beta.67]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.67
[0.1.0-beta.66]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.66
[0.1.0-beta.65]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.65
[0.1.0-beta.64]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.64
[0.1.0-beta.63]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.63
[0.1.0-beta.62]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.62
[0.1.0-beta.61]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.61
[0.1.0-beta.60]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.60
[0.1.0-beta.59]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.59
[0.1.0-beta.58]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.58
[0.1.0-beta.57]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.57
[0.1.0-beta.56]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.56
[0.1.0-beta.55]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.55
[0.1.0-beta.54]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.54
[0.1.0-beta.53]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.53
[0.1.0-beta.52]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.52
[0.1.0-beta.51]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.51
[0.1.0-beta.50]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.50
[0.1.0-beta.49]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.49
[0.1.0-beta.48]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.48
[0.1.0-beta.47]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.47
[0.1.0-beta.46]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.46
[0.1.0-beta.45]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.45
[0.1.0-beta.44]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.44
[0.1.0-beta.43]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.43
[0.1.0-beta.42]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.42
[0.1.0-beta.41]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.41
[0.1.0-beta.40]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.40
[0.1.0-beta.39]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.39
[0.1.0-beta.38]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.38
[0.1.0-beta.37]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.37
[0.1.0-beta.36]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.36
[0.1.0-beta.35]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.35
[0.1.0-beta.34]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.34
[0.1.0-beta.33]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.33
[0.1.0-beta.32]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.32
[0.1.0-beta.31]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.31
[0.1.0-beta.30]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.30
[0.1.0-beta.29]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.29
[0.1.0-beta.28]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.28
[0.1.0-beta.27]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.27
[0.1.0-beta.26]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.26
[0.1.0-beta.25]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.25
[0.1.0-beta.24]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.24
[0.1.0-beta.23]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.23
[0.1.0-beta.22]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.22
[0.1.0-beta.21]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.21
[0.1.0-beta.20]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.20
[0.1.0-beta.19]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.19
[0.1.0-beta.18]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.18
[0.1.0-beta.17]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.17
[0.1.0-beta.16]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.16
[0.1.0-beta.15]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.15
[0.1.0-beta.14]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.14
[0.1.0-beta.13]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.13
[0.1.0-beta.12]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.12
[0.1.0-beta.11]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.11
[0.1.0-beta.10]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.10
[0.1.0-beta.9]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.9
[0.1.0-beta.8]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.8
[0.1.0-beta.7]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.7
[0.1.0-beta.6]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.6
[0.1.0-beta.3]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.3
[0.1.0-beta.2]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.2
[0.1.0-beta.1]: https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.1
