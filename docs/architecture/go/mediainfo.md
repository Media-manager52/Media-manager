# Undersøgelse af mediefiler og spor

[Alle pakker](README.md) · [Kildemappe](../../../internal/mediainfo) · [Områder og test](../areas.md)

Pakken ligger i `internal/mediainfo`.

Relevante områdetest omfatter `scripts/dev/check-area.sh language`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [complete.go](../../../internal/mediainfo/complete.go) | Vurderer om filens mediedata er komplette | `TooShort` |
| [doc.go](../../../internal/mediainfo/doc.go) | Pakkens ansvar og grænser · Undersøgelse af mediefiler og spor | — |
| [normalize.go](../../../internal/mediainfo/normalize.go) | Ensretter aflæste mediedata | `trackValues` |
| [probe.go](../../../internal/mediainfo/probe.go) | Koordinerer undersøgelse af en mediefil | `NewProbe` |
| [probe_limits.go](../../../internal/mediainfo/probe_limits.go) | Afgrænser ressourcer til medieundersøgelser | `Write` |
| [probe_parse.go](../../../internal/mediainfo/probe_parse.go) | Fortolker resultatet fra medieværktøjet | `Parse` |
| [probe_run.go](../../../internal/mediainfo/probe_run.go) | Kører værktøjet der undersøger filen | `CountSubtitleCues` |
| [probe_source.go](../../../internal/mediainfo/probe_source.go) | Vælger kilde til medieundersøgelsen | `close` |
| [video.go](../../../internal/mediainfo/video.go) | Beskriver videosporets egenskaber | `PrimaryVideo` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [complete_test.go](../../../internal/mediainfo/complete_test.go) | Test · Vurderer om filens mediedata er komplette | `TestTooShort` |
| [nuvio_addon_contract_test.go](../../../internal/mediainfo/nuvio_addon_contract_test.go) | Test af Nuvios krav til mediedata | `TestNuvioAddonReadsTheseEvidenceFacts` |
| [probe_test.go](../../../internal/mediainfo/probe_test.go) | Test · Koordinerer undersøgelse af en mediefil | `TestParseDerivesBoundedQualityFacts` |
