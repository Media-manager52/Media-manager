# Medieopslag, søgning og relationer

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/mediastore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/mediastore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh library`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [details.go](../../../internal/postgres/mediastore/details.go) | Knytter identiteter og afspillelige filer til medier | `AttachMediaDetails` |
| [media.go](../../../internal/postgres/mediastore/media.go) | Henter katalogets medieposter | `ListMedia` |
| [media_search.go](../../../internal/postgres/mediastore/media_search.go) | Søger i gemte medier | `SearchMedia` |
| [media_title_match.go](../../../internal/postgres/mediastore/media_title_match.go) | Finder medier ud fra titelmatch | `MatchMediaTitles` |
| [store.go](../../../internal/postgres/mediastore/store.go) | Definerer lageret til medielæsning | `MediaLibrary` |
