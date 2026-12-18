# Beskyttelse af integrationsnøgler

[Alle pakker](README.md) · [Kildemappe](../../../internal/integrationsecrets) · [Områder og test](../areas.md)

Pakken ligger i `internal/integrationsecrets`.

Relevante områdetest omfatter `scripts/dev/check-area.sh settings`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [keyfile.go](../../../internal/integrationsecrets/keyfile.go) | Læser og opretter nøglefil til integrationer | `EnsureKeyFile` |
| [service.go](../../../internal/integrationsecrets/service.go) | Beskytter og henter adgangsoplysninger til integrationer | `New` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [keyfile_test.go](../../../internal/integrationsecrets/keyfile_test.go) | Test · Læser og opretter nøglefil til integrationer | `TestEnsureKeyFileCreatesAPrivateKeyOnFirstStart` |
| [service_test.go](../../../internal/integrationsecrets/service_test.go) | Test · Beskytter og henter adgangsoplysninger til integrationer | `TestSecretsAreEncryptedAndBoundToTheirIntegration` |
