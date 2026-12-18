# Episoder og sæsoner i pakkeudgivelser

[Alle pakker](README.md) · [Kildemappe](../../../internal/packs) · [Områder og test](../areas.md)

Pakken ligger i `internal/packs`.

Relevante områdetest omfatter `scripts/dev/check-area.sh publication`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [coverage.go](../../../internal/packs/coverage.go) | Afgør hvilke episoder en pakke dækker | `String` |
| [doc.go](../../../internal/packs/doc.go) | Pakkens ansvar og grænser · Episoder og sæsoner i pakkeudgivelser | — |
| [numbering.go](../../../internal/packs/numbering.go) | Fortolker episodenumre i pakker | `SeasonAirYear` |
| [season_range.go](../../../internal/packs/season_range.go) | Finder sæsonintervaller i udgivelsesnavne | `HasSeasonRange` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [coverage_test.go](../../../internal/packs/coverage_test.go) | Test · Afgør hvilke episoder en pakke dækker | `TestCompleteSeasonPackWithMultiEpisodeFile` |
| [numbering_test.go](../../../internal/packs/numbering_test.go) | Test · Fortolker episodenumre i pakker | `TestAnnualNumberingMatchesFrozenEpisodes` |
| [season_range_test.go](../../../internal/packs/season_range_test.go) | Test · Finder sæsonintervaller i udgivelsesnavne | `TestDeclaredSeasonRangeRequiresOneBoundedUnambiguousRange` |
