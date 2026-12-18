# Kompatibilitet med Servarr

[Alle pakker](README.md) · [Kildemappe](../../../internal/servarr) · [Områder og test](../areas.md)

Pakken ligger i `internal/servarr`.

Relevante områdetest omfatter `scripts/dev/check-area.sh servarr`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [servarr.go](../../../internal/servarr/servarr.go) | Definerer kompatible Servarr-svar og syntetiske id'er | `IsAutoRootPath` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [servarr_test.go](../../../internal/servarr/servarr_test.go) | Test · Definerer kompatible Servarr-svar og syntetiske id'er | `TestSyntheticIDIsStableAndPositive` |
