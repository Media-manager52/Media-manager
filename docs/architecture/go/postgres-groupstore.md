# Historik for danske udgivergrupper

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/groupstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/groupstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh search`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [danish_groups.go](../../../internal/postgres/groupstore/danish_groups.go) | Vedligeholder danske udgivergrupper | `Downloads` |
| [store.go](../../../internal/postgres/groupstore/store.go) | Definerer lageret til danske udgivergrupper | `GroupHistory` |
