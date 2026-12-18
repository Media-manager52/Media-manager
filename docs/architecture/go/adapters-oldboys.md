# OldBoys-kataloget

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/oldboys) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/oldboys`.

Relevante områdetest omfatter `scripts/dev/check-area.sh commissioning`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client.go](../../../internal/adapters/oldboys/client.go) | Sender forespørgsler og fortolker svar fra OldBoys | `DanishTitle` |
| [doc.go](../../../internal/adapters/oldboys/doc.go) | Pakkens ansvar og grænser · OldBoys-kataloget | — |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client_test.go](../../../internal/adapters/oldboys/client_test.go) | Test · Sender forespørgsler og fortolker svar fra OldBoys | `TestNativeSearchKeepsUnknownEvidenceAndNumericIdentity` |
