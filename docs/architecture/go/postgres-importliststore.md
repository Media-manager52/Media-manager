# Importlister og synkronisering

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/importliststore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/importliststore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh lists`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [entries.go](../../../internal/postgres/importliststore/entries.go) | Lagrer poster i importlister | `RecordImportListRead` |
| [importlists.go](../../../internal/postgres/importliststore/importlists.go) | Administrerer importlisternes definitioner | `CreateImportList` |
| [mdblist.go](../../../internal/postgres/importliststore/mdblist.go) | Gemmer MDBList-konfiguration | `CreateMDBList` |
| [store.go](../../../internal/postgres/importliststore/store.go) | Definerer lageret til importlister | `ImportLists` |
| [sync_queue.go](../../../internal/postgres/importliststore/sync_queue.go) | Planlægger synkronisering af lister | `QueueDueImportListSyncs` |
