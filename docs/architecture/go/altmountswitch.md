# Skift af AltMount

[Alle pakker](README.md) · [Kildemappe](../../../internal/altmountswitch) · [Områder og test](../areas.md)

Pakken ligger i `internal/altmountswitch`.

Relevante områdetest omfatter `scripts/dev/check-area.sh settings`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [switch.go](../../../internal/altmountswitch/switch.go) | Koordinerer skift mellem AltMount-forbindelser | `Kind` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [switch_test.go](../../../internal/altmountswitch/switch_test.go) | Test · Koordinerer skift mellem AltMount-forbindelser | `TestKindAndCanSwitch` |
