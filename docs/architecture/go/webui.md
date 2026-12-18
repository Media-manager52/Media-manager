# Levering af den byggede webapp

[Alle pakker](README.md) · [Kildemappe](../../../internal/webui) · [Områder og test](../areas.md)

Pakken ligger i `internal/webui`.

Relevante områdetest omfatter `scripts/dev/check-area.sh settings`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [webui.go](../../../internal/webui/webui.go) | Serverer webfiler med komprimering og sikkerhedsheadere | `New` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [webui_test.go](../../../internal/webui/webui_test.go) | Test · Serverer webfiler med komprimering og sikkerhedsheadere | `TestAPIPathsAndWritesGoToTheAPI` |
