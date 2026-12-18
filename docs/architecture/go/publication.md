# Publicering i bibliotek og Plex

[Alle pakker](README.md) · [Kildemappe](../../../internal/publication) · [Områder og test](../areas.md)

Pakken ligger i `internal/publication`.

Relevante områdetest omfatter `scripts/dev/check-area.sh publication`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/publication/doc.go) | Pakkens ansvar og grænser · Publicering i bibliotek og Plex | — |
| [plex.go](../../../internal/publication/plex.go) | Bekræfter publicering hos Plex | `HandleScan` |
| [remove.go](../../../internal/publication/remove.go) | Fjerner publicerede medier | `HandleDisplacedRemoval` |
| [service.go](../../../internal/publication/service.go) | Koordinerer publicering i biblioteket | `Handle` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service_test.go](../../../internal/publication/service_test.go) | Test · Koordinerer publicering i biblioteket | `TestBuildSeasonPackPlansEveryVerifiedGroup` |
