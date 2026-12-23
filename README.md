<div align="center">

<img src="web/public/favicon.svg" width="64" height="64" alt="Media Manager logo">

# Media Manager

**Your Usenet library, verified for the screen.**

Self-hosted movie and TV management for Usenet. Requests from Seerr or the web
UI, acquisition through AltMount, actual file verification, exact Plex
confirmation, and streaming in Stremio and Nuvio.

[Website](https://media-manager52.github.io/Media-manager/) · [Owner guide (da)](docs/owner-guide-da.md) · [Install](#installation) · [Documentation](docs/README.md) · [Releases](https://github.com/Media-manager52/Media-manager/releases)

[![Verify](https://github.com/Media-manager52/Media-manager/actions/workflows/verify.yml/badge.svg?branch=main)](https://github.com/Media-manager52/Media-manager/actions/workflows/verify.yml)
[![Release](https://img.shields.io/github/v/release/Media-manager52/Media-manager?include_prereleases&sort=semver&label=release)](https://github.com/Media-manager52/Media-manager/releases)
[![License: AGPL-3.0-only](https://img.shields.io/badge/license-AGPL--3.0--only-blue)](LICENSE)

**Latest beta: [v0.1.0-beta.98](https://github.com/Media-manager52/Media-manager/releases/tag/v0.1.0-beta.98)**

Beta software · Danish interface · Linux amd64

</div>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/overview-dark.png">
  <img src="docs/images/overview.png" alt="Media Manager overview showing upcoming episodes, the library and work that needs attention">
</picture>

Media Manager treats a release name as a promise, not proof. It checks the
actual video, audio and subtitles, publishes through managed Plex-safe links
and, when Plex is enabled, waits for exact Plex confirmation before a title is
considered ready. AltMount output stays read-only, and failed output stays
visible for review.

## Start here

- **New to Media Manager?** Read the [Danish owner guide](docs/owner-guide-da.md) for installation, connections, streaming, Plex and restore, or follow the [Danish step-by-step guide](docs/onboarding/kom-i-gang.da.md).
- **Prefer the short version?** The [website](https://media-manager52.github.io/Media-manager/) shows real screens and the path from request to screen.
- **Want the guarantees?** Read [system invariants](docs/invariants.md) and the [workflow architecture](docs/architecture/workflows.md).

## Installation

The supported stack uses **Linux amd64, Docker Compose, Cosmos Cloud, AltMount
and a Newznab indexer**. Plex is optional for streaming-only use, and Seerr is
optional too.

| Method | Start here |
| --- | --- |
| **Cosmos market** | [Install through Cosmos Cloud](docs/getting-started.md#install-from-the-cosmos-market), with optional bundled AltMount and Plex. |
| **Published images** | [Install an immutable release image pair](docs/operations/install-release.md), without compiling the application. |
| **From source** | [Build with the setup script](docs/getting-started.md#source-installation) and manage the Compose project yourself. |

After installation, connect your services, choose library roots and quality
profiles, then add your first title.

## How it works

```mermaid
flowchart LR
    request["Web UI or Seerr"] --> search["Paced indexer search"]
    search --> acquire["AltMount acquisition"]
    acquire --> verify["File and language checks"]
    verify --> publish["Managed library links"]
    publish --> confirm["Exact Plex confirmation"]
```

PostgreSQL stores every workflow and retry so work can resume after a restart.
Indexer pacing, provider quotas and cooldowns are persisted, complete seasons
are verified episode by episode, and a working version stays in place until
its replacement is confirmed.

The application uses Go, PostgreSQL, React and TypeScript. It also includes an
[OpenAPI reference](docs/reference/openapi.json), an
[MCP server](docs/operations/ai-agents.md) and a
[built-in Stremio and Nuvio addon](deploy/stremio/README.md).

## Documentation

- [Installation and first title](docs/getting-started.md)
- [Operations, updates and backups](docs/operations/runbook.md)
- [Configuration reference](docs/operations/manual-install.md)
- [Developer onboarding](docs/onboarding/README.md)
- [Documentation index](docs/README.md)
- [Changelog](CHANGELOG.md) and [release records](docs/README.md#releases)

## Contributing and support

Questions and reproducible bugs are welcome. Start with the
[support guide](.github/SUPPORT.md) or read [CONTRIBUTING.md](CONTRIBUTING.md)
before opening a pull request. Report security vulnerabilities through the
[private reporting process](SECURITY.md).

## License

[GNU Affero General Public License v3.0 only](LICENSE) (`AGPL-3.0-only`).
See [third-party notices](THIRD_PARTY_NOTICES.md) for included components.

This product uses the TMDB API but is not endorsed or certified by TMDB.
