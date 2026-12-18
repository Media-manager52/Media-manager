# Planer, udførelse og tilbagerulning af lokal import

[Alle pakker](README.md) · [Kildemappe](../../../internal/adoptionexec) · [Områder og test](../areas.md)

Pakken ligger i `internal/adoptionexec`.

Relevante områdetest omfatter `scripts/dev/check-area.sh adoption`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [apply.go](../../../internal/adoptionexec/apply.go) | Udfører de planlagte filhandlinger | `applyOperations` |
| [doc.go](../../../internal/adoptionexec/doc.go) | Pakkens ansvar og grænser · Planer, udførelse og tilbagerulning af lokal import | — |
| [inspection.go](../../../internal/adoptionexec/inspection.go) | Kontrollerer filhandlinger og aflæser medieegenskaber | `inspectedOperation` |
| [operations.go](../../../internal/adoptionexec/operations.go) | Omsætter planen til handlinger i tilladte mapper | `buildOperations` |
| [rollback.go](../../../internal/adoptionexec/rollback.go) | Ruller ændringer tilbage efter kontrol af filernes fingeraftryk | `rollbackOperations` |
| [service.go](../../../internal/adoptionexec/service.go) | Styrer importforløbet og kontakten med Plex | `Error` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service_test.go](../../../internal/adoptionexec/service_test.go) | Test · Styrer importforløbet og kontakten med Plex | `TestBuildApplyAndRollbackAdoptionOperations` |
