# Kortlægning af eksisterende filer

[Alle pakker](README.md) · [Kildemappe](../../../internal/adoption) · [Områder og test](../areas.md)

Pakken ligger i `internal/adoption`.

Relevante områdetest omfatter `scripts/dev/check-area.sh adoption`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/adoption/doc.go) | Pakkens ansvar og grænser · Kortlægning af eksisterende filer | — |
| [scanner.go](../../../internal/adoption/scanner.go) | Gennemgår eksisterende mediefiler og danner importforslag | `Scan` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [scanner_test.go](../../../internal/adoption/scanner_test.go) | Test · Gennemgår eksisterende mediefiler og danner importforslag | `TestScanIsBoundedAndDoesNotFollowSymlinks` |
