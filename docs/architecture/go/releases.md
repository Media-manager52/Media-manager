# Regler for klassifikation og rangering af udgivelser

[Alle pakker](README.md) · [Kildemappe](../../../internal/releases) · [Områder og test](../areas.md)

Pakken ligger i `internal/releases`.

Relevante områdetest omfatter `scripts/dev/check-area.sh search`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [disc.go](../../../internal/releases/disc.go) | Genkender hele diskudgivelser | `FullDiscRelease` |
| [doc.go](../../../internal/releases/doc.go) | Pakkens ansvar og grænser · Regler for klassifikation og rangering af udgivelser | — |
| [episode_span.go](../../../internal/releases/episode_span.go) | Læser hvilke afsnit et navn dækker | `ParseEpisodeSpan` |
| [evidence.go](../../../internal/releases/evidence.go) | Beskriver observerede fakta og regler | `ValidateRules` |
| [explain.go](../../../internal/releases/explain.go) | Forklarer hvorfor en kandidat blev valgt eller afvist | `ExplainDecision` |
| [movie_name.go](../../../internal/releases/movie_name.go) | Afgør om navnet er selve filmen eller en filmsamling | `MovieNameCarriesYear` |
| [movie_title.go](../../../internal/releases/movie_title.go) | Sammenholder filmtitler på tværs af årstalsplaceringer | `MovieTitleMatches` |
| [movie_year.go](../../../internal/releases/movie_year.go) | Afviser modstridende filmår | `ConflictingMovieYear` |
| [package.go](../../../internal/releases/package.go) | Klassificerer pakkens filer og arkivformat | `ClassifyPackageFiles` |
| [presets.go](../../../internal/releases/presets.go) | Sammensætter foruddefinerede kvalitetsregler | `Presets` |
| [ranking.go](../../../internal/releases/ranking.go) | Prioriterer kandidater efter profil og kilde | `ProviderMarksUnusable` |
| [release_group.go](../../../internal/releases/release_group.go) | Udleder udgivergruppe og tegn på dansk indhold | `ReleaseGroup` |
| [sanitize.go](../../../internal/releases/sanitize.go) | Fjerner adgangsoplysninger fra observationer | `SanitizeObservation` |
| [subtitle_ranking.go](../../../internal/releases/subtitle_ranking.go) | Vægter tegn på danske undertekster | `RankForDanishSubtitles` |
| [title.go](../../../internal/releases/title.go) | Matcher titler og fortolker kvalitetsmærker | `CanonicalResolution` |
| [title_index.go](../../../internal/releases/title_index.go) | Indekserer titelvarianter til hurtige opslag | `NewTitleIndex` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [disc_test.go](../../../internal/releases/disc_test.go) | Test · Genkender hele diskudgivelser | `TestFullDiscRelease` |
| [episode_span_test.go](../../../internal/releases/episode_span_test.go) | Test · Læser hvilke afsnit et navn dækker | `TestParseEpisodeSpan` |
| [evidence_test.go](../../../internal/releases/evidence_test.go) | Test · Beskriver observerede fakta og regler | `TestRequiredUnknownIsHeldAndPreferenceIsExplainable` |
| [explain_test.go](../../../internal/releases/explain_test.go) | Test · Forklarer hvorfor en kandidat blev valgt eller afvist | `TestEvaluateExplanationIsAdditiveAndKeepsSelectionScores` |
| [movie_name_test.go](../../../internal/releases/movie_name_test.go) | Test · Afgør om navnet er selve filmen eller en filmsamling | `TestMovieNameCarriesYear` |
| [movie_title_test.go](../../../internal/releases/movie_title_test.go) | Test · Sammenholder filmtitler på tværs af årstalsplaceringer | `TestMovieTitleMatchesOnlyCanonicalYearRelocation` |
| [movie_year_test.go](../../../internal/releases/movie_year_test.go) | Test · Afviser modstridende filmår | `TestConflictingMovieYearUsesReleaseYearAfterSavedTitle` |
| [package_test.go](../../../internal/releases/package_test.go) | Test · Klassificerer pakkens filer og arkivformat | `TestClassifyPackageFiles` |
| [parse_fuzz_test.go](../../../internal/releases/parse_fuzz_test.go) | Test af tilfældige input til fortolkning | `FuzzInferTitleFacts` |
| [presets_test.go](../../../internal/releases/presets_test.go) | Test · Sammensætter foruddefinerede kvalitetsregler | `TestPresetsContainOnlySoftRules` |
| [rank_options_test.go](../../../internal/releases/rank_options_test.go) | Test af valgmuligheder for rangering | `TestRankWithPrefersReliableIndexerOnlyOnEqualScore` |
| [release_group_test.go](../../../internal/releases/release_group_test.go) | Test · Udleder udgivergruppe og tegn på dansk indhold | `TestReleaseGroup` |
| [subtitle_ranking_test.go](../../../internal/releases/subtitle_ranking_test.go) | Test · Vægter tegn på danske undertekster | `TestDanishRankingUsesCluesWithoutChangingEvidenceOrEligibility` |
| [title_index_test.go](../../../internal/releases/title_index_test.go) | Test · Indekserer titelvarianter til hurtige opslag | `TestTitleIndexFindsWhatTitleMatchesAccepts` |
| [title_test.go](../../../internal/releases/title_test.go) | Test · Matcher titler og fortolker kvalitetsmærker | `TestSeasonPackDoesNotBecomeEpisode` |
