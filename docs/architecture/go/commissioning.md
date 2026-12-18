# Klargøring af indeksudbydere

[Alle pakker](README.md) · [Kildemappe](../../../internal/commissioning) · [Områder og test](../areas.md)

Pakken ligger i `internal/commissioning`.

Relevante områdetest omfatter `scripts/dev/check-area.sh commissioning`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/commissioning/doc.go) | Pakkens ansvar og grænser · Klargøring af indeksudbydere | — |
| [newznab.go](../../../internal/commissioning/newznab.go) | Kontrollerer nye Newznab-forbindelser | `Commission` |
| [oldboys.go](../../../internal/commissioning/oldboys.go) | Kontrollerer adgang til OldBoys | `Commission` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [newznab_test.go](../../../internal/commissioning/newznab_test.go) | Test · Kontrollerer nye Newznab-forbindelser | `TestCommissionPacingDelayAllowsOnlyBoundedOrdinaryPacing` |
| [oldboys_test.go](../../../internal/commissioning/oldboys_test.go) | Test · Kontrollerer adgang til OldBoys | `TestOldBoysNativeCommissionValidatesFivePacedRequests` |
| [store_test.go](../../../internal/commissioning/store_test.go) | Hjælpefunktioner til klargøringslageret | `testStore` |
