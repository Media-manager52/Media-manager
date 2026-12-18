# Grundlag for ejerbeskeder

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/noticestore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/noticestore`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [notices.go](../../../internal/postgres/noticestore/notices.go) | Gemmer og opdaterer ejerbeskeder | `IndexerFailures` |
| [store.go](../../../internal/postgres/noticestore/store.go) | Definerer beskedlageret | `Notices` |
