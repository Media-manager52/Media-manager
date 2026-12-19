# Start, konfiguration og kobling mellem tjenester

[Alle pakker](README.md) · [Kildemappe](../../../cmd/media-manager) · [Områder og test](../areas.md)

Pakken ligger i `cmd/media-manager`.

Relevante områdetest omfatter `scripts/dev/check-area.sh stremio`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [background.go](../../../cmd/media-manager/background.go) | Starter og styrer baggrundsarbejdet | `acquisitionLaneExceptEvents` |
| [backup.go](../../../cmd/media-manager/backup.go) | Læser backupvalg og tager kopi før opgradering | `loadBackupSettings` |
| [backup_schedule.go](../../../cmd/media-manager/backup_schedule.go) | Planlægger automatiske sikkerhedskopier | `newBackupSchedule` |
| [backup_worker.go](../../../cmd/media-manager/backup_worker.go) | Kører selvstændig backup og tjekker skemaversion | `runBackupWorker` |
| [commands.go](../../../cmd/media-manager/commands.go) | Udfører helbredstjek, MCP og dekryptering fra CLI | `healthcheck` |
| [doc.go](../../../cmd/media-manager/doc.go) | Pakkens ansvar og grænser · Start, konfiguration og kobling mellem tjenester | — |
| [main.go](../../../cmd/media-manager/main.go) | Vælger startkommando og åbner lageret | `main` |
| [maintenance.go](../../../cmd/media-manager/maintenance.go) | Planlægger oprydning, løbende kontrol og anskaffelser | `maintainCore` |
| [metadata.go](../../../cmd/media-manager/metadata.go) | Bygger metadatatjenesten fra konfiguration | `loadMetadata` |
| [notice_maintenance.go](../../../cmd/media-manager/notice_maintenance.go) | Opdaterer beskeder og ejerens resumé | `maintainNotices` |
| [outbox_handlers.go](../../../cmd/media-manager/outbox_handlers.go) | Kobler køjob til deres behandlere | `coreOutboxHandlers` |
| [prune_observations.go](../../../cmd/media-manager/prune_observations.go) | Arkiverer og beskærer gamle observationer | `Write` |
| [repair_metadata.go](../../../cmd/media-manager/repair_metadata.go) | Vælger reservekilde til reparation af metadata | `Metadata` |
| [seerr_setup.go](../../../cmd/media-manager/seerr_setup.go) | Indlæser Seerr-forbindelse og webhookopsætning | `seerrWebhookLabel` |
| [serve.go](../../../cmd/media-manager/serve.go) | Samler serverens tjenester og starter HTTP | `serve` |
| [settings.go](../../../cmd/media-manager/settings.go) | Indlæser hemmeligheder og sikrer backupnøgle | `connectionSecretResolver` |
| [stream_relay.go](../../../cmd/media-manager/stream_relay.go) | Starter den separate streamingproxy | `runStreamRelay` |
| [stremio.go](../../../cmd/media-manager/stremio.go) | Kobler interne HTTP-kald og Stremio til serveren | `RoundTrip` |
| [stremio_learning.go](../../../cmd/media-manager/stremio_learning.go) | Omsætter tidligere målinger til eksempler for streamvalg | `StreamSamples` |
| [stremio_library.go](../../../cmd/media-manager/stremio_library.go) | Omsætter katalogposter til Stremios bibliotek | `LoadLibrary` |
| [stremio_sharing.go](../../../cmd/media-manager/stremio_sharing.go) | Gemmer og henter advarsler om kontodeling | `LoadSharingAlerts` |
| [stremio_streaming.go](../../../cmd/media-manager/stremio_streaming.go) | Oversætter mellem afspilningssessioner og databasens poster | `LoadHistory` |
| [stremio_support.go](../../../cmd/media-manager/stremio_support.go) | Forbinder supportsager og ønskelister med lageret | `Report` |
| [stremio_viewers.go](../../../cmd/media-manager/stremio_viewers.go) | Beskytter seertokens og oversætter lagerfejl | `Load` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [backup_roundtrip_integration_test.go](../../../cmd/media-manager/backup_roundtrip_integration_test.go) | Integrationstest af kryptering og gendannelse af sikkerhedskopi | `TestEncryptedBackupWorkerRoundTripIntoFreshPostgres` |
| [main_test.go](../../../cmd/media-manager/main_test.go) | Test · Vælger startkommando og åbner lageret | `TestNewMetadataServiceLeavesUnconfiguredProvidersNil` |
| [seerr_setup_test.go](../../../cmd/media-manager/seerr_setup_test.go) | Test · Indlæser Seerr-forbindelse og webhookopsætning | `TestSeerrFromWebsiteUsesTheDefaultConnection` |
| [stremio_test.go](../../../cmd/media-manager/stremio_test.go) | Test · Kobler interne HTTP-kald og Stremio til serveren | `TestHandlerTransportCallsTheHandler` |
| [stremio_viewers_test.go](../../../cmd/media-manager/stremio_viewers_test.go) | Test · Beskytter seertokens og oversætter lagerfejl | `TestPGViewerBackendSealsAndOpensTokenWithHashVerification` |
