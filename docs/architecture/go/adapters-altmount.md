# AltMounts import, montering og streams

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/altmount) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/altmount`.

Relevante områdetest omfatter `scripts/dev/check-area.sh publication`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client.go](../../../internal/adapters/altmount/client.go) | Opretter AltMount-klienten og sender kald | `Error` |
| [doc.go](../../../internal/adapters/altmount/doc.go) | Pakkens ansvar og grænser · AltMounts import, montering og streams | — |
| [inventory.go](../../../internal/adapters/altmount/inventory.go) | Henter oversigten over monteret indhold | `Enumerate` |
| [model.go](../../../internal/adapters/altmount/model.go) | Definerer AltMounts svar og forespørgsler | `QueueID` |
| [mount.go](../../../internal/adapters/altmount/mount.go) | Slår monteringsoplysninger op | `CheckMount` |
| [providers.go](../../../internal/adapters/altmount/providers.go) | Håndterer udbydere i AltMount | `ListProviders` |
| [reconcile.go](../../../internal/adapters/altmount/reconcile.go) | Afstemmer import mod AltMounts svar | `Reconcile` |
| [status.go](../../../internal/adapters/altmount/status.go) | Læser AltMounts status | `Drive` |
| [stream_access.go](../../../internal/adapters/altmount/stream_access.go) | Etablerer adgang til streamindhold | `StreamAccess` |
| [stream_probe.go](../../../internal/adapters/altmount/stream_probe.go) | Tester læsning af en stream | `ValidStreamPath` |
| [streams.go](../../../internal/adapters/altmount/streams.go) | Håndterer streamingkald til AltMount | `NewStreamClient` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client_auth_test.go](../../../internal/adapters/altmount/client_auth_test.go) | Test af godkendelse mod AltMount | `TestAnonymousAdminLoginVerifiesLiveMode` |
| [client_upload_test.go](../../../internal/adapters/altmount/client_upload_test.go) | Test af overførsel til AltMount | `TestUploadKeepsUncertainResponsesAmbiguousWithoutResubmitting` |
| [inventory_test.go](../../../internal/adapters/altmount/inventory_test.go) | Test · Henter oversigten over monteret indhold | `TestEnumerateRejectsInvalidUTF8WithoutChangingFiles` |
| [mount_test.go](../../../internal/adapters/altmount/mount_test.go) | Test · Slår monteringsoplysninger op | `TestCheckMountAcceptsListableRoot` |
| [providers_test.go](../../../internal/adapters/altmount/providers_test.go) | Test · Håndterer udbydere i AltMount | `TestListProvidersReadsOnlyTheServerList` |
| [reconcile_test.go](../../../internal/adapters/altmount/reconcile_test.go) | Test · Afstemmer import mod AltMounts svar | `TestCompletedNeedsVerifiedInventory` |
| [status_test.go](../../../internal/adapters/altmount/status_test.go) | Test · Læser AltMounts status | `TestStreamsIsEmptyWhenNothingPlays` |
| [stream_access_test.go](../../../internal/adapters/altmount/stream_access_test.go) | Test · Etablerer adgang til streamindhold | `TestStreamAccessTurnsTheStreamEndpointOnAndReturnsTheKey` |
| [stream_probe_test.go](../../../internal/adapters/altmount/stream_probe_test.go) | Test · Tester læsning af en stream | `TestStreamProbeReadsOnlyBoundedRanges` |
| [streams_test.go](../../../internal/adapters/altmount/streams_test.go) | Test · Håndterer streamingkald til AltMount | `TestStreamClientPreparesWithAPIKeyAndReturnsOnlyThePath` |
