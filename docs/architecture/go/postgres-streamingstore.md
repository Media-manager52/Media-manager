# Afspilning, statistik og seerfunktioner

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/streamingstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/streamingstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh stremio`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [catalog_versions.go](../../../internal/postgres/streamingstore/catalog_versions.go) | Registrerer versioner af kataloget | `SaveCatalogVersion` |
| [insight_names.go](../../../internal/postgres/streamingstore/insight_names.go) | Henter visningsnavne til statistik | `nameHint` |
| [insight_reliability.go](../../../internal/postgres/streamingstore/insight_reliability.go) | Beregner pålidelighed til streamingstatistik | `ReleaseGroupReliability` |
| [insight_tally.go](../../../internal/postgres/streamingstore/insight_tally.go) | Optæller hændelser til streamingstatistik | `reliabilityTitleKey` |
| [insights.go](../../../internal/postgres/streamingstore/insights.go) | Samler analyser af streaming | `reliabilityRank` |
| [owner_digest.go](../../../internal/postgres/streamingstore/owner_digest.go) | Henter data til ejerens resumé | `OwnerDigest` |
| [owner_summary.go](../../../internal/postgres/streamingstore/owner_summary.go) | Henter ejerens streamingoverblik | `WeeklySummary` |
| [playback.go](../../../internal/postgres/streamingstore/playback.go) | Gemmer og læser afspilningssessioner | `ListStreamingPlaybackHistory` |
| [release_bans.go](../../../internal/postgres/streamingstore/release_bans.go) | Administrerer blokeringer af streamudgivelser | `AddReleaseBan` |
| [release_failures.go](../../../internal/postgres/streamingstore/release_failures.go) | Registrerer fejl på streamudgivelser | `AddReleaseFailure` |
| [release_health.go](../../../internal/postgres/streamingstore/release_health.go) | Henter helbred pr. udgivelse | `LoadStreamReleaseHealth` |
| [roi.go](../../../internal/postgres/streamingstore/roi.go) | Opgør udbytte af streaming | `IndexerROIUsageStats` |
| [sharing.go](../../../internal/postgres/streamingstore/sharing.go) | Gemmer advarsler om deling | `SaveViewerSharingAlert` |
| [store.go](../../../internal/postgres/streamingstore/store.go) | Definerer lageret til streaming | `Streaming` |
| [support.go](../../../internal/postgres/streamingstore/support.go) | Lagrer supporthenvendelser og handlinger | `CreateSupportTicket` |
| [watchlist.go](../../../internal/postgres/streamingstore/watchlist.go) | Administrerer seernes huskelister | `AddWatchlistItem` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [insights_test.go](../../../internal/postgres/streamingstore/insights_test.go) | Test · Samler analyser af streaming | `TestNameHintUsesPrecedenceOrder` |
| [owner_summary_test.go](../../../internal/postgres/streamingstore/owner_summary_test.go) | Test · Henter ejerens streamingoverblik | `TestWeeklySummarySinceIsSevenDays` |
