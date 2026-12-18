# Sprogkoder

[Alle pakker](README.md) · [Kildemappe](../../../internal/languages) · [Områder og test](../areas.md)

Pakken ligger i `internal/languages`.

Relevante områdetest omfatter `scripts/dev/check-area.sh language`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/languages/doc.go) | Pakkens ansvar og grænser · Sprogkoder | — |
| [language.go](../../../internal/languages/language.go) | Normaliserer sprogkoder og sprognavne | `Canonical` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [language_test.go](../../../internal/languages/language_test.go) | Test · Normaliserer sprogkoder og sprognavne | `TestCanonicalDanishVariants` |
