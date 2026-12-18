# Plex-kontotjenesten

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/plextv) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/plextv`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client.go](../../../internal/adapters/plextv/client.go) | Håndterer forbindelsen til plex.tv | `New` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client_test.go](../../../internal/adapters/plextv/client_test.go) | Test · Håndterer forbindelsen til plex.tv | `TestPINLoginAndServers` |
