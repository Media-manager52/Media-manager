# Klargøring, legitimationsoplysninger og kvoter

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/commissioningstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/commissioningstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh commissioning`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [commission.go](../../../internal/postgres/commissioningstore/commission.go) | Gemmer resultat af klargøring af udbyder | `CompleteNewznabCommission` |
| [indexer_budget.go](../../../internal/postgres/commissioningstore/indexer_budget.go) | Lagrer udbyderens forespørgselsbudget | `LoadIndexerBudget` |
| [indexer_settings.go](../../../internal/postgres/commissioningstore/indexer_settings.go) | Gemmer udbyderens konfiguration | `UpdateIndexerSettings` |
| [oldboys.go](../../../internal/postgres/commissioningstore/oldboys.go) | Lagrer klargøring af OldBoys | `OldBoysMediaAllowed` |
| [oldboys_credentials.go](../../../internal/postgres/commissioningstore/oldboys_credentials.go) | Gemmer beskyttede OldBoys-oplysninger | `OldBoysCredentialStatus` |
| [store.go](../../../internal/postgres/commissioningstore/store.go) | Definerer lageret til udbyderopsætning | `Commissioning` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [helpers_test.go](../../../internal/postgres/commissioningstore/helpers_test.go) | Hjælpere til udbydertest | `Close` |
| [indexer_budget_integration_test.go](../../../internal/postgres/commissioningstore/indexer_budget_integration_test.go) | Integrationstest · Lagrer udbyderens forespørgselsbudget | `TestSaveIndexerBudgetFailingStreak` |
| [newznab_credentials_migration_integration_test.go](../../../internal/postgres/commissioningstore/newznab_credentials_migration_integration_test.go) | Integrationstest af migrering af Newznab-adgangsoplysninger | `TestNewznabCredentialMigrationPreservesObservationsAndIsIdempotent` |
| [oldboys_test.go](../../../internal/postgres/commissioningstore/oldboys_test.go) | Test · Lagrer klargøring af OldBoys | `TestOldBoysScopeIsDanishOriginalMoviesAndSeriesOnly` |
