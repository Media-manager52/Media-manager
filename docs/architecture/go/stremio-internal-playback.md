# Rene regler for aktivitet og bitrate

[Alle pakker](README.md) · [Kildemappe](../../../internal/stremio/internal/playback) · [Områder og test](../areas.md)

Pakken ligger i `internal/stremio/internal/playback`.

Relevante områdetest omfatter `scripts/dev/check-area.sh playback`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [live.go](../../../internal/stremio/internal/playback/live.go) | Afgør synlighed og afspilningsstatus og beregner bitrate | `State` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [live_test.go](../../../internal/stremio/internal/playback/live_test.go) | Test · Afgør synlighed og afspilningsstatus og beregner bitrate | `TestState` |
