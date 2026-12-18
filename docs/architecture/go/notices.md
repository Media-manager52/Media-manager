# Driftsbeskeder og advarsler

[Alle pakker](README.md) · [Kildemappe](../../../internal/notices) · [Områder og test](../areas.md)

Pakken ligger i `internal/notices`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/notices/doc.go) | Pakkens ansvar og grænser · Driftsbeskeder og advarsler | — |
| [notices.go](../../../internal/notices/notices.go) | Definerer beskedtyper og deres indhold | `DiskCondition` |
| [service.go](../../../internal/notices/service.go) | Styrer beskeders livscyklus | `NewService` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [indexer_failure_integration_test.go](../../../internal/notices/indexer_failure_integration_test.go) | Integrationstest af besked ved udbyderfejl | `TestIndexerFailingNoticeSentOncePerDay` |
| [notices_test.go](../../../internal/notices/notices_test.go) | Test · Definerer beskedtyper og deres indhold | `TestDiskConditionUsesTenPercentBoundary` |
| [stream_limit_test.go](../../../internal/notices/stream_limit_test.go) | Test af besked ved streamgrænse | `TestStreamLimitConditionRequiresRefusalsAndNamesViewer` |
