# Medieidentitet, metadata og titelmatch

[Alle pakker](README.md) · [Kildemappe](../../../internal/catalog) · [Områder og test](../areas.md)

Pakken ligger i `internal/catalog`.

Relevante områdetest omfatter `scripts/dev/check-area.sh library`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/catalog/doc.go) | Pakkens ansvar og grænser · Medieidentitet, metadata og titelmatch | — |
| [identity.go](../../../internal/catalog/identity.go) | Knytter eksterne identifikatorer til medier | `New` |
| [metadata.go](../../../internal/catalog/metadata.go) | Normaliserer metadata og kontrollerer kilder | `NormalizeMetadata` |
| [model.go](../../../internal/catalog/model.go) | Definerer katalogets fælles datatyper | `MediaKind` |
| [search.go](../../../internal/catalog/search.go) | Matcher og rangerer kandidater med normaliserede titler | `MatchesSearch` |
| [titles.go](../../../internal/catalog/titles.go) | Håndterer titler og alternative navne | `SavedTitles` |
| [validation.go](../../../internal/catalog/validation.go) | Validerer katalogdata | `boundedText` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [model_test.go](../../../internal/catalog/model_test.go) | Test · Definerer katalogets fælles datatyper | `TestVerifiedProviderIdentityValidation` |
| [search_test.go](../../../internal/catalog/search_test.go) | Test · Matcher og rangerer kandidater med normaliserede titler | `TestRankSearchMatchesLikeTheWebsiteAndPutsPrefixesFirst` |
