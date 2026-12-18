# Filnavne, stier og filhandlinger

[Alle pakker](README.md) · [Kildemappe](../../../internal/library) · [Områder og test](../areas.md)

Pakken ligger i `internal/library`.

Relevante områdetest omfatter `scripts/dev/check-area.sh publication`, `scripts/dev/check-area.sh library`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/library/doc.go) | Pakkens ansvar og grænser · Filnavne, stier og filhandlinger | — |
| [naming.go](../../../internal/library/naming.go) | Danner sikre filnavne for film og episoder | `RenderMovie` |
| [paths.go](../../../internal/library/paths.go) | Validerer relative stier og planer for symbolske links | `ValidateRelative` |
| [publish_batch.go](../../../internal/library/publish_batch.go) | Forhåndstjekker og publicerer flere links samlet | `PreflightBatch` |
| [regular_file.go](../../../internal/library/regular_file.go) | Undersøger og flytter almindelige filer | `MoveRegularFile` |
| [regular_fingerprint.go](../../../internal/library/regular_fingerprint.go) | Kontrollerer filindhold og fingeraftryk før sletning | `RemoveRegularFile` |
| [regular_transfer.go](../../../internal/library/regular_transfer.go) | Overfører almindelige filer mellem placeringer | `TransferRegularFile` |
| [symlink_moves.go](../../../internal/library/symlink_moves.go) | Flytter eller fjerner symbolske links | `RemoveSymlink` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [naming_test.go](../../../internal/library/naming_test.go) | Test · Danner sikre filnavne for film og episoder | `TestRenderMovieDeterministicNaming` |
| [paths_test.go](../../../internal/library/paths_test.go) | Test · Validerer relative stier og planer for symbolske links | `TestValidateRelativeRejectsEscapes` |
| [publication_test.go](../../../internal/library/publication_test.go) | Test af publicering i biblioteket | `TestValidatePlanRequiresContainedCleanAbsoluteRoots` |
