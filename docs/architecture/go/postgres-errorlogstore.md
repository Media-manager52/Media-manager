# Fejllog

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/errorlogstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/errorlogstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh overview`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [error_log.go](../../../internal/postgres/errorlogstore/error_log.go) | Gemmer og læser fejlposter | `ErrorLog` |
| [store.go](../../../internal/postgres/errorlogstore/store.go) | Definerer lageret til fejlloggen | `ErrorLogs` |
