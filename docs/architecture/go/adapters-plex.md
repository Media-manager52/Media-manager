# Plex Media Server og biblioteker

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/plex) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/plex`.

Relevante områdetest omfatter `scripts/dev/check-area.sh publication`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client.go](../../../internal/adapters/plex/client.go) | Opretter klient til Plex Media Server | `New` |
| [confirm_movie.go](../../../internal/adapters/plex/confirm_movie.go) | Bekræfter film i Plex | `Confirm` |
| [confirm_series.go](../../../internal/adapters/plex/confirm_series.go) | Bekræfter serier og episoder i Plex | `ConfirmSeries` |
| [doc.go](../../../internal/adapters/plex/doc.go) | Pakkens ansvar og grænser · Plex Media Server og biblioteker | — |
| [folder_walk.go](../../../internal/adapters/plex/folder_walk.go) | Gennemgår Plex-mapper | `itemsAtPath` |
| [guid.go](../../../internal/adapters/plex/guid.go) | Fortolker Plex-identifikatorer | `unidentifiedItemGUID` |
| [section_items.go](../../../internal/adapters/plex/section_items.go) | Læser indhold i bibliotekets sektioner | `ItemAtPath` |
| [section_management.go](../../../internal/adapters/plex/section_management.go) | Administrerer bibliotekssektioner | `Browse` |
| [transport.go](../../../internal/adapters/plex/transport.go) | Sender HTTP-kald til Plex-serveren | `get` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client_test.go](../../../internal/adapters/plex/client_test.go) | Test · Opretter klient til Plex Media Server | `TestConfirmationRequiresPathAndIdentity` |
| [library_edit_test.go](../../../internal/adapters/plex/library_edit_test.go) | Test af ændringer af Plex-bibliotek | `TestCreateSectionAndAddLocationSendPlexsOwnParameters` |
