# Tilstande og afgrænsning af arbejdsgange

[Alle pakker](README.md) · [Kildemappe](../../../internal/workflows) · [Områder og test](../areas.md)

Pakken ligger i `internal/workflows`.

Relevante områdetest omfatter `scripts/dev/check-area.sh rounds`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/workflows/doc.go) | Pakkens ansvar og grænser · Tilstande og afgrænsning af arbejdsgange | — |
| [model.go](../../../internal/workflows/model.go) | Definerer arbejdsgange, tilstande og overgange | `OwnerAttentionState` |
| [scope.go](../../../internal/workflows/scope.go) | Afgrænser hvilke medier en arbejdsgang omfatter | `SeasonVariant` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [model_test.go](../../../internal/workflows/model_test.go) | Test · Definerer arbejdsgange, tilstande og overgange | `TestWorkflowCannotSkipVerification` |
| [scope_test.go](../../../internal/workflows/scope_test.go) | Test · Afgrænser hvilke medier en arbejdsgang omfatter | `TestParseVariantRecognizesScopes` |
