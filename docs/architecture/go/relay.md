# Videresendelse af streamingtrafik

[Alle pakker](README.md) · [Kildemappe](../../../internal/relay) · [Områder og test](../areas.md)

Pakken ligger i `internal/relay`.

Relevante områdetest omfatter `scripts/dev/check-area.sh core`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [relay.go](../../../internal/relay/relay.go) | Videresender streamingtrafik og håndterer genstart | `New` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [concurrency_smoke_test.go](../../../internal/relay/concurrency_smoke_test.go) | Test af samtidige proxykald | `TestRelayConcurrentRangeSmoke` |
| [load_test.go](../../../internal/relay/load_test.go) | Test af belastning af streamingproxy | `TestLoadRelayConcurrentRangeReads` |
| [relay_edge_test.go](../../../internal/relay/relay_edge_test.go) | Test af grænsetilfælde ved videresendelse | `TestAHeadRequestReturnsTheHeadersWithoutABody` |
| [relay_test.go](../../../internal/relay/relay_test.go) | Test · Videresender streamingtrafik og håndterer genstart | `TestAVideoCutOffByARestartContinuesFromTheSameByte` |
