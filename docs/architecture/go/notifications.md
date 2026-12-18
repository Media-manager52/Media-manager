# Levering af notifikationer

[Alle pakker](README.md) · [Kildemappe](../../../internal/notifications) · [Områder og test](../areas.md)

Pakken ligger i `internal/notifications`.

Relevante områdetest omfatter `scripts/dev/check-area.sh notifications`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/notifications/doc.go) | Pakkens ansvar og grænser · Levering af notifikationer | — |
| [service.go](../../../internal/notifications/service.go) | Sender notifikationer gennem de valgte kanaler | `Handle` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service_test.go](../../../internal/notifications/service_test.go) | Test · Sender notifikationer gennem de valgte kanaler | `TestDeliverUsesExactRedactedPayloadAndEnvironmentSecret` |
