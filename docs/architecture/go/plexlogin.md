# Login via Plex

[Alle pakker](README.md) · [Kildemappe](../../../internal/plexlogin) · [Områder og test](../areas.md)

Pakken ligger i `internal/plexlogin`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service.go](../../../internal/plexlogin/service.go) | Styrer login via Plex | `Start` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service_test.go](../../../internal/plexlogin/service_test.go) | Test · Styrer login via Plex | `TestPlexLoginFindsTheBestReachableAddress` |
