# Læsning i Servarr-format

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/servarrstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/servarrstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh servarr`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [servarr.go](../../../internal/postgres/servarrstore/servarr.go) | Læser film og serier i Servarr-format | `ListServarrMovies` |
| [store.go](../../../internal/postgres/servarrstore/store.go) | Definerer læseadgang for Servarr | `ServarrViews` |
