# Indstillinger under drift

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/runtimestore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/runtimestore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh settings`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [runtime_settings.go](../../../internal/postgres/runtimestore/runtime_settings.go) | Gemmer indstillinger der kan ændres under drift | `RuntimeSetting` |
| [store.go](../../../internal/postgres/runtimestore/store.go) | Definerer lageret til driftsindstillinger | `RuntimeSettings` |
