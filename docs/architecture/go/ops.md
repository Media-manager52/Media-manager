# Værtsmålinger og logbuffer

[Alle pakker](README.md) · [Kildemappe](../../../internal/ops) · [Områder og test](../areas.md)

Pakken ligger i `internal/ops`.

Relevante områdetest omfatter `scripts/dev/check-area.sh overview`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [host.go](../../../internal/ops/host.go) | Måler værtens ressourcer | `Read` |
| [logring.go](../../../internal/ops/logring.go) | Gemmer de seneste loglinjer i en afgrænset buffer | `NewLogRing` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [ops_test.go](../../../internal/ops/ops_test.go) | Test af driftsmålinger og log | `TestRedactHidesSecretsButKeepsIDs` |
