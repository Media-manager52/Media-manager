# Hændelseskø, reservationer og oprydning

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/outboxstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/outboxstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh core`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [lease.go](../../../internal/postgres/outboxstore/lease.go) | Afslutter, udsætter eller forlænger reservationen af et køjob | `CompleteOutbox` |
| [outbox.go](../../../internal/postgres/outboxstore/outbox.go) | Reserverer ventende job på tværs af køer eller fra én kø | `ClaimOutbox` |
| [outbox_retention.go](../../../internal/postgres/outboxstore/outbox_retention.go) | Rydder historiske køposter | `DeleteCompletedOutboxHistory` |
| [outbox_stale.go](../../../internal/postgres/outboxstore/outbox_stale.go) | Håndterer køposter der er gået i stå | `StaleOutboxSummary` |
| [outbox_timing.go](../../../internal/postgres/outboxstore/outbox_timing.go) | Opgør tidsforbruget for køjob | `OutboxTimings` |
| [seerr.go](../../../internal/postgres/outboxstore/seerr.go) | Håndterer Seerr-job i køen | `MarkSeerrDelivery` |
| [store.go](../../../internal/postgres/outboxstore/store.go) | Definerer lageret til den vedvarende jobkø | `Outbox` |
