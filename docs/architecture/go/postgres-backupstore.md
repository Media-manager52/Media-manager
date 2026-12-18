# Backuphistorik og planlagte kopier

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/backupstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/backupstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh backups`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [automatic.go](../../../internal/postgres/backupstore/automatic.go) | Lagrer status for automatiske sikkerhedskopier | `QueueAutomaticBackup` |
| [backups.go](../../../internal/postgres/backupstore/backups.go) | Fører register over sikkerhedskopier | `CreateBackup` |
| [store.go](../../../internal/postgres/backupstore/store.go) | Definerer lageret til backuphistorik | `Backups` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [automatic_test.go](../../../internal/postgres/backupstore/automatic_test.go) | Test · Lagrer status for automatiske sikkerhedskopier | `TestOutsideRetentionKeepsDailyThenOnePerWeek` |
