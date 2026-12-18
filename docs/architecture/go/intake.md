# Modtagelse af ønsker fra lister og Seerr

[Alle pakker](README.md) · [Kildemappe](../../../internal/intake) · [Områder og test](../areas.md)

Pakken ligger i `internal/intake`.

Relevante områdetest omfatter `scripts/dev/check-area.sh seerr`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/intake/doc.go) | Pakkens ansvar og grænser · Modtagelse af ønsker fra lister og Seerr | — |
| [import_lists.go](../../../internal/intake/import_lists.go) | Omsætter lister til indgående ønsker | `Handle` |
| [seerr.go](../../../internal/intake/seerr.go) | Behandler ønsker fra Seerr | `Handle` |
| [seerr_http.go](../../../internal/intake/seerr_http.go) | Håndterer HTTP-kald til Seerr ved indlæsning | `SeerrProviderOrNil` |
| [seerr_status.go](../../../internal/intake/seerr_status.go) | Oversætter Seerrs status for ønsker | `Handle` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [import_lists_test.go](../../../internal/intake/import_lists_test.go) | Test · Omsætter lister til indgående ønsker | `TestImportListKeepsPendingTitlesWhenMetadataIsUnconfigured` |
| [seerr_status_test.go](../../../internal/intake/seerr_status_test.go) | Test · Oversætter Seerrs status for ønsker | `TestSeerrStatusServicePublishesConfirmedSeasonsThenPartial` |
| [seerr_test.go](../../../internal/intake/seerr_test.go) | Test · Behandler ønsker fra Seerr | `TestSeerrRequestHashRepresentationOmitsRoutingFields` |
