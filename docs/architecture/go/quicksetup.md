# Anbefalet opsætning

[Alle pakker](README.md) · [Kildemappe](../../../internal/quicksetup) · [Områder og test](../areas.md)

Pakken ligger i `internal/quicksetup`.

Relevante områdetest omfatter `scripts/dev/check-area.sh settings`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [destinations.go](../../../internal/quicksetup/destinations.go) | Foreslår destinationer og vælger Plex-sektion | `LibraryFolder` |
| [library.go](../../../internal/quicksetup/library.go) | Planlægger oprettelse af bibliotek | `newLibraryStep` |
| [plex.go](../../../internal/quicksetup/plex.go) | Åbner Plex, gennemser mapper og opretter sektioner | `Sections` |
| [profiles.go](../../../internal/quicksetup/profiles.go) | Foreslår en dansk kvalitetsprofil | `profileStep` |
| [proof.go](../../../internal/quicksetup/proof.go) | Beviser at destinationen kan ses fra kilden | `proveDestination` |
| [roots.go](../../../internal/quicksetup/roots.go) | Vælger standardrod for hvert bibliotek | `hasDefaultRoot` |
| [service.go](../../../internal/quicksetup/service.go) | Koordinerer trinene i hurtig opsætning | `Run` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [service_test.go](../../../internal/quicksetup/service_test.go) | Test · Koordinerer trinene i hurtig opsætning | `TestRecommendedSetupProvesFoldersAndCreatesWhatIsMissing` |
