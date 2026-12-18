# Kontrol af kodegrænser og dokumentation

[Alle pakker](README.md) · [Kildemappe](../../../internal/architecture) · [Områder og test](../areas.md)

Pakken ligger i `internal/architecture`.

Relevante områdetest omfatter `scripts/dev/check-area.sh core`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [allowlist.go](../../../internal/architecture/allowlist.go) | Registrerer konkrete undtagelser fra arkitekturreglerne | `knownImportViolations` |
| [doc.go](../../../internal/architecture/doc.go) | Pakkens ansvar og grænser · Kontrol af kodegrænser og dokumentation | — |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [architecture_test.go](../../../internal/architecture/architecture_test.go) | Test af afhængigheder, lagdeling og filstørrelser | `TestLayerBoundaries` |
| [areas_test.go](../../../internal/architecture/areas_test.go) | Test af områdekort og isolation mellem databasens delpakker | `TestAreaMapIsCurrent` |
| [go_guide_export_test.go](../../../internal/architecture/go_guide_export_test.go) | Eksport af filguiden til selvstændig HTML | `exportGuide` |
| [go_guide_symbols_test.go](../../../internal/architecture/go_guide_symbols_test.go) | Symbolopslag og linjenumre til filguiden | `guideSymbols` |
| [go_guide_test.go](../../../internal/architecture/go_guide_test.go) | Test af fuld dækning af Go-filer, pakkesider og indgange | `TestGoGuide` |
