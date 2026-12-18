# Plex-adgang til værtsmapper

[Alle pakker](README.md) · [Kildemappe](../../../internal/plexaccess) · [Områder og test](../areas.md)

Pakken ligger i `internal/plexaccess`.

Relevante områdetest omfatter `scripts/dev/check-area.sh settings`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [discovery.go](../../../internal/plexaccess/discovery.go) | Finder Plex og dens direkte adresse | `findPlex` |
| [folders.go](../../../internal/plexaccess/folders.go) | Sammenligner og tildeler adgang til mapper | `giveFolder` |
| [library_access.go](../../../internal/plexaccess/library_access.go) | Udfører biblioteksændringer og afventer Plex | `libraryChange` |
| [plexaccess.go](../../../internal/plexaccess/plexaccess.go) | Planlægger adgang mellem Cosmos, Plex og mediekilder | `Error` |
| [service.go](../../../internal/plexaccess/service.go) | Åbner Cosmos-forbindelsen til adgangsændringer | `NewService` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [plexaccess_test.go](../../../internal/plexaccess/plexaccess_test.go) | Test · Planlægger adgang mellem Cosmos, Plex og mediekilder | `TestFreshPlexGetsEveryFolderAndLibraries` |
