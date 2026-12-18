# Læsning af Prowlarr-backup

[Alle pakker](README.md) · [Kildemappe](../../../internal/prowlarrbackup) · [Områder og test](../areas.md)

Pakken ligger i `internal/prowlarrbackup`.

Relevante områdetest omfatter `scripts/dev/check-area.sh servarr`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [config.go](../../../internal/prowlarrbackup/config.go) | Læser Prowlarrs konfiguration fra backup | `normalizeEndpoint` |
| [doc.go](../../../internal/prowlarrbackup/doc.go) | Pakkens ansvar og grænser · Læsning af Prowlarr-backup | — |
| [indexers.go](../../../internal/prowlarrbackup/indexers.go) | Udtrækker indeksudbydere fra Prowlarr | `indexerTable` |
| [parser.go](../../../internal/prowlarrbackup/parser.go) | Fortolker Prowlarrs sikkerhedskopi | `Parse` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [parser_test.go](../../../internal/prowlarrbackup/parser_test.go) | Test · Fortolker Prowlarrs sikkerhedskopi | `TestParseProwlarrBackup` |
