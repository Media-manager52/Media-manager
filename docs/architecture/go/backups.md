# Sikkerhedskopiering og eksternt lager

[Alle pakker](README.md) · [Kildemappe](../../../internal/backups) · [Områder og test](../areas.md)

Pakken ligger i `internal/backups`.

Relevante områdetest omfatter `scripts/dev/check-area.sh backups`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [before_upgrade.go](../../../internal/backups/before_upgrade.go) | Tager sikkerhedskopi før opgradering | `BeforeUpgrade` |
| [crypto.go](../../../internal/backups/crypto.go) | Krypterer og dekrypterer sikkerhedskopier | `ParseKey` |
| [doc.go](../../../internal/backups/doc.go) | Pakkens ansvar og grænser · Sikkerhedskopiering og eksternt lager | — |
| [keyfile.go](../../../internal/backups/keyfile.go) | Håndterer backupnøglens fil | `EnsureKeyFile` |
| [offsite.go](../../../internal/backups/offsite.go) | Styrer kopiering til eksternt lager | `NewOffsite` |
| [s3.go](../../../internal/backups/s3.go) | Sender sikkerhedskopier til S3 | `Put` |
| [service.go](../../../internal/backups/service.go) | Koordinerer oprettelse og opbevaring af sikkerhedskopier | `Run` |
| [webdav.go](../../../internal/backups/webdav.go) | Overfører sikkerhedskopier via WebDAV | `Put` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [before_upgrade_test.go](../../../internal/backups/before_upgrade_test.go) | Test · Tager sikkerhedskopi før opgradering | `TestPruneBeforeUpgradeKeepsTheNewestCopiesAndNothingElse` |
| [crypto_test.go](../../../internal/backups/crypto_test.go) | Test · Krypterer og dekrypterer sikkerhedskopier | `TestEncryptedBackupRoundTripAndAuthentication` |
| [keyfile_test.go](../../../internal/backups/keyfile_test.go) | Test · Håndterer backupnøglens fil | `TestEnsureKeyFileCreatesAValidKeyOnce` |
| [offsite_test.go](../../../internal/backups/offsite_test.go) | Test · Styrer kopiering til eksternt lager | `TestOffsiteUploadsRefuseRedirects` |
| [prune_test.go](../../../internal/backups/prune_test.go) | Test af oprydning i gamle sikkerhedskopier | `TestPruneAutomaticRemovesOnlyAutomaticBackupFiles` |
| [service_test.go](../../../internal/backups/service_test.go) | Test · Koordinerer oprettelse og opbevaring af sikkerhedskopier | `TestCreateAndVerifyUsesIsolatedRestoreLifecycle` |
