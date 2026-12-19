# Målinger af streams

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/measurementstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/measurementstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh search`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [store.go](../../../internal/postgres/measurementstore/store.go) | Definerer lageret til streammålinger | `Measurements` |
| [stream_measurements.go](../../../internal/postgres/measurementstore/stream_measurements.go) | Gemmer og henter målte streamegenskaber | `SaveStreamMeasurement` |
| [training.go](../../../internal/postgres/measurementstore/training.go) | Henter de seneste målinger én gang pr. NZB | `RecentStreamSamples` |
