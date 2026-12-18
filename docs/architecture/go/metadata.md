# Samling af metadata fra flere kilder

[Alle pakker](README.md) · [Kildemappe](../../../internal/metadata) · [Områder og test](../areas.md)

Pakken ligger i `internal/metadata`.

Relevante områdetest omfatter `scripts/dev/check-area.sh library`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [discover.go](../../../internal/metadata/discover.go) | Finder forslag til nye medier | `CheckTMDBToken` |
| [doc.go](../../../internal/metadata/doc.go) | Pakkens ansvar og grænser · Samling af metadata fra flere kilder | — |
| [service.go](../../../internal/metadata/service.go) | Koordinerer opslag hos metadataudbydere | `Build` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service_test.go](../../../internal/metadata/service_test.go) | Test · Koordinerer opslag hos metadataudbydere | `TestBuildMergesDirectProvidersWithoutReplacingTMDBPrimary` |
