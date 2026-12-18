# Seerkonti og tokens

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/accountstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/accountstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh stremio`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [addon_settings.go](../../../internal/postgres/accountstore/addon_settings.go) | Gemmer seernes indstillinger for tilføjelsen | `GetStreamingAddonSettings` |
| [import_viewers.go](../../../internal/postgres/accountstore/import_viewers.go) | Importerer seerkonti | `ImportLegacyStreamingViewers` |
| [rotate_token.go](../../../internal/postgres/accountstore/rotate_token.go) | Udskifter en seers token | `RotateStreamingViewerToken` |
| [store.go](../../../internal/postgres/accountstore/store.go) | Definerer lageret til seerkonti | `Accounts` |
| [viewer_lookup.go](../../../internal/postgres/accountstore/viewer_lookup.go) | Lister seere og finder seeren ud fra hash af token | `ListStreamingViewers` |
| [viewer_write.go](../../../internal/postgres/accountstore/viewer_write.go) | Skriver ændringer til seerkonti | `CreateStreamingViewer` |
| [viewers.go](../../../internal/postgres/accountstore/viewers.go) | Definerer seerposter, fejl og fælles felter | `scanStreamingViewer` |
