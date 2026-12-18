# Revisionsspor for ændringer i integrationer

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres/auditstore) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres/auditstore`.

Relevante områdetest omfatter `scripts/dev/check-area.sh settings`.

Pakken deler forbindelsespulje med [det fælles lager](postgres.md). Den må kun importere `dbcore` fra databaselaget. Se også [databasekortet](../database.md).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [plex_access.go](../../../internal/postgres/auditstore/plex_access.go) | Registrerer ændret Plex-adgang og skift af AltMount | `RecordPlexAccessFix` |
| [store.go](../../../internal/postgres/auditstore/store.go) | Definerer lageret til ændringshistorik | `IntegrationAudit` |
| [usenet_servers.go](../../../internal/postgres/auditstore/usenet_servers.go) | Låser og registrerer ændringer i Usenet-servere | `LockUsenetServerChanges` |
