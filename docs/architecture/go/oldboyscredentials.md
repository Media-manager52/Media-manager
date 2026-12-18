# Adgang til OldBoys

[Alle pakker](README.md) · [Kildemappe](../../../internal/oldboyscredentials) · [Områder og test](../areas.md)

Pakken ligger i `internal/oldboyscredentials`.

Relevante områdetest omfatter `scripts/dev/check-area.sh commissioning`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/oldboyscredentials/doc.go) | Pakkens ansvar og grænser · Adgang til OldBoys | — |
| [service.go](../../../internal/oldboyscredentials/service.go) | Administrerer adgangsoplysninger til OldBoys | `New` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service_test.go](../../../internal/oldboyscredentials/service_test.go) | Test · Administrerer adgangsoplysninger til OldBoys | `TestCredentialsRemainEncryptedAndStatusesNeverEcho` |
