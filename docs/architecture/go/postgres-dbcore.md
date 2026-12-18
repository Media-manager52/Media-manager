# Fælles databasetyper og fejl

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/dbcore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/dbcore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh core`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [dbcore.go](../../../internal/postgres/dbcore/dbcore.go) | Deler databaseprimitiver og fælles fejl | `Error` |
| [text.go](../../../internal/postgres/dbcore/text.go) | Afkorter tekst inden lagring | `TruncateText` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [text_test.go](../../../internal/postgres/dbcore/text_test.go) | Test · Afkorter tekst inden lagring | `TestTruncateTextKeepsWholeCharacters` |
