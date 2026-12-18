# Skemaversioner og migrationer

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/migrations) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/migrations`.

Relevante områdetest omfatter `scripts/dev/check-area.sh core`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [migrate.go](../../../internal/postgres/migrations/migrate.go) | Afvikler indlejrede skemaændringer i rækkefølge | `Migrate` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [migrate_lock_integration_test.go](../../../internal/postgres/migrations/migrate_lock_integration_test.go) | Integrationstest af låsning ved samtidige migreringer | `TestMigrationLockKeepsProductionKeyAndIsolatesTestSchemas` |
