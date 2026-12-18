# Ejerens overblik

[Alle pakker](README.md) · [Kildemappe](../../../internal/ownerdigest) · [Områder og test](../areas.md)

Pakken ligger i `internal/ownerdigest`.

Relevante områdetest omfatter `scripts/dev/check-area.sh notifications`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [digest.go](../../../internal/ownerdigest/digest.go) | Sammensætter ejerens statusoversigt | `Build` |
| [service.go](../../../internal/ownerdigest/service.go) | Styrer hvornår statusoversigten oprettes | `NewService` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [digest_test.go](../../../internal/ownerdigest/digest_test.go) | Test · Sammensætter ejerens statusoversigt | `TestSendSkipsWhenNothingNew` |
