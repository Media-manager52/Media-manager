# Udbydernes søgemuligheder, køer og kvoter

[Alle pakker](README.md) · [Kildemappe](../../../internal/indexers) · [Områder og test](../areas.md)

Pakken ligger i `internal/indexers`.

Relevante områdetest omfatter `scripts/dev/check-area.sh search`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [acquire.go](../../../internal/indexers/acquire.go) | Reserverer en plads før en forespørgsel | `Acquire` |
| [budget_rules.go](../../../internal/indexers/budget_rules.go) | Afgør kvoter og ventetid for forespørgsler | `Error` |
| [contracts.go](../../../internal/indexers/contracts.go) | Definerer søgeformer, parametre og kapabiliteter | `Supports` |
| [doc.go](../../../internal/indexers/doc.go) | Pakkens ansvar og grænser · Udbydernes søgemuligheder, køer og kvoter | — |
| [lane_state.go](../../../internal/indexers/lane_state.go) | Holder styr på hver køs pladser og forbrug | `BackgroundQueryLimit` |
| [outcome.go](../../../internal/indexers/outcome.go) | Opdaterer planlægningen efter svar eller fejl | `Record` |
| [page_limit.go](../../../internal/indexers/page_limit.go) | Begrænser antal sider i en søgning | `SearchPageLimit` |
| [provider_limits.go](../../../internal/indexers/provider_limits.go) | Reserverer kapacitet under udbyderens grænser | `ProviderReservationsSince` |
| [retry_after.go](../../../internal/indexers/retry_after.go) | Fortolker Retry-After og beregner næste forsøg | `ParseRetryAfter` |
| [scheduler.go](../../../internal/indexers/scheduler.go) | Definerer planlæggerens tilstand og udfald | `Workload` |
| [scheduler_config.go](../../../internal/indexers/scheduler_config.go) | Initialiserer planlæggeren og styrer samtidighed | `NewScheduler` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [background_limit_test.go](../../../internal/indexers/background_limit_test.go) | Test af grænse for baggrundskald | `TestBackgroundQueryLimitIsSixtyPercentAndAtLeastOne` |
| [pacing_concurrency_test.go](../../../internal/indexers/pacing_concurrency_test.go) | Test af samtidighed i køernes tidsstyring | `TestConcurrentReservationsNeverOvershootLimit` |
| [pacing_test.go](../../../internal/indexers/pacing_test.go) | Test af afstand mellem kald | `TestReservationRefusedAtLimitWithoutConsumingBudget` |
| [provider_limits_test.go](../../../internal/indexers/provider_limits_test.go) | Test · Reserverer kapacitet under udbyderens grænser | `TestProviderProbesNeverAccumulateUnusedHours` |
| [scheduler_budget_floor_test.go](../../../internal/indexers/scheduler_budget_floor_test.go) | Test af planlæggerens minimumsbudget | `TestIndexerBudgetPacingFloorPerKind` |
| [scheduler_test.go](../../../internal/indexers/scheduler_test.go) | Test · Definerer planlæggerens tilstand og udfald | `TestSchedulerAllowsOnlyOneInflightPerIndexer` |
