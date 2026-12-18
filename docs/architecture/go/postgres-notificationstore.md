# Notifikationsmål og hændelser

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/notificationstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/notificationstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh notifications`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [notifications.go](../../../internal/postgres/notificationstore/notifications.go) | Administrerer notifikationer og deres mål | `RedactNotificationEndpoint` |
| [store.go](../../../internal/postgres/notificationstore/store.go) | Definerer notifikationslageret | `Notifications` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [notifications_test.go](../../../internal/postgres/notificationstore/notifications_test.go) | Test · Administrerer notifikationer og deres mål | `TestRedactNotificationEndpoint` |
