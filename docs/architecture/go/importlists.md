# Fortolkning af importlister

[Alle pakker](README.md) · [Kildemappe](../../../internal/importlists) · [Områder og test](../areas.md)

Pakken ligger i `internal/importlists`.

Relevante områdetest omfatter `scripts/dev/check-area.sh lists`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/importlists/doc.go) | Pakkens ansvar og grænser · Fortolkning af importlister | — |
| [mdblist_ref.go](../../../internal/importlists/mdblist_ref.go) | Fortolker referencer til MDBList | `Valid` |
| [parser.go](../../../internal/importlists/parser.go) | Læser og validerer importerede lister | `ParseIMDbExport` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [mdblist_ref_test.go](../../../internal/importlists/mdblist_ref_test.go) | Test · Fortolker referencer til MDBList | `TestParseMDBListURLAcceptsCopiedAddresses` |
| [parser_test.go](../../../internal/importlists/parser_test.go) | Test · Læser og validerer importerede lister | `TestParseIMDbExportClassifiesMonitoringReview` |
