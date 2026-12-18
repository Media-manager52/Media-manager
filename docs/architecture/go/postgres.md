# Fælles lager, transaktioner på tværs af områder og læsevisninger

[Alle pakker](README.md) · [Kildemappe](../../../internal/postgres) · [Områder og test](../areas.md)

Pakken ligger i `internal/postgres`.

Find det relevante område i [databasekortet](../database.md) og [fordelingen til test](../../../scripts/dev/areas.conf).

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [access_recovery.go](../../../internal/postgres/access_recovery.go) | Genåbner forsøg efter afvist adgang | `RetryAccessRejectedRelease` |
| [acquisition_failures.go](../../../internal/postgres/acquisition_failures.go) | Registrerer anskaffelsesfejl og udtømte runder | `CompleteReleaseFailure` |
| [acquisition_limits.go](../../../internal/postgres/acquisition_limits.go) | Fortolker grænser for forsøg pr. runde | `ParseAcquisitionLimits` |
| [acquisition_next_round.go](../../../internal/postgres/acquisition_next_round.go) | Åbner næste runde efter ejerens valg | `OpenNextAcquisitionRound` |
| [acquisition_rounds.go](../../../internal/postgres/acquisition_rounds.go) | Beskriver anskaffelsesrunder og gentagne forsøg | `ValidateRecoveryDiscovery` |
| [activity.go](../../../internal/postgres/activity.go) | Definerer arbejdsgangens resumé til aktivitetslisten | `WorkflowSummary` |
| [activity_events.go](../../../internal/postgres/activity_events.go) | Lister hændelser fra aktivitetsloggen | `ListActivity` |
| [adopted_restore.go](../../../internal/postgres/adopted_restore.go) | Planlægger gendannelse af tidligere importerede filer | `RequestAdoptedRestore` |
| [adopted_restore_plex.go](../../../internal/postgres/adopted_restore_plex.go) | Følger op på Plex under gendannelse | `LoadAdoptedRestoreContext` |
| [adopted_restore_result.go](../../../internal/postgres/adopted_restore_result.go) | Afslutter eller fejlmarkerer gendannelsen | `FailAdoptedRestore` |
| [adopted_upgrade.go](../../../internal/postgres/adopted_upgrade.go) | Planlægger hvilke importerede filer en opgradering erstatter | `planAdoptedUpgradeDisplacements` |
| [adoption.go](../../../internal/postgres/adoption.go) | Opretter og lister importpartier med eksisterende filer | `AdoptionConfiguration` |
| [adoption_complete.go](../../../internal/postgres/adoption_complete.go) | Afslutter import og registrerer Plex-bekræftelse | `CompleteAdoptionExecution` |
| [adoption_execution.go](../../../internal/postgres/adoption_execution.go) | Indlæser grundlaget for at udføre importen | `QueueAdoptionExecution` |
| [adoption_monitoring.go](../../../internal/postgres/adoption_monitoring.go) | Kontrollerer hvilke importerede medier der skal overvåges | `loadAdoptionMonitoringScopes` |
| [adoption_operations.go](../../../internal/postgres/adoption_operations.go) | Gemmer og sammenligner planlagte filhandlinger | `PrepareAdoptionOperations` |
| [adoption_tracking.go](../../../internal/postgres/adoption_tracking.go) | Registrerer filhandlinger og bestiller Plex-bekræftelse | `RecordAdoptionMediaInfo` |
| [agent_candidates.go](../../../internal/postgres/agent_candidates.go) | Viser kandidatvalg og fravalg til agenter | `WorkflowCandidates` |
| [agent_queue.go](../../../internal/postgres/agent_queue.go) | Samler jobkøens tilstand til agenter | `QueueSnapshot` |
| [agent_reads.go](../../../internal/postgres/agent_reads.go) | Viser udbydernes forbrug og tempo til agenter | `IndexerUsages` |
| [agent_searches.go](../../../internal/postgres/agent_searches.go) | Viser søgekørsler og udbydernes svar til agenter | `WorkflowSearchRuns` |
| [airing.go](../../../internal/postgres/airing.go) | Starter arbejde for episoder i igangværende sæsoner | `DispatchAiringSeason` |
| [altmount.go](../../../internal/postgres/altmount.go) | Beskriver AltMount-job og køobservationer | `LoadAltMountJob` |
| [altmount_auto_retry.go](../../../internal/postgres/altmount_auto_retry.go) | Genstarter egnede AltMount-job efter fejl | `ScheduleAltMountAutoRetry` |
| [altmount_expectation.go](../../../internal/postgres/altmount_expectation.go) | Gemmer vurdering af pakkens forventede indhold | `PackExpectation` |
| [altmount_import.go](../../../internal/postgres/altmount_import.go) | Afslutter import og registrerer fremdrift | `CompleteImport` |
| [altmount_inventory.go](../../../internal/postgres/altmount_inventory.go) | Gemmer AltMounts filoversigt | `PersistAltMountInventory` |
| [altmount_reconcile.go](../../../internal/postgres/altmount_reconcile.go) | Bestiller afstemning og klassificerer fejl | `RequestAltMountReconciliation` |
| [altmount_repairs.go](../../../internal/postgres/altmount_repairs.go) | Beskriver AltMount-reparationer og lydopgraderinger | `PlanAltMountRepair` |
| [altmount_streams.go](../../../internal/postgres/altmount_streams.go) | Finder jobtitler til streaming | `AltMountJobTitles` |
| [archive.go](../../../internal/postgres/archive.go) | Arkiverer medier efter kontrol af publicerede filer | `ArchiveMedia` |
| [attention_autoheal.go](../../../internal/postgres/attention_autoheal.go) | Genoptager arbejdsgange efter udvalgte kontrolfejl | `ResumeInspectionFailures` |
| [blocklist.go](../../../internal/postgres/blocklist.go) | Opretter og matcher udgivelsesblokeringer | `Matches` |
| [broken_publication.go](../../../internal/postgres/broken_publication.go) | Afviser en defekt publicering | `RejectPublishedRelease` |
| [bundled_altmount.go](../../../internal/postgres/bundled_altmount.go) | Sikrer opsætningen af den medfølgende AltMount | `EnsureBundledAltMount` |
| [collections.go](../../../internal/postgres/collections.go) | Forhåndsviser, opretter og lister mediesamlinger | `PreviewCollection` |
| [displaced_links.go](../../../internal/postgres/displaced_links.go) | Registrerer fortrængte links og tilhørende filer | `LoadDisplacedLink` |
| [doc.go](../../../internal/postgres/doc.go) | Pakkens ansvar og grænser · Fælles lager, transaktioner på tværs af områder og læsevisninger | — |
| [dryrun.go](../../../internal/postgres/dryrun.go) | Læser observationer til simulering af kandidatvalg | `WorkflowCandidateObservations` |
| [episode_numbering.go](../../../internal/postgres/episode_numbering.go) | Finder episodenumre til visning og anskaffelse | `BrowseEpisodeNumbering` |
| [feed_advance.go](../../../internal/postgres/feed_advance.go) | Fører arbejdsgange videre ved feedtræf | `AdvanceFeedMatches` |
| [feed_rescan.go](../../../internal/postgres/feed_rescan.go) | Starter runder fra nye fund ved genlæsning | `OpenRescanFoundRounds` |
| [feed_rounds.go](../../../internal/postgres/feed_rounds.go) | Åbner automatiske runder ud fra feeds | `openFeedRound` |
| [feed_state.go](../../../internal/postgres/feed_state.go) | Henter tilstanden for udbyderens feedstrømme | `IndexerFeedStates` |
| [feed_summary.go](../../../internal/postgres/feed_summary.go) | Opsummerer feedaktivitet pr. udbyder | `IndexerFeedSummaries` |
| [held_observations.go](../../../internal/postgres/held_observations.go) | Henter tilbageholdte og tidligere brugbare observationer | `HeldCandidateObservations` |
| [indexer_allowances.go](../../../internal/postgres/indexer_allowances.go) | Beregner resterende budgetter til streaming | `StreamingGrabAllowances` |
| [indexer_feed.go](../../../internal/postgres/indexer_feed.go) | Gemmer og vedligeholder feedtræf | `ListFeedWorkflows` |
| [indexer_reliability.go](../../../internal/postgres/indexer_reliability.go) | Beregner pålidelighed fra udbyderens historik | `indexerReliabilityJoinSQL` |
| [indexer_roi.go](../../../internal/postgres/indexer_roi.go) | Sammenholder udbyderens forbrug med resultater | `IndexerROI` |
| [integration_connection.go](../../../internal/postgres/integration_connection.go) | Validerer og opdaterer integrationsadresser | `ValidServiceURL` |
| [integration_secrets.go](../../../internal/postgres/integration_secrets.go) | Gemmer og henter beskyttede integrationsnøgler | `SaveIntegrationSecret` |
| [known_rounds.go](../../../internal/postgres/known_rounds.go) | Genåbner runder med allerede kendte kandidater | `OpenKnownAcquisitionRound` |
| [known_subtitle_failure.go](../../../internal/postgres/known_subtitle_failure.go) | Definerer SQL-kriteriet for kendte undertekstfejl | `knownSubtitleFailureSQL` |
| [library_gaps.go](../../../internal/postgres/library_gaps.go) | Finder manglende film og episoder i biblioteket | `LibraryGaps` |
| [library_page.go](../../../internal/postgres/library_page.go) | Filtrerer og sideinddeler biblioteket | `LibraryPage` |
| [library_root_settings.go](../../../internal/postgres/library_root_settings.go) | Opdaterer indstillinger for biblioteksrødder | `UpdateLibraryRoot` |
| [managed_files.go](../../../internal/postgres/managed_files.go) | Lister administrerede filer med sideinddeling | `ListManagedFiles` |
| [manual.go](../../../internal/postgres/manual.go) | Opretter manuelt tilføjede medier med valgte indstillinger | `ResolveMediaConfiguration` |
| [manual_existing.go](../../../internal/postgres/manual_existing.go) | Håndterer erstatning af eksisterende medier | `CreateManualWorkflowForExisting` |
| [manual_search.go](../../../internal/postgres/manual_search.go) | Bestiller en manuel søgning | `RequestWorkflowSearch` |
| [manual_workflow.go](../../../internal/postgres/manual_workflow.go) | Indsætter arbejdsgang med forventninger til indholdet | `insertManualWorkflow` |
| [media_actions.go](../../../internal/postgres/media_actions.go) | Samler arbejdsgange til handlinger på et medie | `RelocateMedia` |
| [media_detail.go](../../../internal/postgres/media_detail.go) | Henter mediedetaljer med sæsoner og episoder | `MediaDetail` |
| [media_lookup.go](../../../internal/postgres/media_lookup.go) | Slår ét medie op på id | `GetMedia` |
| [media_relocation.go](../../../internal/postgres/media_relocation.go) | Planlægger flytning og gemmer delresultater | `Error` |
| [media_status.go](../../../internal/postgres/media_status.go) | Udleder mediets aktuelle status | `MediaStatuses` |
| [metadata.go](../../../internal/postgres/metadata.go) | Gemmer mediets metadata | `RefreshMediaMetadata` |
| [migrate.go](../../../internal/postgres/migrate.go) | Styrer databasemigreringer fra hovedpakken | `Migrate` |
| [nfo_check.go](../../../internal/postgres/nfo_check.go) | Håndterer kontrol af NFO for kandidater | `LoadNFOCheckContext` |
| [observation_retention.go](../../../internal/postgres/observation_retention.go) | Styrer levetiden for observationer | `PruneRepeatedObservations` |
| [observation_reuse.go](../../../internal/postgres/observation_reuse.go) | Genbruger tidligere observationer | `reusableObservation` |
| [owner_cancel.go](../../../internal/postgres/owner_cancel.go) | Registrerer ejerens annullering | `CancelWorkflowForOwner` |
| [owner_discovery.go](../../../internal/postgres/owner_discovery.go) | Bestiller og igangsætter ny opdagelse af kandidater | `RequestWorkflowDiscovery` |
| [plex_bulk_reconfirmation.go](../../../internal/postgres/plex_bulk_reconfirmation.go) | Gentager Plex-bekræftelse for flere poster | `ReconfirmTimedOutPlex` |
| [plex_reconfirm.go](../../../internal/postgres/plex_reconfirm.go) | Genåbner enkeltstående Plex-bekræftelser | `RequestPlexReconfirmation` |
| [plex_scan.go](../../../internal/postgres/plex_scan.go) | Henter grundlag for scanning i Plex | `LoadPlexScan` |
| [plex_scan_confirm.go](../../../internal/postgres/plex_scan_confirm.go) | Registrerer resultatet af Plex-kontrol | `ConfirmPlexScan` |
| [plex_scan_refresh.go](../../../internal/postgres/plex_scan_refresh.go) | Registrerer opdatering og opfølgning på Plex-scanning | `MarkPlexRefreshRequested` |
| [policy_application.go](../../../internal/postgres/policy_application.go) | Anvender ændret politik på arbejdsgange | `ApplyQualityProfilePolicy` |
| [policy_current.go](../../../internal/postgres/policy_current.go) | Finder den gældende politik | `roundPolicyCurrentSQL` |
| [problems.go](../../../internal/postgres/problems.go) | Samler problemer der kræver handling | `Problems` |
| [provider_limits.go](../../../internal/postgres/provider_limits.go) | Gemmer og aflæser udbydergrænser | `IgnoreIndexerStatedLimits` |
| [prowlarr.go](../../../internal/postgres/prowlarr.go) | Importerer Prowlarr-indstillinger i databasen | `CreateProwlarrImport` |
| [publication.go](../../../internal/postgres/publication.go) | Indlæser filer og versioner til publicering | `LoadPublicationContext` |
| [publication_prepare.go](../../../internal/postgres/publication_prepare.go) | Klargør publicering inklusive ledsagefiler | `PreparePublication` |
| [publication_result.go](../../../internal/postgres/publication_result.go) | Registrerer publicering og opfølgning i Plex | `MarkPublicationPublishing` |
| [quality_profile_delete.go](../../../internal/postgres/quality_profile_delete.go) | Kontrollerer brug og erstatning før profilsletning | `DeleteQualityProfile` |
| [readmodels.go](../../../internal/postgres/readmodels.go) | Henter tællere til kontrolpanelet | `Dashboard` |
| [recycle.go](../../../internal/postgres/recycle.go) | Planlægger flytning af medier og ledsagefiler til papirkurv | `PlanMediaRecycle` |
| [recycle_entries.go](../../../internal/postgres/recycle_entries.go) | Læser og lister poster i papirkurven | `LoadRecycleEntry` |
| [recycle_purge.go](../../../internal/postgres/recycle_purge.go) | Planlægger permanent sletning og kræver bekræftelse for filer | `PlanDueRecyclePurges` |
| [recycle_restore.go](../../../internal/postgres/recycle_restore.go) | Registrerer bevarelse og gendannelse fra papirkurv | `MarkRecycleRetained` |
| [refusal.go](../../../internal/postgres/refusal.go) | Beskriver hvorfor en handling afvises | `refuse` |
| [release_candidates.go](../../../internal/postgres/release_candidates.go) | Lister kandidater med resumé | `ListReleaseCandidates` |
| [relocate.go](../../../internal/postgres/relocate.go) | Flytter arbejdsgangens links | `RelocateWorkflowLinks` |
| [repair_audio_upgrade.go](../../../internal/postgres/repair_audio_upgrade.go) | Finder muligheder og sprogkrav til lydopgradering | `OpenAudioUpgrades` |
| [repair_planning.go](../../../internal/postgres/repair_planning.go) | Planlægger reparation af administrerede filer | `PlanAudioUpgrade` |
| [repair_sweeps.go](../../../internal/postgres/repair_sweeps.go) | Bestiller gennemgang efter defekte AltMount-udgivelser | `QueueAltMountRepairSweeps` |
| [repair_unmanaged.go](../../../internal/postgres/repair_unmanaged.go) | Sporer reparation af ikke-administrerede filer | `UnmanagedRepairTracked` |
| [repair_unmanaged_plan.go](../../../internal/postgres/repair_unmanaged_plan.go) | Finder identitet og profil til reparation uden eksisterende styring | `MediaIDByIdentities` |
| [repair_unmanaged_removal.go](../../../internal/postgres/repair_unmanaged_removal.go) | Registrerer fjernelse af ikke-administrerede filer | `LoadUnmanagedRemoval` |
| [required_resolution.go](../../../internal/postgres/required_resolution.go) | Finder opløsningskrav pr. job | `RequiredResolutionsForJob` |
| [retained_movie.go](../../../internal/postgres/retained_movie.go) | Bestiller og indlæser kontrol af en bevaret film | `RequestRetainedMovieInspection` |
| [retrieval_recovery.go](../../../internal/postgres/retrieval_recovery.go) | Vurderer om hentning kan gentages efter fejl | `PrepareReleaseRetrieval` |
| [round_dead_ends.go](../../../internal/postgres/round_dead_ends.go) | Genoptager runder uden flere brugbare valg | `ResumeRoundDeadEnds` |
| [search.go](../../../internal/postgres/search.go) | Definerer søgekontekst og valgmuligheder for lagring | `Matches` |
| [search_evidence.go](../../../internal/postgres/search_evidence.go) | Indsætter udgivelsesfakta og observationer | `upsertReleaseFact` |
| [search_outcomes.go](../../../internal/postgres/search_outcomes.go) | Kontrollerer søgens udfald og vælger rangeret kandidat | `searchRunComplete` |
| [search_partial_retry.go](../../../internal/postgres/search_partial_retry.go) | Lagrer korte genforsøg for ufuldstændige søgninger | `LoadSearchPartialRetry` |
| [search_persist.go](../../../internal/postgres/search_persist.go) | Gemmer hele søgeresultatet i én transaktion | `PersistSearch` |
| [search_recent_answer.go](../../../internal/postgres/search_recent_answer.go) | Gemmer og genbruger friske søgesvar | `RecentSearchAnswer` |
| [search_recovery.go](../../../internal/postgres/search_recovery.go) | Genopretter søgning og finder afventende ejerønsker | `HasPendingOwnerSearch` |
| [search_retry_timing.go](../../../internal/postgres/search_retry_timing.go) | Beregner næste søgetid ud fra udfaldet | `recoveryPartialRetryAt` |
| [season_search.go](../../../internal/postgres/season_search.go) | Deler sæsonsvar mellem åbne episodeforløb | `OpenEpisodeWorkflows` |
| [seerr_decisions.go](../../../internal/postgres/seerr_decisions.go) | Gemmer ejerens afgørelse om Seerr-ønsker | `SeerrRequestPending` |
| [seerr_delivery.go](../../../internal/postgres/seerr_delivery.go) | Gemmer en unik Seerr-besked og køjobbet i samme transaktion | `RecordSeerrDelivery` |
| [seerr_intake.go](../../../internal/postgres/seerr_intake.go) | Modtager Seerr-ønsker med sæsoner og episoder | `UpsertSeerrSnapshot` |
| [seerr_media.go](../../../internal/postgres/seerr_media.go) | Sikrer at mediet fra Seerr findes lokalt | `EnsureMediaFromSeerr` |
| [seerr_profile.go](../../../internal/postgres/seerr_profile.go) | Vælger kvalitetsprofil for Seerr | `selectSeerrQualityProfile` |
| [seerr_requests.go](../../../internal/postgres/seerr_requests.go) | Henter oversigt og detaljer om Seerr-ønsker | `ListSeerrRequests` |
| [seerr_revocation.go](../../../internal/postgres/seerr_revocation.go) | Afstemmer manglende og tilbagetrukne ønsker | `MarkSeerrRequestMissing` |
| [seerr_root_selection.go](../../../internal/postgres/seerr_root_selection.go) | Vælger biblioteksrod ved automatisk placering | `autoRouteRootName` |
| [seerr_route_resolution.go](../../../internal/postgres/seerr_route_resolution.go) | Afgør hvilken biblioteksregel der gælder | `resolveSeerrLibraryRoute` |
| [seerr_routes.go](../../../internal/postgres/seerr_routes.go) | Gemmer Seerr-regler og observerede mapper | `ListSeerrLibraryRoutes` |
| [seerr_status.go](../../../internal/postgres/seerr_status.go) | Udleder tilgængelighed til statussynkronisering | `LoadSeerrStatusSyncContext` |
| [seerr_values.go](../../../internal/postgres/seerr_values.go) | Omsætter valgfrie Seerr-værdier til databasefelter | `nullString` |
| [server_secrets.go](../../../internal/postgres/server_secrets.go) | Afgrænser nøgler som kun serveren må bruge | `ServerOnlySecretReference` |
| [settings.go](../../../internal/postgres/settings.go) | Definerer indstillingstyper og opretter integrationer | `ValidEdition` |
| [settings_delete.go](../../../internal/postgres/settings_delete.go) | Sletter rødder og integrationer | `DeleteLibraryRoot` |
| [settings_integrations.go](../../../internal/postgres/settings_integrations.go) | Lister gemte integrationer | `ListIntegrations` |
| [settings_lookup.go](../../../internal/postgres/settings_lookup.go) | Finder én integration og kontrollerer typen | `Integration` |
| [settings_newznab.go](../../../internal/postgres/settings_newznab.go) | Ensretter Newznab-adresser og kategorier | `canonicalNewznabConfig` |
| [settings_profile_updates.go](../../../internal/postgres/settings_profile_updates.go) | Opdaterer profiler med versionskontrol | `UpdateQualityProfile` |
| [settings_profiles.go](../../../internal/postgres/settings_profiles.go) | Opretter og normaliserer kvalitetsprofiler | `CreateQualityProfile` |
| [settings_roots.go](../../../internal/postgres/settings_roots.go) | Opretter og lister biblioteksrødder | `CreateLibraryRoot` |
| [source_status.go](../../../internal/postgres/source_status.go) | Registrerer forbindelsestjek og viser kildehelbred | `RecordIntegrationCheck` |
| [store.go](../../../internal/postgres/store.go) | Åbner forbindelsespuljen og kontrollerer tilgængelighed og skemaversion | `Open` |
| [stores.go](../../../internal/postgres/stores.go) | Samler delregistre om én pulje og bevarer fælles typer | `newStore` |
| [streaming_choices.go](../../../internal/postgres/streaming_choices.go) | Gemmer streamvalg med integrationens fingeraftryk | `IntegrationFingerprint` |
| [submission.go](../../../internal/postgres/submission.go) | Indlæser grundlag og hensigt for indsendelse | `LoadRetrievalContext` |
| [submission_crosspost.go](../../../internal/postgres/submission_crosspost.go) | Vælger alternativ udbyder inden for hentebudgettet | `SelectCrossPostWithGrabBudget` |
| [submission_duplicates.go](../../../internal/postgres/submission_duplicates.go) | Registrerer dubletter ved indsendelse | `recordDuplicatePackage` |
| [submission_naming.go](../../../internal/postgres/submission_naming.go) | Danner et stabilt kort udgivelsesnavn | `releaseSlug` |
| [submission_result.go](../../../internal/postgres/submission_result.go) | Gemmer succes, tvivl eller fejl efter AltMount-kald | `MarkAltMountSubmitted` |
| [submission_start.go](../../../internal/postgres/submission_start.go) | Registrerer start før indsendelse til AltMount | `BeginAltMountSubmission` |
| [subtitle_reverification.go](../../../internal/postgres/subtitle_reverification.go) | Bestiller ny kontrol af bevarede undertekster | `RequestRetainedSubtitleReverification` |
| [subtitles.go](../../../internal/postgres/subtitles.go) | Henter undertekstkrav og registrerer kontrol | `SubtitlePolicyForJob` |
| [system_health.go](../../../internal/postgres/system_health.go) | Samler helbred for jobkø og monteringer | `SystemHealth` |
| [task_status.go](../../../internal/postgres/task_status.go) | Lister status for baggrundsopgaver | `ListTaskStatuses` |
| [wanted_calendar.go](../../../internal/postgres/wanted_calendar.go) | Henter kalender og manglende medier | `ListCalendar` |
| [workflow_create.go](../../../internal/postgres/workflow_create.go) | Opretter medie og arbejdsgang i én transaktion | `CreateMediaWorkflow` |
| [workflow_readiness.go](../../../internal/postgres/workflow_readiness.go) | Afgør mulige handlinger på en arbejdsgang | `workflowRelocateReadiness` |
| [workflow_state.go](../../../internal/postgres/workflow_state.go) | Læser en arbejdsgang og skifter tilstand med revisionskontrol | `GetWorkflow` |
| [workflow_summaries.go](../../../internal/postgres/workflow_summaries.go) | Henter og sideinddeler arbejdsgangenes resuméer | `ListWorkflowSummaries` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [access_recovery_integration_test.go](../../../internal/postgres/access_recovery_integration_test.go) | Integrationstest · Genåbner forsøg efter afvist adgang | `TestRetryAccessRejectedRelease` |
| [accountstore_integration_test.go](../../../internal/postgres/accountstore_integration_test.go) | Integrationstest af seerkonti gennem det samlede lager | `TestStreamingViewersStoreCRUDAndIdempotentLegacyImport` |
| [acquisition_limits_integration_test.go](../../../internal/postgres/acquisition_limits_integration_test.go) | Integrationstest · Fortolker grænser for forsøg pr. runde | `TestConfiguredRoundBudgetAndRetainedOutputLimit` |
| [acquisition_limits_test.go](../../../internal/postgres/acquisition_limits_test.go) | Test · Fortolker grænser for forsøg pr. runde | `TestParseAcquisitionLimits` |
| [acquisition_rounds_migration_integration_test.go](../../../internal/postgres/acquisition_rounds_migration_integration_test.go) | Integrationstest af migrering af anskaffelsesrunder | `TestAcquisitionRoundMigrationPreservesHistoricalDuplicateIdentities` |
| [acquisition_rounds_test.go](../../../internal/postgres/acquisition_rounds_test.go) | Test · Beskriver anskaffelsesrunder og gentagne forsøg | `TestRetryDiscoveryScheduleIsStableBoundedAndBacksOff` |
| [activity_test.go](../../../internal/postgres/activity_test.go) | Test · Definerer arbejdsgangens resumé til aktivitetslisten | `TestWorkflowOwnerActionRequiredUsesOnlyStopStates` |
| [adoption_test.go](../../../internal/postgres/adoption_test.go) | Test · Opretter og lister importpartier med eksisterende filer | `TestValidAdoptionVariantRequiresExactSeriesSeason` |
| [agent_reads_test.go](../../../internal/postgres/agent_reads_test.go) | Test · Viser udbydernes forbrug og tempo til agenter | `TestAcquiringWorkflowPagesCombineStates` |
| [airing_integration_test.go](../../../internal/postgres/airing_integration_test.go) | Integrationstest · Starter arbejde for episoder i igangværende sæsoner | `TestDispatchAiringSeasonAcquiresReleasedEpisodesAndSkipsFuture` |
| [altmount_auto_retry_integration_test.go](../../../internal/postgres/altmount_auto_retry_integration_test.go) | Integrationstest · Genstarter egnede AltMount-job efter fejl | `TestFailedAltMountImportIsRetriedAndThenGivenUpWithoutOwner` |
| [altmount_progress_integration_test.go](../../../internal/postgres/altmount_progress_integration_test.go) | Integrationstest af AltMount-fremdrift | `TestAltMountProgressIsReportedOnlyAsObserved` |
| [altmount_progress_test.go](../../../internal/postgres/altmount_progress_test.go) | Test af AltMount-fremdrift | `TestAltMountProgressKeepsStageValidAndWithinTheColumn` |
| [altmount_repairs_integration_test.go](../../../internal/postgres/altmount_repairs_integration_test.go) | Integrationstest · Beskriver AltMount-reparationer og lydopgraderinger | `TestAltMountRepairReplacesBrokenSeasonPackEpisode` |
| [archive_integration_test.go](../../../internal/postgres/archive_integration_test.go) | Integrationstest · Arkiverer medier efter kontrol af publicerede filer | `TestArchiveMediaCancelsWorkflowsAndPreservesHistory` |
| [attention_autoheal_integration_test.go](../../../internal/postgres/attention_autoheal_integration_test.go) | Integrationstest · Genoptager arbejdsgange efter udvalgte kontrolfejl | `TestStuckAttentionIsResolvedWithoutOwner` |
| [automatic_backups_integration_test.go](../../../internal/postgres/automatic_backups_integration_test.go) | Integrationstest af automatiske sikkerhedskopier | `TestAutomaticBackupIsQueuedOnlyWhenDueAndOnlyAutomaticOnesArePruned` |
| [broken_publication_integration_test.go](../../../internal/postgres/broken_publication_integration_test.go) | Integrationstest · Afviser en defekt publicering | `TestOwnerRejectsAReleasePlexNeverConfirmed` |
| [bundled_altmount_test.go](../../../internal/postgres/bundled_altmount_test.go) | Test · Sikrer opsætningen af den medfølgende AltMount | `TestEnsureBundledAltMountAddsItOnce` |
| [calendar_integration_test.go](../../../internal/postgres/calendar_integration_test.go) | Integrationstest af kalenderopslag | `TestListCalendarListsEachEpisodeOnce` |
| [catalog_versions_integration_test.go](../../../internal/postgres/catalog_versions_integration_test.go) | Integrationstest af katalogversioner | `TestCatalogVersionsKeepNewestFifty` |
| [commissioning_helpers_test.go](../../../internal/postgres/commissioning_helpers_test.go) | Hjælpere til klargøring | `isolatedCommissioningStore` |
| [covered_season_integration_test.go](../../../internal/postgres/covered_season_integration_test.go) | Integrationstest af allerede dækkede sæsoner | `TestSeasonCoveredByEpisodesIsNotActiveWork` |
| [danish_groups_integration_test.go](../../../internal/postgres/danish_groups_integration_test.go) | Integrationstest af danske udgivergrupper | `TestDanishGroupRecordsLearnFromMeasuredOutputs` |
| [dryrun_integration_test.go](../../../internal/postgres/dryrun_integration_test.go) | Integrationstest · Læser observationer til simulering af kandidatvalg | `TestCandidateReadModelsAttachDecisionExplanation` |
| [editions_integration_test.go](../../../internal/postgres/editions_integration_test.go) | Integrationstest af medieudgaver | `TestStandardAnd4KEditionsCoexist` |
| [episode_numbering_integration_test.go](../../../internal/postgres/episode_numbering_integration_test.go) | Integrationstest · Finder episodenumre til visning og anskaffelse | `TestFrozenAnnualMappingUsesAvailableSeasonSnapshotsAndExactChild` |
| [episode_numbering_test.go](../../../internal/postgres/episode_numbering_test.go) | Test · Finder episodenumre til visning og anskaffelse | `TestAnnualSeasonYearUniqueIsPerSeason` |
| [error_log_integration_test.go](../../../internal/postgres/error_log_integration_test.go) | Integrationstest af fejllog | `TestErrorLogMergesStoredFailuresNewestFirst` |
| [failure_recovery_integration_test.go](../../../internal/postgres/failure_recovery_integration_test.go) | Integrationstest af genopretning efter fejl | `TestRetrievalFailureIsNotAnAttemptAndCreatesNoJob` |
| [held_recovery_integration_test.go](../../../internal/postgres/held_recovery_integration_test.go) | Integrationstest af genoptagelse af tilbageholdte kandidater | `TestHeldSearchSchedulesPacedRetry` |
| [indexer_feed_integration_test.go](../../../internal/postgres/indexer_feed_integration_test.go) | Integrationstest · Gemmer og vedligeholder feedtræf | `TestFeedMatchBringsTheScheduledSearchForwardAndNothingElse` |
| [indexer_feed_rounds_integration_test.go](../../../internal/postgres/indexer_feed_rounds_integration_test.go) | Integrationstest af runder startet fra feed | `TestFeedMatchOpensTheNextRoundTheOwnerActionWouldOpen` |
| [indexer_roi_integration_test.go](../../../internal/postgres/indexer_roi_integration_test.go) | Integrationstest · Sammenholder udbyderens forbrug med resultater | `TestIndexerROICountsReturnAndFailuresPerIndexer` |
| [indexer_roi_test.go](../../../internal/postgres/indexer_roi_test.go) | Test · Sammenholder udbyderens forbrug med resultater | `TestIndexerROIVerdictUsesReturnThenActivity` |
| [integration_connection_mdblist_integration_test.go](../../../internal/postgres/integration_connection_mdblist_integration_test.go) | Integrationstest af MDBList-forbindelse | `TestMDBListIsAWebsiteConnectionWithAFixedAddress` |
| [integration_test.go](../../../internal/postgres/integration_test.go) | Test af samspil mellem lager og PostgreSQL | `TestManualMovieAndSeasonPackPersistence` |
| [known_rounds_integration_test.go](../../../internal/postgres/known_rounds_integration_test.go) | Integrationstest · Genåbner runder med allerede kendte kandidater | `TestOpenKnownAcquisitionRoundSkipsOutdatedApprovals` |
| [known_subtitle_failure_integration_test.go](../../../internal/postgres/known_subtitle_failure_integration_test.go) | Integrationstest · Definerer SQL-kriteriet for kendte undertekstfejl | `TestKnownSubtitleFailureGuardsPersistedSelectionAndRetrieval` |
| [legacy_exhausted_round_recovery_migration_integration_test.go](../../../internal/postgres/legacy_exhausted_round_recovery_migration_integration_test.go) | Integrationstest af migrering af udtømte runder | `TestLegacyExhaustedRoundRecoveryMigrationSchedulesDiscovery` |
| [library_gaps_integration_test.go](../../../internal/postgres/library_gaps_integration_test.go) | Integrationstest · Finder manglende film og episoder i biblioteket | `TestLibraryGapsListsUnfollowedSeasonsAndFilmsWithoutFiles` |
| [library_page_integration_test.go](../../../internal/postgres/library_page_integration_test.go) | Integrationstest · Filtrerer og sideinddeler biblioteket | `TestLibraryPageFiltersSortsAndCounts` |
| [managed_files_pagination_integration_test.go](../../../internal/postgres/managed_files_pagination_integration_test.go) | Integrationstest af sideinddeling af administrerede filer | `TestListManagedFilesPageAppliesOffset` |
| [measurement_insights_integration_test.go](../../../internal/postgres/measurement_insights_integration_test.go) | Integrationstest af måleindsigt | `TestMeasurementInsightsCountsIndexersHintsAndGroups` |
| [media_actions_integration_test.go](../../../internal/postgres/media_actions_integration_test.go) | Integrationstest · Samler arbejdsgange til handlinger på et medie | `TestMoveDeleteAndRestoreWholeTitle` |
| [media_identities_integration_test.go](../../../internal/postgres/media_identities_integration_test.go) | Integrationstest af medieidentiteter | `TestListMediaByIdentitiesMatchesVerifiedTmdbAndImdbValues` |
| [media_relocation_integration_test.go](../../../internal/postgres/media_relocation_integration_test.go) | Integrationstest · Planlægger flytning og gemmer delresultater | `TestInterruptedMoveFinishesFromThePlan` |
| [media_search_integration_test.go](../../../internal/postgres/media_search_integration_test.go) | Integrationstest af mediesøgning | `TestSearchMediaMatchesNamesAndSkipsDeletedTitles` |
| [media_status_integration_test.go](../../../internal/postgres/media_status_integration_test.go) | Integrationstest · Udleder mediets aktuelle status | `TestLibraryStatusAndStartingWorkAgain` |
| [media_status_test.go](../../../internal/postgres/media_status_test.go) | Test · Udleder mediets aktuelle status | `TestScopeCoveredByLibraryFiles` |
| [media_title_match_integration_test.go](../../../internal/postgres/media_title_match_integration_test.go) | Integrationstest af titelmatch | `TestMatchMediaTitlesMatchesExactKindTitlesInOneBatch` |
| [migrations_integration_test.go](../../../internal/postgres/migrations_integration_test.go) | Integrationstest af skemamigreringer | `TestMigrationsFromZeroAreCompleteAndRerunIsNoOp` |
| [movie_year_integration_test.go](../../../internal/postgres/movie_year_integration_test.go) | Integrationstest af årstal for film | `TestMovieYearConflictStopsPreviouslyEligibleGrab` |
| [observation_retention_integration_test.go](../../../internal/postgres/observation_retention_integration_test.go) | Integrationstest · Styrer levetiden for observationer | `TestPruneRepeatedObservationsRemovesOnlyUnreferencedRepeatsAndArchivesThem` |
| [oldboys_test.go](../../../internal/postgres/oldboys_test.go) | Test af OldBoys-lager | `TestNativeCommissionPreservesProviderAndReplacementStalesSnapshots` |
| [outbox_priority_integration_test.go](../../../internal/postgres/outbox_priority_integration_test.go) | Integrationstest af prioritet i jobkøen | `TestClaimOutboxPrefersLifecycleWorkOverSearchBacklog` |
| [outbox_retention_integration_test.go](../../../internal/postgres/outbox_retention_integration_test.go) | Integrationstest af oprydning i køhistorik | `TestDeleteCompletedOutboxHistoryKeepsEverythingDedupeReliesOn` |
| [outbox_timing_integration_test.go](../../../internal/postgres/outbox_timing_integration_test.go) | Integrationstest af tidsmålinger for job | `TestOutboxTimingSeparatesPlannedQueueWorkAndRetry` |
| [owner_cancel_integration_test.go](../../../internal/postgres/owner_cancel_integration_test.go) | Integrationstest · Registrerer ejerens annullering | `TestCancelWorkflowForOwnerAllowsSettledAttentionWork` |
| [owner_digest_integration_test.go](../../../internal/postgres/owner_digest_integration_test.go) | Integrationstest af ejerens resumé | `TestOwnerDigestReadsWindowAndQueuesNotificationDetail` |
| [owner_discovery_integration_test.go](../../../internal/postgres/owner_discovery_integration_test.go) | Integrationstest · Bestiller og igangsætter ny opdagelse af kandidater | `TestOwnerDiscoveryAdvancesScheduleWithoutOpeningRound` |
| [owner_recovery_integration_test.go](../../../internal/postgres/owner_recovery_integration_test.go) | Integrationstest af genopretning på ejerens initiativ | `TestRecordPreSubmissionRejectionDoesNotSpendRoundSlot` |
| [owner_replacement_identity_integration_test.go](../../../internal/postgres/owner_replacement_identity_integration_test.go) | Integrationstest af identitet ved manuel erstatning | `TestOwnerReplacementPinsTheSelectedPublicationAcrossClients` |
| [plex_bulk_reconfirmation_integration_test.go](../../../internal/postgres/plex_bulk_reconfirmation_integration_test.go) | Integrationstest · Gentager Plex-bekræftelse for flere poster | `TestReconfirmTimedOutPlexOnlyRequeuesTimedOutWorkflows` |
| [plex_publication_integration_test.go](../../../internal/postgres/plex_publication_integration_test.go) | Integrationstest af publicering i Plex | `TestMoviePlexPublicationSymlinkRecognitionAndUpgrade` |
| [plex_reconfirmation_integration_test.go](../../../internal/postgres/plex_reconfirmation_integration_test.go) | Integrationstest af gentagen Plex-bekræftelse | `TestPlexReconfirmationRetriesTimedOutVerifiedLinks` |
| [policy_application_integration_test.go](../../../internal/postgres/policy_application_integration_test.go) | Integrationstest · Anvender ændret politik på arbejdsgange | `TestUpdateQualityProfilePolicyAtVersionRejectsStaleWrite` |
| [problems_test.go](../../../internal/postgres/problems_test.go) | Test · Samler problemer der kræver handling | `TestHumanizeCode` |
| [profile_rename_rounds_integration_test.go](../../../internal/postgres/profile_rename_rounds_integration_test.go) | Integrationstest af profilomdøbning under en runde | `TestRenamingAProfileKeepsItsRoundsCurrent` |
| [provider_limits_integration_test.go](../../../internal/postgres/provider_limits_integration_test.go) | Integrationstest · Gemmer og aflæser udbydergrænser | `TestProviderCounterMigrationPreservesAgesAndRecentProbe` |
| [publication_test.go](../../../internal/postgres/publication_test.go) | Test · Indlæser filer og versioner til publicering | `TestReleaseTokenDistinguishesSelectionsWithTheSameTimestampPrefix` |
| [quality_profile_concurrency_integration_test.go](../../../internal/postgres/quality_profile_concurrency_integration_test.go) | Integrationstest af samtidige profilændringer | `TestUpdateQualityProfileRejectsStaleEditAndKeepsNewerRequiredRules` |
| [quality_profile_delete_integration_test.go](../../../internal/postgres/quality_profile_delete_integration_test.go) | Integrationstest · Kontrollerer brug og erstatning før profilsletning | `TestDeleteQualityProfileOnlyWhenUnused` |
| [quality_profile_routing_test.go](../../../internal/postgres/quality_profile_routing_test.go) | Test af valg af kvalitetsprofil | `TestQualityProfileCanonicalizesOriginalLanguageRouting` |
| [readmodels_test.go](../../../internal/postgres/readmodels_test.go) | Test · Henter tællere til kontrolpanelet | `TestIntegrationConfigurationStateDistinguishesDisabledFromUncommissioned` |
| [recycle_companion_integration_test.go](../../../internal/postgres/recycle_companion_integration_test.go) | Integrationstest af ledsagefiler i papirkurven | `TestDeletingATitleRecyclesItsSubtitleLinks` |
| [release_bans_integration_test.go](../../../internal/postgres/release_bans_integration_test.go) | Integrationstest af udgivelsesblokeringer | `TestReleaseBansAddListRemove` |
| [release_failure_events_migration_integration_test.go](../../../internal/postgres/release_failure_events_migration_integration_test.go) | Integrationstest af migrering af udgivelsesfejl | `TestReleaseFailureEventMigrationBackfillsCurrentCache` |
| [relocate_integration_test.go](../../../internal/postgres/relocate_integration_test.go) | Integrationstest · Flytter arbejdsgangens links | `TestRelocateWorkflowLinksMovesSymlinkAndRecordsRoot` |
| [required_resolution_integration_test.go](../../../internal/postgres/required_resolution_integration_test.go) | Integrationstest · Finder opløsningskrav pr. job | `TestRequiredResolutionsForJobReadsTheRoundAndTheLiveProfile` |
| [rescan_rounds_integration_test.go](../../../internal/postgres/rescan_rounds_integration_test.go) | Integrationstest af runder efter genlæsning | `TestRescanFoundReleaseOpensTheNextRoundOncePerDay` |
| [retained_movie_integration_test.go](../../../internal/postgres/retained_movie_integration_test.go) | Integrationstest · Bestiller og indlæser kontrol af en bevaret film | `TestRetainedMovieInspectionPreservesSlotInventoryAndVerifiedSelection` |
| [retrieval_recovery_integration_test.go](../../../internal/postgres/retrieval_recovery_integration_test.go) | Integrationstest · Vurderer om hentning kan gentages efter fejl | `TestRetrievalRecoveryUsesRemainingSlotAndBestDanishEvidence` |
| [retrieval_recovery_migration_integration_test.go](../../../internal/postgres/retrieval_recovery_migration_integration_test.go) | Integrationstest af migrering af genforsøg ved hentning | `TestRetrievalRecoveryMigrationPreservesParkedWork` |
| [runtime_settings_integration_test.go](../../../internal/postgres/runtime_settings_integration_test.go) | Integrationstest af driftsindstillinger | `TestRuntimeSettingsRoundTrip` |
| [search_held_rescore_integration_test.go](../../../internal/postgres/search_held_rescore_integration_test.go) | Integrationstest af ny rangering af tilbageholdte kandidater | `TestPersistSearchRescoredHeldObservationPreservesHistoryAndIsIdempotent` |
| [search_partial_integration_test.go](../../../internal/postgres/search_partial_integration_test.go) | Integrationstest af delvise søgeresultater | `TestPartialSearchDoesNotReportAbsenceOrIncreaseBackoff` |
| [search_partial_retry_integration_test.go](../../../internal/postgres/search_partial_retry_integration_test.go) | Integrationstest · Lagrer korte genforsøg for ufuldstændige søgninger | `TestSearchPartialRetryPersistsScopesAndCloses` |
| [search_partial_retry_migration_integration_test.go](../../../internal/postgres/search_partial_retry_migration_integration_test.go) | Integrationstest af migrering for delvise søgesvar | `TestSearchPartialRetryMigrationFromPopulatedSchema49` |
| [search_partial_retry_rollback_integration_test.go](../../../internal/postgres/search_partial_retry_rollback_integration_test.go) | Integrationstest af tilbagerulning ved gentaget delsøgning | `TestPersistSearchRollbackWhenNextContinuationEventFails` |
| [search_retry_test.go](../../../internal/postgres/search_retry_test.go) | Test af nyt søgeforsøg | `TestIncompleteSearchRetryRespectsProviderDeferralsAndFloor` |
| [search_selection_test.go](../../../internal/postgres/search_selection_test.go) | Test af valg af søgeresultat | `TestSelectRankedCandidateFallsBackToKnownEligible` |
| [search_semantic_reuse_integration_test.go](../../../internal/postgres/search_semantic_reuse_integration_test.go) | Integrationstest af genbrug af tilsvarende søgninger | `TestPersistSearchReusesObservationWhenOnlyTimestampsChange` |
| [season_episodes_integration_test.go](../../../internal/postgres/season_episodes_integration_test.go) | Integrationstest af episoder pr. sæson | `TestMediaDetailListsExpectedEpisodes` |
| [season_pack_integration_test.go](../../../internal/postgres/season_pack_integration_test.go) | Integrationstest af sæsonpakker | `TestSeasonPackHoldsExactlyOneActiveAcquisitionJob` |
| [season_search_integration_test.go](../../../internal/postgres/season_search_integration_test.go) | Integrationstest · Deler sæsonsvar mellem åbne episodeforløb | `TestSharedSeasonResponseServesOnlyWhatAnEpisodeSearchWouldStillFind` |
| [seerr_auto_route_test.go](../../../internal/postgres/seerr_auto_route_test.go) | Test af automatisk placering af Seerr-ønsker | `TestClassifySeerrAutoRoute` |
| [seerr_episode_status_integration_test.go](../../../internal/postgres/seerr_episode_status_integration_test.go) | Integrationstest af Seerr-status pr. episode | `TestSeerrStatusCountsSeasonsCoveredByEpisodeWorkflows` |
| [seerr_profile_routing_integration_test.go](../../../internal/postgres/seerr_profile_routing_integration_test.go) | Integrationstest af profilvalg for Seerr | `TestSeerrRoutesReliableOriginalLanguageMetadataToMatchingProfile` |
| [seerr_requests_integration_test.go](../../../internal/postgres/seerr_requests_integration_test.go) | Integrationstest · Henter oversigt og detaljer om Seerr-ønsker | `TestSeerrRequestsReadModelSpansInstances` |
| [seerr_requests_test.go](../../../internal/postgres/seerr_requests_test.go) | Test · Henter oversigt og detaljer om Seerr-ønsker | `TestSeerrRequestLifecycleMapping` |
| [seerr_revocation_integration_test.go](../../../internal/postgres/seerr_revocation_integration_test.go) | Integrationstest · Afstemmer manglende og tilbagetrukne ønsker | `TestSeerrRevocationReachesEpisodeWorkflowsOfOwnedSeasons` |
| [seerr_routes_integration_test.go](../../../internal/postgres/seerr_routes_integration_test.go) | Integrationstest · Gemmer Seerr-regler og observerede mapper | `TestSeerrLibraryRouteHonorsChosenRootFolder` |
| [seerr_status_integration_test.go](../../../internal/postgres/seerr_status_integration_test.go) | Integrationstest · Udleder tilgængelighed til statussynkronisering | `TestSeerrStatusContextAndBootstrapAreExactAndIdempotent` |
| [server_secrets_test.go](../../../internal/postgres/server_secrets_test.go) | Test · Afgrænser nøgler som kun serveren må bruge | `TestServerOnlySecretReference` |
| [settings_delete_integration_test.go](../../../internal/postgres/settings_delete_integration_test.go) | Integrationstest · Sletter rødder og integrationer | `TestDeleteLibraryRootAndIntegrationOnlyWhenUnused` |
| [store_jit_test.go](../../../internal/postgres/store_jit_test.go) | Test af JIT-indstillinger for PostgreSQL | `TestOpenTurnsJITOffUnlessTheURLSetsIt` |
| [store_test.go](../../../internal/postgres/store_test.go) | Test af størrelsen på forbindelsespuljen | `TestResolveMaxConns` |
| [stores_test.go](../../../internal/postgres/stores_test.go) | Test af at alle delpakker deler den samme forbindelsespulje | `TestNewStoreWiresEverySubject` |
| [stream_measurements_integration_test.go](../../../internal/postgres/stream_measurements_integration_test.go) | Integrationstest af streammålinger | `TestStreamMeasurementsBelongToOneExactUpload` |
| [streamingstore_integration_test.go](../../../internal/postgres/streamingstore_integration_test.go) | Integrationstest af streaminglagrets integration | `TestStreamingPlaybackAndReleaseHealthStores` |
| [subtitles_integration_test.go](../../../internal/postgres/subtitles_integration_test.go) | Integrationstest · Henter undertekstkrav og registrerer kontrol | `TestSubtitleVerificationRetriesExactReleaseAndPreservesCurrentMedia` |
| [subtitles_policy_test.go](../../../internal/postgres/subtitles_policy_test.go) | Test af undertekstkrav | `TestMergeRequiredSubtitlesFailsClosed` |
| [subtitles_support_integration_test.go](../../../internal/postgres/subtitles_support_integration_test.go) | Integrationstest af understøttelse af undertekster | `TestDeferredOutboxWorkDoesNotConsumeAnAttempt` |
| [support_self_healing_integration_test.go](../../../internal/postgres/support_self_healing_integration_test.go) | Integrationstest af automatisk afhjælpning af supportsager | `TestSupportSelfHealingMigrationAndLifecycle` |
| [support_tickets_integration_test.go](../../../internal/postgres/support_tickets_integration_test.go) | Integrationstest af supportsager | `TestSupportTicketsLifecycle` |
| [unarchive_integration_test.go](../../../internal/postgres/unarchive_integration_test.go) | Integrationstest af gendannelse fra arkiv | `TestSeerrRequestAfterArchiveRevivesMedia` |
| [viewer_expiry_integration_test.go](../../../internal/postgres/viewer_expiry_integration_test.go) | Integrationstest af udløb af seeradgang | `TestViewerGuestPassEndIsStoredAndCleared` |
| [viewer_sharing_alerts_integration_test.go](../../../internal/postgres/viewer_sharing_alerts_integration_test.go) | Integrationstest af advarsler om kontodeling | `TestViewerSharingAlertsPersistAndClear` |
| [viewer_teen_profile_migration_integration_test.go](../../../internal/postgres/viewer_teen_profile_migration_integration_test.go) | Integrationstest af migrering af ungdomsprofiler | `TestViewerTeenProfileMigrationKeepsEveryAddress` |
| [viewer_watchlist_integration_test.go](../../../internal/postgres/viewer_watchlist_integration_test.go) | Integrationstest af seerens huskeliste | `TestViewerWatchlistAddMoveRemoveAndLimit` |
| [wanted_pagination_integration_test.go](../../../internal/postgres/wanted_pagination_integration_test.go) | Integrationstest af sideinddeling af manglende medier | `TestListWantedPageHasStableTieBreakerAcrossEqualTimestamps` |
