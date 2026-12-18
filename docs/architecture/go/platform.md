# Afvikling af baggrundsjob

[Alle pakker](README.md) · [Kildemappe](../../../internal/platform) · [Områder og test](../areas.md)

Pakken ligger i `internal/platform`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/platform/doc.go) | Pakkens ansvar og grænser · Afvikling af baggrundsjob | — |
| [worker.go](../../../internal/platform/worker.go) | Afvikler baggrundsjob | `Error` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [worker_drain_integration_test.go](../../../internal/platform/worker_drain_integration_test.go) | Integrationstest af afslutning af igangværende job | `TestWorkerDrainsReadyWorkWithoutWaitingForIdlePoll` |
| [worker_lane_integration_test.go](../../../internal/platform/worker_lane_integration_test.go) | Integrationstest af opdeling af job i køer | `TestBackupLaneDoesNotHoldUpOtherWork` |
| [worker_test.go](../../../internal/platform/worker_test.go) | Test · Afvikler baggrundsjob | `TestSafeErrorUsesOnlyValidatedCodes` |
