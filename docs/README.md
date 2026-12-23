# Media Manager documentation

Hub for all project documentation. Source code lives at the repository root;
behavioral truth is always the code and the SQL migrations.

## Start here

| Audience | Path |
| --- | --- |
| Dansk Go-filguide | [Find filen, ansvaret og de tilhørende test](architecture/go/README.md) |
| Dansk udviklerguide | [Fra brugerønske til verificeret ændring](onboarding/udvikling-da.md) · arkitektur, fejlfinding, test og overdragelse |
| Dansk begyndervejledning | [owner-guide-da.md](owner-guide-da.md) — den samlede danske ejervejledning til installation, streaming, Plex og sikker gendannelse |
| Dansk onboarding | [onboarding/kom-i-gang.da.md](onboarding/kom-i-gang.da.md) — installation, forbindelser, første titel og sikker gendannelse |
| Owner adding Stremio or Nuvio | [../deploy/stremio/README.md](../deploy/stremio/README.md) — the built-in addon: settings, route, catalogs, kids profile |
| New owner installing with Cosmos Cloud | [getting-started.md](getting-started.md) — Cosmos routes, setup script, first integrations, folder contract, updates, backups and troubleshooting |
| New engineer or AI agent | [onboarding/README.md](onboarding/README.md) — overview, read order, hard rules |
| New contributor | [onboarding/development.md](onboarding/development.md) — build/test commands, CI, conventions and recipes |
| AI agent operating or reviewing the running server | [operations/ai-agents.md](operations/ai-agents.md) — API discovery (`GET /api/v1`, OpenAPI), effects, safe calling, the loopback read-only inspector, and common tasks |
| Contributor workflow | [../CONTRIBUTING.md](../CONTRIBUTING.md) and [../AGENTS.md](../AGENTS.md) |
| Product overview | [../README.md](../README.md) — what it does, how it works, how to install |
| Manual installation | [operations/manual-install.md](operations/manual-install.md) — Compose install, acceptance checks, public edge routing, mount contract, integration settings, Seerr without Radarr/Sonarr, operations |
| Change history | [../CHANGELOG.md](../CHANGELOG.md) |

## Architecture and reference

| Document | Contents |
| --- | --- |
| [architecture/areas.md](architecture/areas.md) | Where to go for a change or a bug: each product area, its code, page, Fejllog area and quick test |
| [architecture/overview.md](architecture/overview.md) | System context, processes, networks, outbox, workflow state machine, data ownership, safety invariants |
| [architecture/backend.md](architecture/backend.md) | Package-by-package Go reference (`cmd/`, `internal/`) |
| [architecture/database.md](architecture/database.md) | Migrations, conventions, table catalog, `*Store` file map, concurrency rules |
| [architecture/api.md](architecture/api.md) | Every HTTP route, auth model, envelopes, write-path protections |
| [reference/openapi.json](reference/openapi.json) | Generated OpenAPI 3.1 description of every route (also served at `GET /api/v1/openapi.json`) |
| [architecture/frontend.md](architecture/frontend.md) | Web UI in `web/`: pages, API client, Danish labels, tests, styling |
| [architecture/acquisition-safety.md](architecture/acquisition-safety.md) | Acquisition and publication safety rules (pacing, verification, rounds, upgrades, adoption) |
| [architecture/boundaries.md](architecture/boundaries.md) | Layer rules and package boundaries enforced by the architecture tests |
| [invariants.md](invariants.md) | Guarantees S01–S24 and the tests that prove them |
| [architecture/workflows.md](architecture/workflows.md) | Domain lifecycle: intake → search → AltMount → verify → publish → Plex → Seerr, plus rounds, upgrades, adoption, recycle |
| [reference/glossary.md](reference/glossary.md) | Exact domain vocabulary |

## Operations

| Document | Contents |
| --- | --- |
| [operations/runbook.md](operations/runbook.md) | Deploy, Cosmos edge, env vars, backup/restore, smoke tests, troubleshooting |
| [operations/backup-roundtrip-test.md](operations/backup-roundtrip-test.md) | Automated encrypted backup/restore test, what is compared, and file-only data outside the backup |
| [operations/github-vps.md](operations/github-vps.md) | VPS-hosted GitHub checks, public GHCR images for the Cosmos market and owner-triggered production updates |
| [operations/ci.md](operations/ci.md) | Verify job layout, runner isolation, test sharding, caches and main-branch safety |
| [operations/nightly-check.md](operations/nightly-check.md) | Nightly read-only checks, fixed pages and scheduled reports |
| [operations/prod-smoke.md](operations/prod-smoke.md) | Read-only production smoke checks against a running installation |
| [operations/rollback-da.md](operations/rollback-da.md) | Dansk guide til sikker tilbagerulning og gendannelse |
| [operations/oldboys.md](operations/oldboys.md) | Owner credential setup, encryption key backup/recovery, and pending native provider validation |
| [Media-manager52/altmount](https://github.com/Media-manager52/altmount) | Media Manager's AltMount build (upstream plus Media Manager's fixes, branch `media-manager`), published as `ghcr.io/media-manager52/altmount:mm-stable` |
| [operations/install-release.md](operations/install-release.md) | Immutable-image installation, first-run checklist, upgrade and encrypted restore |

## Testing

| Document | Contents |
| --- | --- |
| [load-testing.md](load-testing.md) | Load-test setup, scenarios and measured results |

## Releases

Find the newest beta and upgrade instructions on the
[GitHub releases page](https://github.com/Media-manager52/Media-manager/releases).
The [changelog](../CHANGELOG.md) summarizes changes; the
[versioning guide](releases/versioning.md) explains tags, image identities and rollback.

<details>
<summary>Browse release records and verified image digests</summary>

| Release record | Changes |
| --- | --- |
| [releases/v0.1.0-beta.98.md](releases/v0.1.0-beta.98.md) | Ninety-eighth public beta (2026-12-23) offers the right film, episode and language first. |
| [releases/v0.1.0-beta.97.md](releases/v0.1.0-beta.97.md) | Ninety-seventh public beta (2026-12-23) corrects what would stop working at New Year and makes a backup safe to restore. |
| [releases/v0.1.0-beta.96.md](releases/v0.1.0-beta.96.md) | Ninety-sixth public beta (2026-12-23) corrects the errors found on a new installation and in a full review of the server and the website. |
| [releases/v0.1.0-beta.95.md](releases/v0.1.0-beta.95.md) | Ninety-fifth public beta (2026-12-22) lists every Nuvio catalog once and lets front-page rows be shown on TV. |
| [releases/v0.1.0-beta.94.md](releases/v0.1.0-beta.94.md) | Ninety-fourth public beta (2026-12-21) handles releases AltMount cannot open as release failures again, gives the night job a memory of failing uploads and fixes the next episode after a season finale. |
| [releases/v0.1.0-beta.93.md](releases/v0.1.0-beta.93.md) | Ninety-third public beta (2026-12-21) adds year and IMDb-ID search (with Cinemeta fallback), Nordic original titles for TMDB-only titles and single-letter folded movie search fallback. |
| [releases/v0.1.0-beta.92.md](releases/v0.1.0-beta.92.md) | Ninety-second public beta (2026-12-21) hardens stream selection, kids pre-measuring and Silo API v2 security, playback tracking, memory bounds and edge cases. |
| [releases/v0.1.0-beta.91.md](releases/v0.1.0-beta.91.md) | Ninety-first public beta (2026-12-21) removes the duplicate Continue Watching row from the Stremio/Nuvio addon and Silo home screen while keeping progress sync and Min side intact. |
| [releases/v0.1.0-beta.90.md](releases/v0.1.0-beta.90.md) | Ninetieth public beta (2026-12-19) adds the built-in Silo API v2, learned stream selection with a shared night grab budget and automatic hiding of repeatedly failing releases. |
| [releases/v0.1.0-beta.89.md](releases/v0.1.0-beta.89.md) | Eighty-ninth public beta (2026-12-18) splits the Go backend and database layer into focused files and adds a searchable Go file guide. |
| [releases/v0.1.0-beta.88.md](releases/v0.1.0-beta.88.md) | Eighty-eighth public beta (2026-12-18) makes live playback respond quickly when a player cancels or closes its transfer. |
| [releases/v0.1.0-beta.87.md](releases/v0.1.0-beta.87.md) | Eighty-seventh public beta (2026-12-18) adds live playback explanations and a learning release engine from measured upload reliability. |
| [releases/v0.1.0-beta.86.md](releases/v0.1.0-beta.86.md) | Eighty-sixth public beta (2026-12-17) completes old Plex queue cleanup for scheduled legacy events. |
| [releases/v0.1.0-beta.85.md](releases/v0.1.0-beta.85.md) | Eighty-fifth public beta (2026-12-17) allows old Plex queue cleanup from 7 days and older. |
| [releases/v0.1.0-beta.84.md](releases/v0.1.0-beta.84.md) | Eighty-fourth public beta (2026-12-17) adds a plain-Danish Status page, confirmed old Plex queue cleanup and streaming background lane controls. |
| [releases/v0.1.0-beta.83.md](releases/v0.1.0-beta.83.md) | Eighty-third public beta (2026-12-17) brings the three designs closer to the demo layouts with sidebar, cinematic hero and editorial rules. |
| [releases/v0.1.0-beta.82.md](releases/v0.1.0-beta.82.md) | Eighty-second public beta (2026-12-17) adds three selectable designs and improves indexer search accuracy and UI states. |
| [releases/v0.1.0-beta.81.md](releases/v0.1.0-beta.81.md) | Eighty-first public beta (2026-12-17) adds personal streaming pages, problem-report self-healing, catalog tools, stream relay and mobile layout fixes. |
| [releases/v0.1.0-beta.80.md](releases/v0.1.0-beta.80.md) | Eightieth public beta (2026-12-13) improves OldBoys season discovery and series matching. |
| [releases/v0.1.0-beta.79.md](releases/v0.1.0-beta.79.md) | Seventy-ninth public beta (2026-12-13) speeds up movie and series details in Nuvio and Stremio. |
| [releases/v0.1.0-beta.78.md](releases/v0.1.0-beta.78.md) | Seventy-eighth public beta (2026-12-13) fixes repeated HTTP 503 responses during Stremio and Nuvio fallback. |
| [releases/v0.1.0-beta.77.md](releases/v0.1.0-beta.77.md) | Seventy-seventh public beta (2026-12-13): Kids Kanaler & Studier hubs with official TMDB logos, Danish TMDB title logos and episode localization, live ready/family-popular rows and seasonal Christmas home gating |
| [releases/v0.1.0-beta.76.md](releases/v0.1.0-beta.76.md) | Seventy-sixth public beta (2026-12-13): Nuvio visual upgrade with official streaming-platform hubs, themed collection tiles, 2-line stream cards, 14 redesigned badges and HD TMDB artwork |
| [releases/v0.1.0-beta.75.md](releases/v0.1.0-beta.75.md) | Seventy-fifth public beta (2026-12-13): Main-profile Nuvio pre-measuring, higher prewarm limits, kids catalog fixes, disc-image filtering and playback session recovery |
| [releases/v0.1.0-beta.74.md](releases/v0.1.0-beta.74.md) | Seventy-fourth public beta (2026-12-13): Owner web UI polish across all screens, backend/addon stability and security fixes |
| [releases/v0.1.0-beta.73.md](releases/v0.1.0-beta.73.md) | Seventy-third public beta (2026-12-12): Ready-first Nuvio playback, season track reuse and targeted recovery |
| [releases/v0.1.0-beta.72.md](releases/v0.1.0-beta.72.md) | Seventy-second public beta (2026-12-12): Use the saved TMDB connection for addon stream lookups |
| [releases/v0.1.0-beta.71.md](releases/v0.1.0-beta.71.md) | Seventy-first public beta (2026-12-11): Leave continue-watching rows to the player |
| [releases/v0.1.0-beta.70.md](releases/v0.1.0-beta.70.md) | Seventieth public beta (2026-12-11): Curated addon catalogs on the owner website |
| [releases/v0.1.0-beta.69.md](releases/v0.1.0-beta.69.md) | Sixty-ninth public beta (2026-12-11): Go 1.27.5 (standard-library HTTP vulnerabilities) |
| [releases/v0.1.0-beta.68.md](releases/v0.1.0-beta.68.md) | Sixty-eighth public beta (2026-12-11): built-in catalogs stay current; public MDBList lists without a key; MDBList connection on the website |
| [releases/v0.1.0-beta.67.md](releases/v0.1.0-beta.67.md) | Sixty-seventh public beta (2026-12-10): the addon's curated catalogs come with every installation |
| [releases/v0.1.0-beta.66.md](releases/v0.1.0-beta.66.md) | Sixty-sixth public beta (2026-12-10): cleanup without behaviour change: dead code, stale docs and scripts |
| [releases/v0.1.0-beta.65.md](releases/v0.1.0-beta.65.md) | Sixty-fifth public beta (2026-12-10): OldBoys searches films by year, 2 s pacing, DK tag, no sports; pre-measuring spares small grab allowances |
| [releases/v0.1.0-beta.64.md](releases/v0.1.0-beta.64.md) | Sixty-fourth public beta (2026-12-10): an indexer at its grab limit no longer hides uploads that need no grab |
| [releases/v0.1.0-beta.63.md](releases/v0.1.0-beta.63.md) | Sixty-third public beta (2026-12-10): dependencies updated |
| [releases/v0.1.0-beta.62.md](releases/v0.1.0-beta.62.md) | Sixty-second public beta (2026-12-10): season packs come first |
| [releases/v0.1.0-beta.61.md](releases/v0.1.0-beta.61.md) | Sixty-first public beta (2026-12-10): a season pack is measured once and kids pre-measuring covers series |
| [releases/v0.1.0-beta.60.md](releases/v0.1.0-beta.60.md) | Sixtieth public beta (2026-12-10): pre-measuring leaves each indexer's reserve to viewers and never gets in their way |
| [releases/v0.1.0-beta.59.md](releases/v0.1.0-beta.59.md) | Fifty-ninth public beta (2026-12-10): the kids profile measures its films ahead of time |
| [releases/v0.1.0-beta.58.md](releases/v0.1.0-beta.58.md) | Fifty-eighth public beta (2026-12-10): each person chooses whether their TV shows Dolby Vision |
| [releases/v0.1.0-beta.57.md](releases/v0.1.0-beta.57.md) | Fifty-seventh public beta (2026-12-10): stream cards mark Dolby Vision without an HDR10 fallback (profile 5) |
| [releases/v0.1.0-beta.56.md](releases/v0.1.0-beta.56.md) | Fifty-sixth public beta (2026-12-10): NORDiC.ENG uploads suggest Danish speech until measured; each profile has its own measuring budget |
| [releases/v0.1.0-beta.55.md](releases/v0.1.0-beta.55.md) | Fifty-fifth public beta (2026-12-10): stream cards show the measured spoken and subtitle languages of each prepared upload; the kids profile measures the top cards when a list opens |
| [releases/v0.1.0-beta.54.md](releases/v0.1.0-beta.54.md) | Fifty-fourth public beta (2026-12-09): Afspilning "Hvem har set hvad" per person, renames keep playback history, "Nye" film rows start with what is watchable at home |
| [releases/v0.1.0-beta.53.md](releases/v0.1.0-beta.53.md) | Fifty-third public beta (2026-12-07): omgwtfnzbs NFO languages on stream cards, GERMAN.DL speech label, Nyt på streaming rows |
| [releases/v0.1.0-beta.52.md](releases/v0.1.0-beta.52.md) | Fifty-second public beta (2026-12-07): Nuvio rows from curated MDBList lists, vote floors for top rows, complete kids catalog |
| [releases/v0.1.0-beta.51.md](releases/v0.1.0-beta.51.md) | Fifty-first public beta (2026-12-07): Nuvio Discover sorted by library with Danish genre filters, collection tiles render with shared links off |
| [releases/v0.1.0-beta.50.md](releases/v0.1.0-beta.50.md) | Fiftieth public beta (2026-12-07): backups follow updates in playback-only mode, Nordic, silent and Ghibli films back in the Nuvio rows, open tabs survive updates |
| [releases/v0.1.0-beta.49.md](releases/v0.1.0-beta.49.md) | Forty-ninth public beta (2026-12-07): steadier playback tracking, shared-link controls, and degraded source fallback |
| [releases/v0.1.0-beta.48.md](releases/v0.1.0-beta.48.md) | Forty-eighth public beta (2026-12-06): CSRF protection, Cosmos stable tag and pre-upgrade backups, daily automatic backups, server-side search, code splitting and operational hardening |
| [releases/v0.1.0-beta.47.md](releases/v0.1.0-beta.47.md) | Forty-seventh public beta (2026-12-06): one card and one history row per watch on the playback dashboard |
| [releases/v0.1.0-beta.46.md](releases/v0.1.0-beta.46.md) | Forty-sixth public beta (2026-12-05): calmer Nuvio home: no duplicate tile titles, short row names, new tile art |
| [releases/v0.1.0-beta.45.md](releases/v0.1.0-beta.45.md) | Forty-fifth public beta (2026-12-05): prepare in advance, short Danish-first list, faster lists, Danish title pages |
| [releases/v0.1.0-beta.44.md](releases/v0.1.0-beta.44.md) | Forty-fourth public beta (2026-12-05): code cleanup, addon playback and database reliability fixes, schema 73 |
| [releases/v0.1.0-beta.43.md](releases/v0.1.0-beta.43.md) | Forty-third public beta (2026-12-05): live playback dashboard, own addresses per person |
| [releases/v0.1.0-beta.42.md](releases/v0.1.0-beta.42.md) | Forty-second public beta (2026-12-04): Stremio and Nuvio in one tick from Cosmos |
| [releases/v0.1.0-beta.41.md](releases/v0.1.0-beta.41.md) | Forty-first public beta (2026-12-04): Stremio and Nuvio addon built into Media Manager |
| [releases/v0.1.0-beta.40.md](releases/v0.1.0-beta.40.md) | Fortieth public beta (2026-12-04): title search through Plex without TMDB |
| [releases/v0.1.0-beta.39.md](releases/v0.1.0-beta.39.md) | Thirty-ninth public beta (2026-12-04): one-address Cosmos install, Usenet step on Kom i gang |
| [releases/v0.1.0-beta.38.md](releases/v0.1.0-beta.38.md) | Thirty-eighth public beta (2026-12-03): sports events, OldBoys and NZB reuse in viewer stream lists; queue waits fixed |
| [releases/v0.1.0-beta.37.md](releases/v0.1.0-beta.37.md) | Thirty-seventh public beta (2026-11-16): Eight fixes for quota recovery, missing imports, concurrent Usenet changes, backups and owner status (schema 72). |
| [releases/v0.1.0-beta.36.md](releases/v0.1.0-beta.36.md) | Thirty-sixth public beta (2026-11-16): abNZB's newest uploads are read as a movie and a series request, indexers' own stated usage counters make Media Manager more careful, and the queue reports where the time goes (schema 71). |
| [releases/v0.1.0-beta.35.md](releases/v0.1.0-beta.35.md) | Thirty-fifth public beta (2026-11-14): The web UI has a dark green look with a faint green glow. |
| [releases/v0.1.0-beta.34.md](releases/v0.1.0-beta.34.md) | Thirty-fourth public beta (2026-11-14): A release that breaks before Plex confirms it is rejected and another is tried; new owner action to reject a published release. |
| [releases/v0.1.0-beta.33.md](releases/v0.1.0-beta.33.md) | Thirty-third public beta (2026-11-14): Media Manager shows tidily on Cosmos' ServApps page and homepage. |
| [releases/v0.1.0-beta.32.md](releases/v0.1.0-beta.32.md) | Thirty-second public beta (2026-11-14): A shorter, plainer Cosmos install form and market listing. |
| [releases/v0.1.0-beta.31.md](releases/v0.1.0-beta.31.md) | Thirty-first public beta (2026-11-13): Skift til Media Managers AltMount: a normal AltMount moves to Media Manager's build through Cosmos and keeps everything. |
| [releases/v0.1.0-beta.30.md](releases/v0.1.0-beta.30.md) | Thirtieth public beta (2026-11-13): Install Plex too in the Cosmos install, and Brug anbefalet opsætning creates a missing Plex library. |
| [releases/v0.1.0-beta.29.md](releases/v0.1.0-beta.29.md) | Twenty-ninth public beta (2026-11-13): "Ret Plex": Media Manager gives Plex AltMount's drive and its library folders through Cosmos, with a token that is never stored. |
| [releases/v0.1.0-beta.28.md](releases/v0.1.0-beta.28.md) | Twenty-eighth public beta (2026-11-13): System → AltMount no longer reports missing playback info when nothing plays; the bundled AltMount mounts its drive on a fresh Cosmos install. |
| [releases/v0.1.0-beta.27.md](releases/v0.1.0-beta.27.md) | Twenty-seventh public beta (2026-11-13): System → AltMount shows AltMount's drive, servers with quota and current streams; a warning when Plex cannot see AltMount's files. |
| [releases/v0.1.0-beta.26.md](releases/v0.1.0-beta.26.md) | Twenty-sixth public beta (2026-11-13): AltMount is installed together with Media Manager from the Cosmos store (on by default) and connected on first start. |
| [releases/v0.1.0-beta.25.md](releases/v0.1.0-beta.25.md) | Twenty-fifth public beta (2026-11-13): Usenet servers are managed from Indstillinger → Usenet-servere (AltMount's providers; passwords stay in AltMount). |
| [releases/v0.1.0-beta.24.md](releases/v0.1.0-beta.24.md) | Twenty-fourth public beta (2026-11-13): untouched Blu-ray/DVD discs are skipped when searching; the work list no longer times out; a movie download without a video file is named as such. |
| [releases/v0.1.0-beta.23.md](releases/v0.1.0-beta.23.md) | Twenty-third public beta (2026-11-13): cleanup: unused code, search capability profiles (schema 70) and dated status logs removed; a backup interrupted by a restart now recovers; old finished queue tasks are removed. |
| [releases/v0.1.0-beta.22.md](releases/v0.1.0-beta.22.md) | Twenty-second public beta (2026-11-13): cleanup: stale docs and unused code removed; unused indexer commissioning v2 removed (schema 69). |
| [releases/v0.1.0-beta.21.md](releases/v0.1.0-beta.21.md) | Twenty-first public beta (2026-11-12): server secrets never leave via a connection check; Prowlarr upload hides indexer keys; title page actions and calendar fixed; required resolution checked on the measured file. |
| [releases/v0.1.0-beta.20.md](releases/v0.1.0-beta.20.md) | Twentieth public beta (2026-11-12): deleted titles take their subtitle links along; archive/move wait for Plex; website-saved indexer keys can be commissioned (schema 68). |
| [releases/v0.1.0-beta.19.md](releases/v0.1.0-beta.19.md) | Nineteenth public beta (2026-11-12): commentary and audio-description tracks no longer count as language evidence; a null policy is refused. |
| [releases/v0.1.0-beta.18.md](releases/v0.1.0-beta.18.md) | Eighteenth public beta (2026-11-12): sample/trailer subtitles no longer count; deleting a title recycles unconfirmed links. |
| [releases/v0.1.0-beta.17.md](releases/v0.1.0-beta.17.md) | Seventeenth public beta (2026-11-12): cancelled titles stay cancelled; revived archive rejections leave no slot gap. |
| [releases/v0.1.0-beta.16.md](releases/v0.1.0-beta.16.md) | Sixteenth public beta (2026-11-12): repairs stay in their own library; films titled "Samples" publish. |
| [releases/v0.1.0-beta.15.md](releases/v0.1.0-beta.15.md) | Fifteenth public beta (2026-11-12): fourteen new tests and whole-number MDBList ids and years. |
| [releases/v0.1.0-beta.14.md](releases/v0.1.0-beta.14.md) | Fourteenth public beta (2026-11-12): ten fixes from a code review of search, indexer pacing and downloading. |
| [releases/v0.1.0-beta.13.md](releases/v0.1.0-beta.13.md) | Thirteenth public beta (2026-11-12): ten fixes from a code review of language checks, publication and recovery. |
| [releases/v0.1.0-beta.12.md](releases/v0.1.0-beta.12.md) | Twelfth public beta (2026-11-12): a followed list no longer fetches titles Plex already has. |
| [releases/v0.1.0-beta.11.md](releases/v0.1.0-beta.11.md) | Eleventh public beta (2026-11-12): following MDBList lists, and Kræver handling resolving itself (automatic AltMount import retries, rounds that wait for new uploads, Plex reconfirmation) plus a queue a hanging Plex cannot stall. |
| [releases/v0.1.0-beta.10.md](releases/v0.1.0-beta.10.md) | Tenth public beta (2026-11-11): a gap-free newest-uploads reader, date search for daily shows, and a search schedule of 30 minutes, 6 hours and a day, then monthly. |
| [releases/v0.1.0-beta.9.md](releases/v0.1.0-beta.9.md) | Ninth public beta (2026-11-11): one search per season, the next release without a new search after a failed download, learned Danish records of release groups, Find manglende and the HolyArrs-style redesign. |
| [releases/v0.1.0-beta.8.md](releases/v0.1.0-beta.8.md) | Eighth public beta (2026-11-10): reading each indexer's newest uploads, larger result pages, the most reliable indexer first and more room for background searches. |
| [releases/v0.1.0-beta.7.md](releases/v0.1.0-beta.7.md) | Seventh public beta (2026-11-10): delete and rename in the settings, moving a profile's titles before deleting it, a tidier title page and faster lists. |
| [releases/v0.1.0-beta.6.md](releases/v0.1.0-beta.6.md) | Sixth public beta (2026-11-10): recently added row, menu search, library sort and folder filter, group actions, indexer download numbers and calendar posters. |
| [releases/v0.1.0-beta.5.md](releases/v0.1.0-beta.5.md) | Fifth public beta (2026-11-09): Fejllog, a usability pass over every page, and two more release-picking fixes. |
| [releases/v0.1.0-beta.4.md](releases/v0.1.0-beta.4.md) | Fourth public beta (2026-11-09): finds more existing releases; IMDb, Danish name, escaped name and date-search fixes. |
| [releases/v0.1.0-beta.3.md](releases/v0.1.0-beta.3.md) | Third public beta (2026-11-09): Plex login, recommended setup, title actions, plain-language status; images and verification |
| [releases/v0.1.0-beta.2.md](releases/v0.1.0-beta.2.md) | Second public beta (2026-11-04): website setup, encrypted keys, Seerr without `.env`, 4K editions; images and verification |
| [releases/v0.1.0-beta.1.md](releases/v0.1.0-beta.1.md) | First public beta (2026-11-04): images, verification, limitations and how each publication gate was closed |

</details>

## Status, audits, and evidence

These are dated and may lag `main`. They are not behavioral truth.

| Document | Contents |
| --- | --- |
| [status/license-decision.md](status/license-decision.md) | AGPL-3.0-only owner decision, compatibility and verification record |
| [status/indexer-conformance.md](status/indexer-conformance.md) | Developer-only Newznab provider conformance evidence (not a runtime dependency) |

## Documentation rules

- Put onboarding material in `onboarding/`, behavior/reference docs in
  `architecture/`, `operations/`, or `reference/`, dated evidence in `status/`,
- Every Go package carries a `doc.go` package comment; keep it accurate when the
  package's role changes.
- `node scripts/check-docs.mjs` validates every relative link and anchor in Markdown.
- Prefer linking to files (with relative paths) over pasting code. Keep paths
  relative so the tree can move.
