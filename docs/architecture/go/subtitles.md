# Sprogkrav og kontrol af undertekster

[Alle pakker](README.md) · [Kildemappe](../../../internal/subtitles) · [Områder og test](../areas.md)

Pakken ligger i `internal/subtitles`.

Relevante områdetest omfatter `scripts/dev/check-area.sh language`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [dialogue.go](../../../internal/subtitles/dialogue.go) | Vurderer dialog i undertekstspor | `check` |
| [doc.go](../../../internal/subtitles/doc.go) | Pakkens ansvar og grænser · Sprogkrav og kontrol af undertekster | — |
| [policy.go](../../../internal/subtitles/policy.go) | Afgør krav til undertekster | `WithOriginalLanguage` |
| [sidecars.go](../../../internal/subtitles/sidecars.go) | Finder eksterne undertekstfiler | `pairSidecars` |
| [verify.go](../../../internal/subtitles/verify.go) | Kontrollerer undertekster mod kravene | `Verify` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [verify_forced_flag_test.go](../../../internal/subtitles/verify_forced_flag_test.go) | Test af markering af tvungne undertekster | `TestVerifyChecksTheContentOfATrackOnlyFlaggedForced` |
| [verify_forced_test.go](../../../internal/subtitles/verify_forced_test.go) | Test af kontrol af tvungne undertekster | `TestVerifyForcedSubtitlesDoNotSatisfyRequiredLanguage` |
| [verify_test.go](../../../internal/subtitles/verify_test.go) | Test · Kontrollerer undertekster mod kravene | `TestVerifyAcceptsEmbeddedCanonicalDanish` |
