# Søgning, valg, hentning og afstemning

[Alle pakker](README.md) · [Kildemappe](../../../internal/acquisition) · [Områder og test](../areas.md)

Pakken ligger i `internal/acquisition`.

Relevante områdetest omfatter `scripts/dev/check-area.sh search`, `scripts/dev/check-area.sh rounds`, `scripts/dev/check-area.sh repairs`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [altmount_auto_retry.go](../../../internal/acquisition/altmount_auto_retry.go) | Gentager udvalgte AltMount-fejl automatisk | `altMountBusyFailure` |
| [altmount_repair.go](../../../internal/acquisition/altmount_repair.go) | Reparerer import i AltMount | `HandleSweep` |
| [browse.go](../../../internal/acquisition/browse.go) | Koordinerer opslag efter udgivelser til visning | `Valid` |
| [browse_availability.go](../../../internal/acquisition/browse_availability.go) | Kontrollerer om forslag er tilgængelige | `filterBrowseGrabBudgets` |
| [browse_boxing.go](../../../internal/acquisition/browse_boxing.go) | Finder bokseudgivelser | `parseBoxingCard` |
| [browse_capacity.go](../../../internal/acquisition/browse_capacity.go) | Begrænser samtidige liveopslag | `acquireSearchSlot` |
| [browse_choices.go](../../../internal/acquisition/browse_choices.go) | Sammensætter brugerens valgmuligheder | `persistChoices` |
| [browse_deadline.go](../../../internal/acquisition/browse_deadline.go) | Fordeler tid på opslag under en tidsfrist | `waitForBrowseProviders` |
| [browse_download.go](../../../internal/acquisition/browse_download.go) | Henter den valgte udgivelse | `Download` |
| [browse_enrich.go](../../../internal/acquisition/browse_enrich.go) | Supplerer uafklarede sprog med et begrænset NFO-opslag | `backgroundNFO` |
| [browse_evidence.go](../../../internal/acquisition/browse_evidence.go) | Genbruger sprog og NZB-hash for præcis den fundne udgave | `streamEvidence` |
| [browse_fight.go](../../../internal/acquisition/browse_fight.go) | Fortolker og matcher kampkort ud fra kæmpere og stævne | `parseFightCard` |
| [browse_match.go](../../../internal/acquisition/browse_match.go) | Matcher forslag med det ønskede medie | `browseMatches` |
| [browse_oldboys.go](../../../internal/acquisition/browse_oldboys.go) | Henter forslag fra OldBoys | `oldBoysBrowseInput` |
| [browse_oldboys_match.go](../../../internal/acquisition/browse_oldboys_match.go) | Matcher OldBoys-resultater med forespørgslen | `browseNumbering` |
| [browse_oldboys_series.go](../../../internal/acquisition/browse_oldboys_series.go) | Finder serier hos OldBoys | `oldBoysSeries` |
| [browse_query.go](../../../internal/acquisition/browse_query.go) | Bygger søgetekster til visning | `search` |
| [browse_search.go](../../../internal/acquisition/browse_search.go) | Sender søgninger til udbyderne | `browseNewznab` |
| [browse_season.go](../../../internal/acquisition/browse_season.go) | Finder samlede sæsoner | `seasonHasEpisode` |
| [browse_service.go](../../../internal/acquisition/browse_service.go) | Definerer visningstjenesten og dens mellemlagre | `Browse` |
| [browse_sports.go](../../../internal/acquisition/browse_sports.go) | Genkender sportsudsendelser | `sportsExtra` |
| [connection_check.go](../../../internal/acquisition/connection_check.go) | Kontrollerer integrationsforbindelser | `CheckAltMount` |
| [danish_groups.go](../../../internal/acquisition/danish_groups.go) | Håndterer danske udgivergrupper | `holdUnlikelyDanishGroups` |
| [derived_facts.go](../../../internal/acquisition/derived_facts.go) | Udleder yderligere fakta om kandidater | `replaceDerivedFact` |
| [doc.go](../../../internal/acquisition/doc.go) | Pakkens ansvar og grænser · Søgning, valg, hentning og afstemning | — |
| [dryrun.go](../../../internal/acquisition/dryrun.go) | Simulerer valg før anskaffelse | `DryRunWorkflow` |
| [edition_check.go](../../../internal/acquisition/edition_check.go) | Sammenholder målt opløsning med krav til udgaven | `editionResolutionMismatch` |
| [episode_numbering.go](../../../internal/acquisition/episode_numbering.go) | Afklarer afsnitsnumre i søgninger | `numberedSearchRequest` |
| [feed_match.go](../../../internal/acquisition/feed_match.go) | Matcher feedposter med ønskede medier | `newFeedTitles` |
| [feed_pacing.go](../../../internal/acquisition/feed_pacing.go) | Fordeler feedkald over tid | `feedStreamInterval` |
| [feed_read.go](../../../internal/acquisition/feed_read.go) | Læser feedposter fra udbydere | `waitingTitles` |
| [feed_streams.go](../../../internal/acquisition/feed_streams.go) | Fordeler kategorier på feedforespørgsler | `SingleFeedRequest` |
| [feed_watch.go](../../../internal/acquisition/feed_watch.go) | Driver den periodiske indlæsning af feeds | `Run` |
| [nfo_check.go](../../../internal/acquisition/nfo_check.go) | Efterprøver kandidater ud fra NFO-oplysninger | `checkSelectedNFO` |
| [nzb_cache.go](../../../internal/acquisition/nzb_cache.go) | Genbruger hentede NZB-data | `NewNZBCache` |
| [oldboys.go](../../../internal/acquisition/oldboys.go) | Bygger OldBoys-klient og afgrænser søgning til kataloget | `newOldBoysClient` |
| [plex_altmount.go](../../../internal/acquisition/plex_altmount.go) | Kontrollerer om Plex kan se AltMount-mapper | `PlexFolders` |
| [reconcile_altmount.go](../../../internal/acquisition/reconcile_altmount.go) | Afstemmer importstatus med AltMount | `CheckAltMountMount` |
| [reconcile_assets.go](../../../internal/acquisition/reconcile_assets.go) | Afstemmer importerede mediefiler | `releaseAttributableQueueFailure` |
| [reconcile_inspect.go](../../../internal/acquisition/reconcile_inspect.go) | Undersøger resultatet af importen | `HandleRetainedOutputReverification` |
| [reconcile_inventory.go](../../../internal/acquisition/reconcile_inventory.go) | Sammenholder registrerede filer med det fundne indhold | `authorizedOutputRoot` |
| [reconcile_job.go](../../../internal/acquisition/reconcile_job.go) | Modtager og behandler afstemningsjob | `Handle` |
| [repair_audio_upgrade.go](../../../internal/acquisition/repair_audio_upgrade.go) | Planlægger forbedring af lydspor | `audioUpgradeSweep` |
| [repair_missing.go](../../../internal/acquisition/repair_missing.go) | Forsøger at reparere manglende medier | `missingFileSweep` |
| [repair_paths.go](../../../internal/acquisition/repair_paths.go) | Håndterer stier under reparation | `sectionLocations` |
| [repair_unmanaged.go](../../../internal/acquisition/repair_unmanaged.go) | Undersøger filer uden for den normale styring | `HandleUnmanagedRemoval` |
| [repair_unmanaged_index.go](../../../internal/acquisition/repair_unmanaged_index.go) | Indekserer ikke-administrerede filer til reparation | `rootPathPairs` |
| [retained_movie.go](../../../internal/acquisition/retained_movie.go) | Undersøger en tidligere bevaret film igen | `HandleRetainedMovieInspection` |
| [retrieve.go](../../../internal/acquisition/retrieve.go) | Henter kandidatens udgivelsesdata | `Handle` |
| [runtime_check.go](../../../internal/acquisition/runtime_check.go) | Sammenholder faktisk spilletid med forventet længde | `outputTooShortDetail` |
| [search.go](../../../internal/acquisition/search.go) | Definerer søgetjenesten og dens afhængigheder | `Error` |
| [search_evaluate.go](../../../internal/acquisition/search_evaluate.go) | Bedømmer søgeresultater mod reglerne | `evaluateCandidateObservation` |
| [search_pages.go](../../../internal/acquisition/search_pages.go) | Indlæser flere sider med søgeresultater | `searchPageLimit` |
| [search_partial.go](../../../internal/acquisition/search_partial.go) | Håndterer ufuldstændige søgeresultater | `planSearchIndexers` |
| [search_recent_answer.go](../../../internal/acquisition/search_recent_answer.go) | Genbruger et nyligt søgesvar | `recentAnswerEvent` |
| [search_request.go](../../../internal/acquisition/search_request.go) | Bygger udbyderens søgeforespørgsel | `buildRequest` |
| [search_run.go](../../../internal/acquisition/search_run.go) | Gennemfører en samlet søgekørsel | `handle` |
| [search_titles.go](../../../internal/acquisition/search_titles.go) | Vælger titelvarianter til søgning | `danishTaggedSeriesRelease` |
| [season_share.go](../../../internal/acquisition/season_share.go) | Deler sæsonsøgning mellem episoder | `seasonShareApplies` |
| [seerr_webhook.go](../../../internal/acquisition/seerr_webhook.go) | Behandler indgående webhook fra Seerr | `SeerrWebhook` |
| [stream_apply_facts.go](../../../internal/acquisition/stream_apply_facts.go) | Anvender fundne fakta på streamkandidater | `applyMeasuredFacts` |
| [stream_audio.go](../../../internal/acquisition/stream_audio.go) | Vurderer lydspor til streaming | `spokenLanguages` |
| [stream_grabs.go](../../../internal/acquisition/stream_grabs.go) | Skelner hentninger hos indexeren fra genbrug i baggrunden | `BackgroundPreparation` |
| [stream_inspection.go](../../../internal/acquisition/stream_inspection.go) | Undersøger en streamkandidats indhold | `inspectPrepared` |
| [stream_languages.go](../../../internal/acquisition/stream_languages.go) | Fortolker sprog for streams | `trackLanguage` |
| [stream_measure.go](../../../internal/acquisition/stream_measure.go) | Måler en streams egenskaber og gemmer grundlaget for valget | `measureAfterPrepare` |
| [stream_measure_facts.go](../../../internal/acquisition/stream_measure_facts.go) | Omsætter måleresultater til fakta | `choiceIdentity` |
| [stream_pack_languages.go](../../../internal/acquisition/stream_pack_languages.go) | Vurderer sprog for episoder i en pakke | `packLanguages` |
| [stream_explain.go](../../../internal/acquisition/stream_explain.go) | Finder ud af, hvorfor en færdig import ikke gav en video | `explainNoStreams` |
| [stream_prepare.go](../../../internal/acquisition/stream_prepare.go) | Klargør det valgte streamindhold | `Configured` |
| [stream_probe.go](../../../internal/acquisition/stream_probe.go) | Afprøver streamkilden | `ValidSourceProbePath` |
| [stream_selection.go](../../../internal/acquisition/stream_selection.go) | Holder oplysninger fra før valget adskilt fra målte lydspor | `TrackVerdict` |
| [stream_sidecars.go](../../../internal/acquisition/stream_sidecars.go) | Finder tilhørende filer til streaming | `readSiblings` |
| [usenet_servers.go](../../../internal/acquisition/usenet_servers.go) | Håndterer Usenet-servere til anskaffelse | `UsenetServerRefusal` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [altmount_auto_retry_integration_test.go](../../../internal/acquisition/altmount_auto_retry_integration_test.go) | Integrationstest · Gentager udvalgte AltMount-fejl automatisk | `TestFailedAltMountImportRetriesThenMovesOnWithoutOwner` |
| [altmount_auto_retry_test.go](../../../internal/acquisition/altmount_auto_retry_test.go) | Test · Gentager udvalgte AltMount-fejl automatisk | `TestAltMountAutoRetryBudget` |
| [altmount_client_test.go](../../../internal/acquisition/altmount_client_test.go) | Test af AltMount-klientens kald | `TestNewAltMountClientAnonymousAdminDoesNotResolveSecret` |
| [altmount_missing_test.go](../../../internal/acquisition/altmount_missing_test.go) | Test af manglende indhold i AltMount | `TestMissingFileSweepRepairsAfterTwoSweeps` |
| [altmount_repair_test.go](../../../internal/acquisition/altmount_repair_test.go) | Test · Reparerer import i AltMount | `TestAltMountRepairSweepRepairsUnmanagedEpisode` |
| [browse_availability_test.go](../../../internal/acquisition/browse_availability_test.go) | Test · Kontrollerer om forslag er tilgængelige | `TestCachedBrowseKeepsAvailableCrossPostWhenOtherIndexerExhausts` |
| [browse_boxing_test.go](../../../internal/acquisition/browse_boxing_test.go) | Test · Finder bokseudgivelser | `TestBoxingCardQueryAndMatches` |
| [browse_cache_race_test.go](../../../internal/acquisition/browse_cache_race_test.go) | Test af samtidige opslag i visningens mellemlager | `TestBrowseCachesIsolateConcurrentCallers` |
| [browse_capacity_test.go](../../../internal/acquisition/browse_capacity_test.go) | Test · Begrænser samtidige liveopslag | `TestBrowseCapacityReservesSlotsForLiveViewers` |
| [browse_deadline_test.go](../../../internal/acquisition/browse_deadline_test.go) | Test · Fordeler tid på opslag under en tidsfrist | `TestWaitForBrowseProvidersStopsAtSoftDeadlineWithDanish` |
| [browse_evidence_test.go](../../../internal/acquisition/browse_evidence_test.go) | Test · Afgrænser sprog og cache til udbyder og upload | `TestCachedLanguagesFollowOnlyTheExactChoice` |
| [browse_fight_test.go](../../../internal/acquisition/browse_fight_test.go) | Test · Fortolker og matcher kampkort ud fra kæmpere og stævne | `TestFightCardQueryAndMatches` |
| [browse_nfo_test.go](../../../internal/acquisition/browse_nfo_test.go) | Test af NFO i søgeresultater | `TestBackgroundNFOFetchesOnceAndNeverDelaysTheAnswer` |
| [browse_oldboys_identity_integration_test.go](../../../internal/acquisition/browse_oldboys_identity_integration_test.go) | Integrationstest af identitet i OldBoys-resultater | `TestOldBoysWrongMovieChoiceIsRejectedBeforeGrabAfterRestart` |
| [browse_oldboys_paging_test.go](../../../internal/acquisition/browse_oldboys_paging_test.go) | Test af sideinddeling hos OldBoys | `TestOldBoysBrowseShowsPageOneAndFetchesTheRestInTheBackground` |
| [browse_oldboys_series_test.go](../../../internal/acquisition/browse_oldboys_series_test.go) | Test · Finder serier hos OldBoys | `TestOldBoysSeriesNarrowsAndSharesPages` |
| [browse_oldboys_test.go](../../../internal/acquisition/browse_oldboys_test.go) | Test · Henter forslag fra OldBoys | `TestOldBoysBrowseRequestUsesDanishSceneScope` |
| [browse_sports_test.go](../../../internal/acquisition/browse_sports_test.go) | Test · Genkender sportsudsendelser | `TestSportsEventMovieSearchesTVCategoriesByName` |
| [browse_test.go](../../../internal/acquisition/browse_test.go) | Test · Koordinerer opslag efter udgivelser til visning | `TestBrowseExactMovieAndEpisode` |
| [danish_groups_test.go](../../../internal/acquisition/danish_groups_test.go) | Test · Håndterer danske udgivergrupper | `TestHoldUnlikelyDanishGroupsHoldsOnlyProvenBadGroups` |
| [derived_facts_test.go](../../../internal/acquisition/derived_facts_test.go) | Test · Udleder yderligere fakta om kandidater | `TestEpisodeNumberingFactsAreStableAndNormalizeHistoricalDuplicates` |
| [dryrun_test.go](../../../internal/acquisition/dryrun_test.go) | Test · Simulerer valg før anskaffelse | `TestDryRunWorkflowReplaysStoredObservationsWithoutSideEffects` |
| [edition_check_test.go](../../../internal/acquisition/edition_check_test.go) | Test · Sammenholder målt opløsning med krav til udgaven | `TestEditionRulesKeepEachEditionInItsResolution` |
| [episode_numbering_test.go](../../../internal/acquisition/episode_numbering_test.go) | Test · Afklarer afsnitsnumre i søgninger | `TestAnnualSearchAlternatesWithoutAdditionalProviderCalls` |
| [feed_coverage_integration_test.go](../../../internal/acquisition/feed_coverage_integration_test.go) | Integrationstest af feedets dækning | `TestFeedReaderGoesOnAfterARestart` |
| [feed_streams_integration_test.go](../../../internal/acquisition/feed_streams_integration_test.go) | Integrationstest · Fordeler kategorier på feedforespørgsler | `TestSplitFeedReadsMoviesAndSeriesWithTheirOwnProgress` |
| [feed_streams_test.go](../../../internal/acquisition/feed_streams_test.go) | Test · Fordeler kategorier på feedforespørgsler | `TestFeedStreamsForReadsOnlyTheMeasuredIndexerAsTwoRequests` |
| [feed_watch_integration_test.go](../../../internal/acquisition/feed_watch_integration_test.go) | Integrationstest · Driver den periodiske indlæsning af feeds | `TestFeedWatcherBringsAWaitingTitlesSearchForward` |
| [feed_watch_test.go](../../../internal/acquisition/feed_watch_test.go) | Test · Driver den periodiske indlæsning af feeds | `TestReadFeedPagesReadsOnOnlyWhileAWholePageIsNew` |
| [grab_budget_integration_test.go](../../../internal/acquisition/grab_budget_integration_test.go) | Integrationstest af kvoter for hentning | `TestGrabBudgetExhaustionMovesSelectionToCrossPost` |
| [held_rescore_integration_test.go](../../../internal/acquisition/held_rescore_integration_test.go) | Integrationstest af ny bedømmelse af tilbageholdte kandidater | `TestHeldRescoreAtAcquisitionBoundary` |
| [movie_search_integration_test.go](../../../internal/acquisition/movie_search_integration_test.go) | Integrationstest af søgning efter film | `TestMovieSearchUsesCommissionedDialectAndPacesProvider` |
| [nfo_check_integration_test.go](../../../internal/acquisition/nfo_check_integration_test.go) | Integrationstest · Efterprøver kandidater ud fra NFO-oplysninger | `TestNFOWithoutRequiredLanguageExcludesReleaseBeforeGrab` |
| [nfo_check_test.go](../../../internal/acquisition/nfo_check_test.go) | Test · Efterprøver kandidater ud fra NFO-oplysninger | `TestHasProviderLanguageEvidenceRequiresTheRequiredLanguage` |
| [nzb_cache_test.go](../../../internal/acquisition/nzb_cache_test.go) | Test · Genbruger hentede NZB-data | `TestNZBCacheSharesValidatedGrabAndSurvivesRestart` |
| [oldboys_integration_test.go](../../../internal/acquisition/oldboys_integration_test.go) | Integrationstest · Bygger OldBoys-klient og afgrænser søgning til kataloget | `TestNativeOldBoysSearchUsesDanishScopeAndRejectsRotatedResult` |
| [oldboys_range_integration_test.go](../../../internal/acquisition/oldboys_range_integration_test.go) | Integrationstest af interval i OldBoys-søgning | `TestNativeOldBoysCollectionSearchSelectsOneGuardedSeasonAcquisition` |
| [oldboys_test.go](../../../internal/acquisition/oldboys_test.go) | Test · Bygger OldBoys-klient og afgrænser søgning til kataloget | `TestOldBoysCatalogueBindingIsInferredScopedAndPreservesUnknownIDs` |
| [output_encoding_integration_test.go](../../../internal/acquisition/output_encoding_integration_test.go) | Integrationstest af kodning af resultatet | `TestInvalidOutputEncodingFailsInspectionAndPreservesOutput` |
| [pack_failure_detail_test.go](../../../internal/acquisition/pack_failure_detail_test.go) | Test af forklaring af pakkefejl | `TestPackFailureDetailNamesTheProblem` |
| [partial_search_retry_integration_test.go](../../../internal/acquisition/partial_search_retry_integration_test.go) | Integrationstest af nyt forsøg ved delvist søgesvar | `TestPartialSearchRetryCallsOnlyDeferredProvider` |
| [partial_search_retry_worker_integration_test.go](../../../internal/acquisition/partial_search_retry_worker_integration_test.go) | Integrationstest af baggrundsjobbet til delvise svar | `TestPartialRetryProductionOutboxCrashAndContinuation` |
| [plex_altmount_test.go](../../../internal/acquisition/plex_altmount_test.go) | Test · Kontrollerer om Plex kan se AltMount-mapper | `TestCheckPlexSeesAltMountComparesPlexWithTheDrive` |
| [policy_change_integration_test.go](../../../internal/acquisition/policy_change_integration_test.go) | Integrationstest af ændring af kvalitetsregler | `TestQualityPolicyChangeParksSearchUntilOwnerApplies` |
| [reconcile_altmount_test.go](../../../internal/acquisition/reconcile_altmount_test.go) | Test · Afstemmer importstatus med AltMount | `TestMoviePrimaryExcludesExplicitBonusDirectories` |
| [remembered_eligible_integration_test.go](../../../internal/acquisition/remembered_eligible_integration_test.go) | Integrationstest af genbrug af godkendte observationer | `TestSearchTriesRememberedEligibleRelease` |
| [retrieval_failure_integration_test.go](../../../internal/acquisition/retrieval_failure_integration_test.go) | Integrationstest af fejl ved hentning | `TestRetrievalFailureBeforeAltMountCreatesNoJob` |
| [retrieve_test.go](../../../internal/acquisition/retrieve_test.go) | Test · Henter kandidatens udgivelsesdata | `TestReleaseRetrievalRequestLimitIsTwo` |
| [runtime_check_test.go](../../../internal/acquisition/runtime_check_test.go) | Test · Sammenholder faktisk spilletid med forventet længde | `TestOutputTooShortDetail` |
| [search_backoff_integration_test.go](../../../internal/acquisition/search_backoff_integration_test.go) | Integrationstest af ventetid efter søgefejl | `TestEmptySearchesBackOff` |
| [search_pages_test.go](../../../internal/acquisition/search_pages_test.go) | Test · Indlæser flere sider med søgeresultater | `TestSearchFollowUpPagesReadsFurtherPagesOnlyAfterAFullPage` |
| [search_recent_answer_integration_test.go](../../../internal/acquisition/search_recent_answer_integration_test.go) | Integrationstest · Genbruger et nyligt søgesvar | `TestRetryAfterFailedReleaseReusesTheSearchThatFoundIt` |
| [search_test.go](../../../internal/acquisition/search_test.go) | Test · Definerer søgetjenesten og dens afhængigheder | `TestBuildRequestUsesOnlyCommissionedMovieParameters` |
| [search_titles_test.go](../../../internal/acquisition/search_titles_test.go) | Test · Vælger titelvarianter til søgning | `TestSearchTitlesRotateSavedNamesWithoutExtraRequests` |
| [season_pack_integration_test.go](../../../internal/acquisition/season_pack_integration_test.go) | Integrationstest af samlede sæsonpakker | `TestSeasonPackSearchUsesCommissionedDialectAndPacesProvider` |
| [season_share_integration_test.go](../../../internal/acquisition/season_share_integration_test.go) | Integrationstest · Deler sæsonsøgning mellem episoder | `TestEpisodesOfOneSeasonShareOneSeasonSearch` |
| [season_share_test.go](../../../internal/acquisition/season_share_test.go) | Test · Deler sæsonsøgning mellem episoder | `TestSearchAllPagesReportsWhetherEverythingWasRead` |
| [semantic_reuse_integration_test.go](../../../internal/acquisition/semantic_reuse_integration_test.go) | Integrationstest af genbrug på tværs af tilsvarende søgninger | `TestFreshObservationTimestampOnlyReusesStoredEvidence` |
| [shared_library_test.go](../../../internal/acquisition/shared_library_test.go) | Test af delt bibliotek | `TestSharedPlexLibraryKeepsEachRootsFiles` |
| [stream_measure_test.go](../../../internal/acquisition/stream_measure_test.go) | Test · Måler en streams egenskaber | `TestMeasuredFactsReadSpokenAndSubtitleLanguages` |
| [stream_explain_test.go](../../../internal/acquisition/stream_explain_test.go) | Integrationstest · Skelner tomme importer fra manglende afsnit | `TestNoStreamsIsExplainedByTheImportsFiles` |
| [stream_key_test.go](../../../internal/acquisition/stream_key_test.go) | Test · Læser streamingnøglen fra den tilsluttede AltMount | `TestStreamKeyIsReadFromTheConnectedAltMount` |
| [stream_probe_integration_test.go](../../../internal/acquisition/stream_probe_integration_test.go) | Integrationstest · Afprøver streamkilden | `TestSourceProbeIsBoundedCachedAndNeverAcquires` |
