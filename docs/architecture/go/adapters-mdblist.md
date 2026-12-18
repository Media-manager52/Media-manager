# Lister fra MDBList

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/mdblist) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/mdblist`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client.go](../../../internal/adapters/mdblist/client.go) | Henter lister fra MDBList | `New` |
| [key.go](../../../internal/adapters/mdblist/key.go) | Håndterer API-nøglen til MDBList | `CheckAPIKey` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client_test.go](../../../internal/adapters/mdblist/client_test.go) | Test · Henter lister fra MDBList | `TestParseItemsKeepsFilmsAndSeriesWithTheirNumbers` |
