# Papirkurv og gendannelse

[Alle pakker](README.md) · [Kildemappe](../../../internal/recycle) · [Områder og test](../areas.md)

Pakken ligger i `internal/recycle`.

Relevante områdetest omfatter `scripts/dev/check-area.sh recycle`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/recycle/doc.go) | Pakkens ansvar og grænser · Papirkurv og gendannelse | — |
| [service.go](../../../internal/recycle/service.go) | Styrer flytning til papirkurv, gendannelse og oprydning | `HandleMove` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service_test.go](../../../internal/recycle/service_test.go) | Test · Styrer flytning til papirkurv, gendannelse og oprydning | `TestRecycleMoveRestoreAndPurgeRequireExactTargetAndFingerprint` |
