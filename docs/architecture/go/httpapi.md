# HTTP-ruter, adgangskrav og API-svar

[Alle pakker](README.md) · [Kildemappe](../../../internal/httpapi) · [Områder og test](../areas.md)

Pakken ligger i `internal/httpapi`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [access_recovery.go](../../../internal/httpapi/access_recovery.go) | Håndterer gendannelse af adgang | `retryAccessRejectedRelease` |
| [adoption.go](../../../internal/httpapi/adoption.go) | Modtager handlinger på eksisterende filer til import | `listAdoptionBatches` |
| [agent_reads.go](../../../internal/httpapi/agent_reads.go) | Udstiller læseadgang til agenter | `listIndexerUsage` |
| [altmount_status.go](../../../internal/httpapi/altmount_status.go) | Viser AltMount-status | `getAltMountStatus` |
| [altmount_switch.go](../../../internal/httpapi/altmount_switch.go) | Modtager skift af AltMount | `switchAltMount` |
| [api_catalog.go](../../../internal/httpapi/api_catalog.go) | Registrerer ruter med adgangskrav og virkning | `apiOperations` |
| [api_inputs.go](../../../internal/httpapi/api_inputs.go) | Definerer API'ets inputtyper | `createImportListInput` |
| [backups.go](../../../internal/httpapi/backups.go) | Modtager handlinger på sikkerhedskopier | `listBackups` |
| [catalog_studio.go](../../../internal/httpapi/catalog_studio.go) | Udstiller katalogredigering | `catalogErrorStatus` |
| [collection_editor.go](../../../internal/httpapi/collection_editor.go) | Håndterer redigering af samlinger | `tileError` |
| [collections.go](../../../internal/httpapi/collections.go) | Udstiller samlinger | `listCalendar` |
| [connection_check.go](../../../internal/httpapi/connection_check.go) | Tester integrationsforbindelser | `checkConnection` |
| [cross_site.go](../../../internal/httpapi/cross_site.go) | Kontrollerer kald på tværs af websteder | `refuseCrossSite` |
| [doc.go](../../../internal/httpapi/doc.go) | Pakkens ansvar og grænser · HTTP-ruter, adgangskrav og API-svar | — |
| [error_log.go](../../../internal/httpapi/error_log.go) | Giver adgang til fejlloggen | `listErrorLog` |
| [import_lists.go](../../../internal/httpapi/import_lists.go) | Administrerer importlister | `listImportLists` |
| [indexer_roi.go](../../../internal/httpapi/indexer_roi.go) | Viser udbytte pr. indeksudbyder | `streamingIndexerROI` |
| [lanes.go](../../../internal/httpapi/lanes.go) | Administrerer behandlingskøer | `listBackgroundLanes` |
| [library.go](../../../internal/httpapi/library.go) | Lister bibliotekets indhold | `listLibrary` |
| [maintenance.go](../../../internal/httpapi/maintenance.go) | Modtager vedligeholdelseshandlinger | `parseStaleOutboxDays` |
| [media.go](../../../internal/httpapi/media.go) | Finder medier og deres metadata | `discovery` |
| [media_archive.go](../../../internal/httpapi/media_archive.go) | Arkiverer medier | `archiveMedia` |
| [media_create.go](../../../internal/httpapi/media_create.go) | Opretter medier fra brugerinput | `createMedia` |
| [media_identities.go](../../../internal/httpapi/media_identities.go) | Håndterer mediers eksterne id'er | `parseTMDBIDs` |
| [media_list.go](../../../internal/httpapi/media_list.go) | Lister medier | `getMediaDetail` |
| [media_metadata.go](../../../internal/httpapi/media_metadata.go) | Opdaterer mediers metadata | `refreshMediaMetadata` |
| [media_recycle.go](../../../internal/httpapi/media_recycle.go) | Håndterer medier i papirkurven | `listRecycle` |
| [media_title_match.go](../../../internal/httpapi/media_title_match.go) | Matcher medietitler via API'et | `matchMediaTitles` |
| [modules.go](../../../internal/httpapi/modules.go) | Læser og ændrer aktiverede moduler | `loadModules` |
| [notices.go](../../../internal/httpapi/notices.go) | Udstiller beskeder til ejeren | `listNotices` |
| [notifications.go](../../../internal/httpapi/notifications.go) | Administrerer notifikationsmål | `listNotificationDestinations` |
| [nuvio_sync.go](../../../internal/httpapi/nuvio_sync.go) | Synkroniserer med Nuvio | `nuvioSyncStatus` |
| [oldboys_credentials.go](../../../internal/httpapi/oldboys_credentials.go) | Håndterer loginoplysninger til OldBoys | `oldBoysCredentialsStatus` |
| [openapi.go](../../../internal/httpapi/openapi.go) | Danner OpenAPI ud fra registrerede ruter | `apiIndex` |
| [ops.go](../../../internal/httpapi/ops.go) | Udstiller driftsdata | `systemLogs` |
| [owner_summary.go](../../../internal/httpapi/owner_summary.go) | Viser ejerens samlede overblik | `weeklySummaryViewFrom` |
| [plex_access.go](../../../internal/httpapi/plex_access.go) | Kontrollerer og retter Plex-adgang | `fixPlexAccess` |
| [plex_login.go](../../../internal/httpapi/plex_login.go) | Håndterer Plex-login | `plexLoginAvailable` |
| [problems.go](../../../internal/httpapi/problems.go) | Viser problemer der kræver handling | `listProblems` |
| [prowlarr.go](../../../internal/httpapi/prowlarr.go) | Modtager import fra Prowlarr | `createProwlarrImport` |
| [quality_presets.go](../../../internal/httpapi/quality_presets.go) | Lister foruddefinerede kvalitetsprofiler | `listQualityProfilePresets` |
| [read_models.go](../../../internal/httpapi/read_models.go) | Leverer samlede læsevisninger | `listWanted` |
| [recommended_setup.go](../../../internal/httpapi/recommended_setup.go) | Starter den anbefalede opsætning | `recommendedSetup` |
| [release_blocks.go](../../../internal/httpapi/release_blocks.go) | Administrerer blokeringer af udgivelser | `listReleaseBlocks` |
| [request_decisions.go](../../../internal/httpapi/request_decisions.go) | Afgør ønsker og gentager udløbne Plex-bekræftelser | `decideRequest` |
| [retained_movie.go](../../../internal/httpapi/retained_movie.go) | Starter ny kontrol af en bevaret film | `reinspectRetainedMovie` |
| [seerr_routes.go](../../../internal/httpapi/seerr_routes.go) | Administrerer regler for Seerr-ønsker | `listSeerrRoutes` |
| [seerr_webhook.go](../../../internal/httpapi/seerr_webhook.go) | Modtager webhook fra Seerr | `seerrWebhook` |
| [seerr_webhook_setup.go](../../../internal/httpapi/seerr_webhook_setup.go) | Konfigurerer Seerr-webhook | `suggestedSeerrWebhookURL` |
| [servarr.go](../../../internal/httpapi/servarr.go) | Registrerer Servarr-ruter og systemstatus | `requireServarr` |
| [servarr_movies.go](../../../internal/httpapi/servarr_movies.go) | Efterligner Radarrs filmoperationer | `servarrMovie` |
| [servarr_series.go](../../../internal/httpapi/servarr_series.go) | Efterligner Sonarrs serieoperationer | `servarrSeries` |
| [server.go](../../../internal/httpapi/server.go) | Samler HTTP-server, ruter og fælles svar | `New` |
| [settings.go](../../../internal/httpapi/settings.go) | Administrerer ejerens indstillinger | `listIntegrations` |
| [setup.go](../../../internal/httpapi/setup.go) | Gemmer integrationsnøgler og forbindelser | `saveIntegrationSecret` |
| [setup_status.go](../../../internal/httpapi/setup_status.go) | Viser hvor langt opsætningen er | `setupStatus` |
| [streaming.go](../../../internal/httpapi/streaming.go) | Modtager streamsøgning og klargøring og oplyser om NZB-hentning | `streamingSearch` |
| [streaming_bans.go](../../../internal/httpapi/streaming_bans.go) | Administrerer blokerede streamudgivelser | `listReleaseBans` |
| [streaming_budgets.go](../../../internal/httpapi/streaming_budgets.go) | Viser budgetter til streaming | `streamingBudgets` |
| [streaming_probe.go](../../../internal/httpapi/streaming_probe.go) | Afprøver streamingkilder | `streamingProbe` |
| [streaming_readiness.go](../../../internal/httpapi/streaming_readiness.go) | Viser om streaming er klar | `streamingReadiness` |
| [streaming_settings.go](../../../internal/httpapi/streaming_settings.go) | Ændrer streamingindstillinger | `ApplySavedStreamingSettings` |
| [stremio_addon.go](../../../internal/httpapi/stremio_addon.go) | Udstiller Stremio-tilføjelsen | `SetStremio` |
| [stremio_catalog.go](../../../internal/httpapi/stremio_catalog.go) | Håndterer Stremio-kataloger | `catalogProfiles` |
| [stremio_playback.go](../../../internal/httpapi/stremio_playback.go) | Viser og styrer afspilning | `stremioPlayback` |
| [stremio_settings.go](../../../internal/httpapi/stremio_settings.go) | Ændrer Stremio-indstillinger | `updateStremioSettings` |
| [stremio_tokens.go](../../../internal/httpapi/stremio_tokens.go) | Håndterer Stremio-tokens | `rotateStremioViewer` |
| [stremio_viewers.go](../../../internal/httpapi/stremio_viewers.go) | Administrerer seere | `listStremioViewers` |
| [support.go](../../../internal/httpapi/support.go) | Modtager supporthenvendelser og handlinger | `supportView` |
| [system.go](../../../internal/httpapi/system.go) | Viser systemstatus, kilder og helbred | `systemInfo` |
| [usenet_changes.go](../../../internal/httpapi/usenet_changes.go) | Behandler foreslåede Usenet-ændringer | `createUsenetServer` |
| [usenet_guards.go](../../../internal/httpapi/usenet_guards.go) | Kontrollerer forudsætninger for Usenet-ændringer | `keepsAnActiveUsenetServer` |
| [usenet_servers.go](../../../internal/httpapi/usenet_servers.go) | Administrerer Usenet-servere | `usenetAltMount` |
| [usenet_test_server.go](../../../internal/httpapi/usenet_test_server.go) | Tester en Usenet-server | `testUsenetServer` |
| [workflow_actions.go](../../../internal/httpapi/workflow_actions.go) | Udfører handlinger på arbejdsgange | `newWorkflowView` |
| [workflow_dryrun.go](../../../internal/httpapi/workflow_dryrun.go) | Simulerer en arbejdsgang | `dryRunWorkflowCandidates` |
| [workflows.go](../../../internal/httpapi/workflows.go) | Lister, opretter og starter arbejdsgange | `listWorkflows` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [access_recovery_test.go](../../../internal/httpapi/access_recovery_test.go) | Test · Håndterer gendannelse af adgang | `TestAccessRetryRouteRequiresOwnerAndExactSelection` |
| [agent_reads_test.go](../../../internal/httpapi/agent_reads_test.go) | Test · Udstiller læseadgang til agenter | `TestAgentReadEndpointsReportUsageQueueSearchesAndCandidates` |
| [altmount_status_test.go](../../../internal/httpapi/altmount_status_test.go) | Test · Viser AltMount-status | `TestAltMountStatusShowsDriveServersStreamsAndPlexView` |
| [altmount_switch_test.go](../../../internal/httpapi/altmount_switch_test.go) | Test · Modtager skift af AltMount | `TestSwitchAltMountGivesANormalAltMountMediaManagersBuild` |
| [api_catalog_test.go](../../../internal/httpapi/api_catalog_test.go) | Test · Registrerer ruter med adgangskrav og virkning | `TestAPICatalogIsCompleteAndConsistent` |
| [backups_download_test.go](../../../internal/httpapi/backups_download_test.go) | Test af hentning af sikkerhedskopi | `TestDownloadBackupRefusesPathsOutsideBackupDirectory` |
| [backups_list_test.go](../../../internal/httpapi/backups_list_test.go) | Test af liste over sikkerhedskopier | `TestBackupListMarksOnlyConfirmedDeletedFiles` |
| [cross_site_test.go](../../../internal/httpapi/cross_site_test.go) | Test · Kontrollerer kald på tværs af websteder | `TestRefuseCrossSiteBlocksOtherSitesButNotTheWebsiteOrServers` |
| [error_log_integration_test.go](../../../internal/httpapi/error_log_integration_test.go) | Integrationstest · Giver adgang til fejlloggen | `TestErrorLogAPIRedactsCredentialsAndRequiresOwner` |
| [import_lists_mdblist_integration_test.go](../../../internal/httpapi/import_lists_mdblist_integration_test.go) | Integrationstest af importlister fra MDBList | `TestFollowedMDBListAddsNewTitlesLikeAdd` |
| [indexer_roi_test.go](../../../internal/httpapi/indexer_roi_test.go) | Test · Viser udbytte pr. indeksudbyder | `TestStreamingIndexerROIEndpoint` |
| [internal_url_test.go](../../../internal/httpapi/internal_url_test.go) | Test af interne adresser | `TestInternalURLUsesTheConfiguredOriginOrTheComposeName` |
| [lanes_test.go](../../../internal/httpapi/lanes_test.go) | Test · Administrerer behandlingskøer | `TestBackgroundLaneIDsMatchStremioScheduler` |
| [library_test.go](../../../internal/httpapi/library_test.go) | Test · Lister bibliotekets indhold | `TestLibraryPageHTTP` |
| [media_lookup_test.go](../../../internal/httpapi/media_lookup_test.go) | Test af medieopslag | `TestPlaybackLooksUpOneExactLibraryIdentity` |
| [media_title_match_test.go](../../../internal/httpapi/media_title_match_test.go) | Test · Matcher medietitler via API'et | `TestMediaTitleMatchesHTTP` |
| [mount_health_test.go](../../../internal/httpapi/mount_health_test.go) | Test af monteringsstatus | `TestAltMountMountHealthReportsEachEnabledClient` |
| [mutating_streaming_routes_test.go](../../../internal/httpapi/mutating_streaming_routes_test.go) | Test af streamingruter der ændrer data | `TestMutatingStreamingRoutesRejectUnauthenticatedWrongTokenAndCrossSite` |
| [notices_test.go](../../../internal/httpapi/notices_test.go) | Test · Udstiller beskeder til ejeren | `TestListNoticesRequiresOwnerAndReturnsFeed` |
| [nuvio_addon_contract_test.go](../../../internal/httpapi/nuvio_addon_contract_test.go) | Test af Nuvios forventninger til tilføjelsens API | `TestNuvioAddonRoutesStayOpenToThePlayerToken` |
| [oldboys_credentials_test.go](../../../internal/httpapi/oldboys_credentials_test.go) | Test · Håndterer loginoplysninger til OldBoys | `TestOldBoysCredentialsRequireOwnerEvenWhenUnavailable` |
| [owner_discovery_test.go](../../../internal/httpapi/owner_discovery_test.go) | Test af ejerens søgestart | `TestOwnerDiscoveryRouteRequiresOwner` |
| [owner_summary_test.go](../../../internal/httpapi/owner_summary_test.go) | Test · Viser ejerens samlede overblik | `TestWeeklySummaryViewMapsCountsAndTopTitles` |
| [player_token_test.go](../../../internal/httpapi/player_token_test.go) | Test af adgangstoken til afspiller | `TestPlayerTokenOpensOnlyThePlaybackRoutes` |
| [plex_access_test.go](../../../internal/httpapi/plex_access_test.go) | Test · Kontrollerer og retter Plex-adgang | `TestFixPlexAccessGivesPlexAltMountThroughCosmos` |
| [plex_login_test.go](../../../internal/httpapi/plex_login_test.go) | Test · Håndterer Plex-login | `TestOwnerLogsInWithPlex` |
| [problems_test.go](../../../internal/httpapi/problems_test.go) | Test · Viser problemer der kræver handling | `TestRedactSupportText` |
| [prowlarr_secret_test.go](../../../internal/httpapi/prowlarr_secret_test.go) | Test af Prowlarr-hemmeligheder | `TestProwlarrUploadNeverReturnsTheIndexerKeys` |
| [quality_profile_update_integration_test.go](../../../internal/httpapi/quality_profile_update_integration_test.go) | Integrationstest af opdatering af kvalitetsprofil | `TestQualityProfileUpdateAPIRefusesStaleEditsWithoutLosingRequiredRules` |
| [recommended_setup_test.go](../../../internal/httpapi/recommended_setup_test.go) | Test · Starter den anbefalede opsætning | `TestRecommendedSetupCreatesProvenRootsAndProfiles` |
| [release_intelligence_integration_test.go](../../../internal/httpapi/release_intelligence_integration_test.go) | Integrationstest af udgivelsesdata | `TestQualityProfilePresetAPIPreservesHardRulesAndGuardsVersion` |
| [repair_request_test.go](../../../internal/httpapi/repair_request_test.go) | Test af bestilling af reparation | `TestReplacementRequestNeedsOwnerAndASafePath` |
| [request_decisions_test.go](../../../internal/httpapi/request_decisions_test.go) | Test · Afgør ønsker og gentager udløbne Plex-bekræftelser | `TestRequestDecisionRoutesRequireOwnerAndSeerr` |
| [requests_test.go](../../../internal/httpapi/requests_test.go) | Test af ønsker via API | `TestRequestsRoutesRequireOwner` |
| [retained_movie_test.go](../../../internal/httpapi/retained_movie_test.go) | Test · Starter ny kontrol af en bevaret film | `TestRetainedMovieRouteOwnerAndInputGuards` |
| [seerr_webhook_setup_test.go](../../../internal/httpapi/seerr_webhook_setup_test.go) | Test · Konfigurerer Seerr-webhook | `TestOwnerPointsSeerrAtMediaManager` |
| [servarr_null_test.go](../../../internal/httpapi/servarr_null_test.go) | Test af tomme Servarr-værdier | `TestServarrUpdateRejectsJSONNull` |
| [servarr_test.go](../../../internal/httpapi/servarr_test.go) | Test · Registrerer Servarr-ruter og systemstatus | `TestServarrCompatibilityAPI` |
| [server_integration_test.go](../../../internal/httpapi/server_integration_test.go) | Integrationstest · Samler HTTP-server, ruter og fælles svar | `TestCreateMovieAndSeriesThroughOwnerAPI` |
| [setup_test.go](../../../internal/httpapi/setup_test.go) | Test · Gemmer integrationsnøgler og forbindelser | `TestOwnerConnectsPlexFromTheWebsite` |
| [streaming_choices_test.go](../../../internal/httpapi/streaming_choices_test.go) | Test af streamvalg | `TestStreamingChoiceSurvivesARestart` |
| [streaming_probe_test.go](../../../internal/httpapi/streaming_probe_test.go) | Test · Afprøver streamingkilder | `TestStreamingHealthValidationAndAuth` |
| [streaming_readiness_test.go](../../../internal/httpapi/streaming_readiness_test.go) | Test · Viser om streaming er klar | `TestStreamingReadinessLastRunStaysWithinQueryBudget` |
| [streaming_test.go](../../../internal/httpapi/streaming_test.go) | Test · Modtager streamsøgning, NZB og klargøring | `TestStreamingOwnerBoundary` |
| [stremio_addon_test.go](../../../internal/httpapi/stremio_addon_test.go) | Test · Udstiller Stremio-tilføjelsen | `TestStremioViewerDolbyVisionChoice` |
| [stremio_streaming_settings_test.go](../../../internal/httpapi/stremio_streaming_settings_test.go) | Test af tilføjelsens streamingindstillinger | `TestStreamingSettingsRejectsInvalidAndEmptyInputWithDefaultsIntact` |
| [support_test.go](../../../internal/httpapi/support_test.go) | Test · Modtager supporthenvendelser og handlinger | `TestSupportViewCarriesAutomaticActions` |
| [system_info_test.go](../../../internal/httpapi/system_info_test.go) | Test af systemoplysninger | `TestSystemInfoReportsBuildIdentity` |
| [tmdb_discovery_test.go](../../../internal/httpapi/tmdb_discovery_test.go) | Test af forslag fra TMDB | `TestTitleSearchUsesTMDBWhenNoSeerrIsConnected` |
| [usenet_servers_concurrency_test.go](../../../internal/httpapi/usenet_servers_concurrency_test.go) | Test af samtidige ændringer af Usenet-servere | `TestConcurrentUsenetChangesKeepAnEnabledServer` |
| [usenet_servers_test.go](../../../internal/httpapi/usenet_servers_test.go) | Test · Administrerer Usenet-servere | `TestOwnerManagesUsenetServersThroughAltMount` |
| [workflow_actions_test.go](../../../internal/httpapi/workflow_actions_test.go) | Test · Udfører handlinger på arbejdsgange | `TestWorkflowActionsFollowTheReadModel` |
