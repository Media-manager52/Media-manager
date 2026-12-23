# Tilføjelse, katalog, streams, portal og seere

[Alle pakker](README.md) · [Kildemappe](../../../internal/stremio) · [Områder og test](../areas.md)

Pakken ligger i `internal/stremio`.

Relevante områdetest omfatter `scripts/dev/check-area.sh stremio`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [addon.go](../../../internal/stremio/addon.go) | Definerer tilføjelsens tilstand og mellemlagre | `addon` |
| [addon_catalog.go](../../../internal/stremio/addon_catalog.go) | Besvarer katalogforespørgsler | `metaPreview` |
| [addon_catalog_rules.go](../../../internal/stremio/addon_catalog_rules.go) | Vælger den rette katalogbehandler | `catalogDispatch` |
| [addon_manifest.go](../../../internal/stremio/addon_manifest.go) | Sammensætter tilføjelsens manifest | `snapshotCatalogHasTitles` |
| [addon_routes.go](../../../internal/stremio/addon_routes.go) | Fordeler HTTP-kald til tilføjelsens funktioner | `newAddon` |
| [addon_stream.go](../../../internal/stremio/addon_stream.go) | Finder streams og kontrollerer børneadgang | `stream` |
| [addon_streams.go](../../../internal/stremio/addon_streams.go) | Omsætter filer og status til streambeskrivelser | `fileStream` |
| [addon_targets.go](../../../internal/stremio/addon_targets.go) | Fortolker Stremio-id'er og afspilningsmål | `variant` |
| [art.go](../../../internal/stremio/art.go) | Indlæser og anvender billedmanifest | `artDir` |
| [assets.go](../../../internal/stremio/assets.go) | Serverer logoer og mærker | `assetFile` |
| [boxing.go](../../../internal/stremio/boxing.go) | Beskriver boksekampe og kampdage | `id` |
| [boxing_cache.go](../../../internal/stremio/boxing_cache.go) | Gemmer og genindlæser bokseprogrammet | `boxingEnabled` |
| [boxing_catalog.go](../../../internal/stremio/boxing_catalog.go) | Viser boksekampe i kataloget | `boxingFights` |
| [card_duplicates.go](../../../internal/stremio/card_duplicates.go) | Fjerner gentagne titelkort | `trimCards` |
| [card_labels.go](../../../internal/stremio/card_labels.go) | Danner kortenes mærkater | `friendlySize` |
| [card_ranking.go](../../../internal/stremio/card_ranking.go) | Prioriterer titelkort | `releaseBingeGroup` |
| [card_recommendations.go](../../../internal/stremio/card_recommendations.go) | Udvælger anbefalede kort | `recommendedKind` |
| [cards.go](../../../internal/stremio/cards.go) | Sammensætter titelkort til visning | `measuredDanishAudio` |
| [catalog_build.go](../../../internal/stremio/catalog_build.go) | Kører katalogbygning | `refreshCatalog` |
| [catalog_compare.go](../../../internal/stremio/catalog_compare.go) | Sammenligner kataloger | `compareSnapshots` |
| [catalog_files.go](../../../internal/stremio/catalog_files.go) | Låser og udskifter katalogfiler | `Error` |
| [catalog_lint.go](../../../internal/stremio/catalog_lint.go) | Kontrollerer kvaliteten af katalogrækker | `lintCatalogConfig` |
| [catalog_load.go](../../../internal/stremio/catalog_load.go) | Indlæser katalogdefinitioner | `loadCatalogSet` |
| [catalog_manifest.go](../../../internal/stremio/catalog_manifest.go) | Udstiller katalogrækker og biblioteker i manifestet | `Manifest` |
| [catalog_match.go](../../../internal/stremio/catalog_match.go) | Matcher titler mod filtre | `Matches` |
| [catalog_owner.go](../../../internal/stremio/catalog_owner.go) | Leverer katalogvisninger til ejeren | `StartCatalog` |
| [catalog_redaction.go](../../../internal/stremio/catalog_redaction.go) | Fjerner følsomme værdier fra kataloglog | `Write` |
| [catalog_refresh.go](../../../internal/stremio/catalog_refresh.go) | Opdaterer katalogindhold | `catalogDefaults` |
| [catalog_row_health.go](../../../internal/stremio/catalog_row_health.go) | Vurderer den enkelte rækkes tilstand | `mark` |
| [catalog_row_limits.go](../../../internal/stremio/catalog_row_limits.go) | Begrænser omfanget af katalogrækker | `catalogRowAgeLimit` |
| [catalog_scheduler.go](../../../internal/stremio/catalog_scheduler.go) | Planlægger katalogopdateringer | `runCatalogRefresh` |
| [catalog_sort.go](../../../internal/stremio/catalog_sort.go) | Sorterer katalogets indhold | `bestRating` |
| [catalog_studio.go](../../../internal/stremio/catalog_studio.go) | Validerer og redigerer katalogopsætning | `CatalogConfig` |
| [catalog_warnings.go](../../../internal/stremio/catalog_warnings.go) | Beskriver advarsler fra katalogkontrol | `lintDuplicateRowNames` |
| [catalogs.go](../../../internal/stremio/catalogs.go) | Definerer biblioteker, rækker og filtre | `showInHome` |
| [cinemeta.go](../../../internal/stremio/cinemeta.go) | Henter metadata gennem Cinemeta | `Meta` |
| [collection_editor.go](../../../internal/stremio/collection_editor.go) | Håndterer redigering af samlinger | `Collections` |
| [collections.go](../../../internal/stremio/collections.go) | Danner kataloger ud fra samlinger | `manifestID` |
| [configure.go](../../../internal/stremio/configure.go) | Viser opsætningssiden | `configure` |
| [deadlines.go](../../../internal/stremio/deadlines.go) | Tildeler tid til eksterne opslag og genkender timeout | `dependencyBudget` |
| [episode_cards.go](../../../internal/stremio/episode_cards.go) | Danner kort for enkelte episoder | `airLabel` |
| [episode_catalog.go](../../../internal/stremio/episode_catalog.go) | Bygger episodevisningen i kataloget | `episodeRow` |
| [episode_dates.go](../../../internal/stremio/episode_dates.go) | Fortolker premieredatoer for episoder | `today` |
| [episode_range.go](../../../internal/stremio/episode_range.go) | Genkender filer med flere afsnit ud fra navnet | `severalEpisodes` |
| [episode_refresh.go](../../../internal/stremio/episode_refresh.go) | Opdaterer episodeoversigten | `episodeRowsEnabled` |
| [episode_shows.go](../../../internal/stremio/episode_shows.go) | Finder serier til episodeoversigten | `episodeShows` |
| [episode_tmdb.go](../../../internal/stremio/episode_tmdb.go) | Slår episoder op hos TMDB | `Error` |
| [episodes.go](../../../internal/stremio/episodes.go) | Samler episodernes data | `newEpisodeSchedule` |
| [fallback_attempt.go](../../../internal/stremio/fallback_attempt.go) | Forsøger afspilning med en reservekilde | `tryFallback` |
| [fallback_commit.go](../../../internal/stremio/fallback_commit.go) | Registrerer brugt reservevalg og afgrænser erstatning | `consumeFallback` |
| [fallback_reservation.go](../../../internal/stremio/fallback_reservation.go) | Reserverer et reservevalg før brug | `reserveFallback` |
| [family_popular.go](../../../internal/stremio/family_popular.go) | Definerer familiens populære titler | `playbackSessionTime` |
| [genres.go](../../../internal/stremio/genres.go) | Normaliserer genrer til visning | `itemGenreLabels` |
| [history.go](../../../internal/stremio/history.go) | Indlæser seerhistorik og gemte pakker | `isSeasonPack` |
| [history_pack_match.go](../../../internal/stremio/history_pack_match.go) | Matcher en episode med en tidligere pakke | `packFor` |
| [history_pack_streams.go](../../../internal/stremio/history_pack_streams.go) | Genbruger streams fra tidligere pakker | `savedPackRelease` |
| [history_record.go](../../../internal/stremio/history_record.go) | Registrerer afspilning, pakke og måling | `recordPlayback` |
| [http_cache.go](../../../internal/stremio/http_cache.go) | Styrer HTTP-mellemlagring | `Header` |
| [lanes.go](../../../internal/stremio/lanes.go) | Kontrollerer om baggrundsarbejde er sat på pause | `lanePaused` |
| [live_meta_card.go](../../../internal/stremio/live_meta_card.go) | Bygger titelkort til rækker, der fyldes ved forespørgsel | `liveMetaCard` |
| [live_rows.go](../../../internal/stremio/live_rows.go) | Bygger dynamiske rækker fra målte udgivelser | `isSeriesRelease` |
| [live_settings.go](../../../internal/stremio/live_settings.go) | Validerer indstillinger og anvender dem under drift | `LiveSettings` |
| [logging.go](../../../internal/stremio/logging.go) | Logger hændelser fra tilføjelsen | `redactLogMessage` |
| [main.go](../../../internal/stremio/main.go) | Indlæser tilføjelsens grundkonfiguration | `loadConfig` |
| [measure.go](../../../internal/stremio/measure.go) | Måler udgivelsens afspilningsegenskaber | `mayHaveDanishSpeech` |
| [measure_candidates.go](../../../internal/stremio/measure_candidates.go) | Vælger ét mål ved listeåbning når profilen mangler en klar udgave | `skipMeasuring` |
| [measure_copy.go](../../../internal/stremio/measure_copy.go) | Vælger kopi inden for en gruppe og genbruger målinger | `pickGroupCopy` |
| [measurement_cost.go](../../../internal/stremio/measurement_cost.go) | Følger et baggrundsforsøgs forbrug hos indexeren | `meteredPreparation` |
| [measurement_insights.go](../../../internal/stremio/measurement_insights.go) | Sammenfatter erfaringer fra målinger | `MeasurementInsights` |
| [mediamanager.go](../../../internal/stremio/mediamanager.go) | Omsætter bibliotekets medier til interne typer | `Error` |
| [mediamanager_client.go](../../../internal/stremio/mediamanager_client.go) | Kalder Media Managers API | `newMediaManager` |
| [mediamanager_discovery.go](../../../internal/stremio/mediamanager_discovery.go) | Finder nye titler gennem Media Manager | `Detail` |
| [mediamanager_library.go](../../../internal/stremio/mediamanager_library.go) | Læser bibliotek gennem Media Manager | `Library` |
| [mediamanager_types.go](../../../internal/stremio/mediamanager_types.go) | Definerer data til Media Manager-kald | `identity` |
| [message_video.go](../../../internal/stremio/message_video.go) | Genererer en video med besked til afspilleren | `messageVideo` |
| [meta.go](../../../internal/stremio/meta.go) | Koordinerer opslag og mellemlagring af metadata | `newTVDBClient` |
| [meta_danish.go](../../../internal/stremio/meta_danish.go) | Vælger danske metadata | `applyDanishMeta` |
| [meta_episodes.go](../../../internal/stremio/meta_episodes.go) | Sammensætter episodernes metadata | `addMissingEpisodes` |
| [meta_genres.go](../../../internal/stremio/meta_genres.go) | Oversætter genrenavne til dansk | `translateDanishGenres` |
| [meta_page.go](../../../internal/stremio/meta_page.go) | Bygger en titels detaljevisning | `RawMeta` |
| [min_side_ratelimit.go](../../../internal/stremio/min_side_ratelimit.go) | Begrænser forespørgsler til Min side | `newMinSideLimiter` |
| [nuvio_bridge.go](../../../internal/stremio/nuvio_bridge.go) | Udveksler status og synkroniseringsordrer med Nuvio | `NuvioSync` |
| [official_streams.go](../../../internal/stremio/official_streams.go) | Finder officielle streamlinks | `officialStreams` |
| [pack_tracks.go](../../../internal/stremio/pack_tracks.go) | Håndterer spor i udgivelsespakker | `tracks` |
| [persist_queue.go](../../../internal/stremio/persist_queue.go) | Sætter skrivninger i kø til varig lagring | `defaultPersistQueueOptions` |
| [play.go](../../../internal/stremio/play.go) | Åbner og serverer klargjorte filer med adgangskontrol | `play` |
| [playback.go](../../../internal/stremio/playback.go) | Definerer afspilningstilstand og sessionsstyring | `matches` |
| [playback_admit.go](../../../internal/stremio/playback_admit.go) | Afgør om en afspilning må starte | `admit` |
| [playback_backend.go](../../../internal/stremio/playback_backend.go) | Definerer lagring af afspilningsdata | `newPlaybackPersistQueue` |
| [playback_clear.go](../../../internal/stremio/playback_clear.go) | Rydder afspilningshistorik | `clearSharedHistory` |
| [playback_describe.go](../../../internal/stremio/playback_describe.go) | Danner læsbare afspilningsoplysninger | `playbackKey` |
| [playback_history.go](../../../internal/stremio/playback_history.go) | Samler sessioner til afspilningshistorik | `sameShow` |
| [playback_http.go](../../../internal/stremio/playback_http.go) | Håndterer HTTP under afspilning | `WriteHeader` |
| [playback_limits.go](../../../internal/stremio/playback_limits.go) | Håndhæver grænser for afspilning | `allowsLocked` |
| [playback_live.go](../../../internal/stremio/playback_live.go) | Samler aktive sessioner og beregner bitrate | `moreActiveLiveSession` |
| [playback_load.go](../../../internal/stremio/playback_load.go) | Indlæser og låser afspilningshistorik | `readHistorySessions` |
| [playback_message.go](../../../internal/stremio/playback_message.go) | Forklarer afvisninger ved afspilningsgrænser | `streamLimitMessage` |
| [playback_progress.go](../../../internal/stremio/playback_progress.go) | Følger afspilningens fremdrift | `notePosition` |
| [playback_retire.go](../../../internal/stremio/playback_retire.go) | Udløber sessioner og opdaterer seernavne | `expireLocked` |
| [playback_session.go](../../../internal/stremio/playback_session.go) | Finder sessioner og udfylder manglende data | `session` |
| [playback_shield.go](../../../internal/stremio/playback_shield.go) | Tæller samtidige streams og signalerer ledighed | `ValidMaxConcurrentStreams` |
| [playback_terminate.go](../../../internal/stremio/playback_terminate.go) | Afbryder en afspilning | `registerCancelLocked` |
| [playback_transfer.go](../../../internal/stremio/playback_transfer.go) | Registrerer første byte og filstørrelse og afslutter erstattede sessioner | `noteTTFB` |
| [playback_write.go](../../../internal/stremio/playback_write.go) | Gemmer historik og følger op på ubekræftede skrivninger | `queueHistoryLocked` |
| [plexshare.go](../../../internal/stremio/plexshare.go) | Konfigurerer deling gennem Plex | `newPlexShare` |
| [plexshare_catalog.go](../../../internal/stremio/plexshare_catalog.go) | Lister delt Plex-indhold | `Sections` |
| [plexshare_lookup.go](../../../internal/stremio/plexshare_lookup.go) | Finder en titel i delte Plex-biblioteker | `Find` |
| [plexshare_media.go](../../../internal/stremio/plexshare_media.go) | Fortolker medier fra delte Plex-biblioteker | `Playable` |
| [plexshare_streams.go](../../../internal/stremio/plexshare_streams.go) | Bygger streams fra delt Plex-indhold | `shareStreams` |
| [portal.go](../../../internal/stremio/portal.go) | Håndterer seerens portal | `Script` |
| [portal_continue.go](../../../internal/stremio/portal_continue.go) | Viser fortsat afspilning i portalen | `portalContinueItems` |
| [portal_history.go](../../../internal/stremio/portal_history.go) | Viser seerhistorik i portalen | `portalHistoryView` |
| [portal_request.go](../../../internal/stremio/portal_request.go) | Modtager ønsker fra portalen | `deviceHint` |
| [portal_support.go](../../../internal/stremio/portal_support.go) | Modtager supporthenvendelser fra portalen | `portalSessionID` |
| [portal_template.go](../../../internal/stremio/portal_template.go) | Definerer portalens HTML | `portalPage` |
| [portal_watchlist.go](../../../internal/stremio/portal_watchlist.go) | Viser huskelisten i portalen | `portalWatchlist` |
| [portal_week.go](../../../internal/stremio/portal_week.go) | Viser ugens indhold i portalen | `portalWeekSummary` |
| [premeasure.go](../../../internal/stremio/premeasure.go) | Definerer forhåndsmåling af streams | `init` |
| [premeasure_attempts.go](../../../internal/stremio/premeasure_attempts.go) | Tæller måleforsøg | `premeasurePass` |
| [premeasure_budget.go](../../../internal/stremio/premeasure_budget.go) | Reserverer nattens grabs og udforskning på tværs af genstarter | `reserveNight` |
| [premeasure_checked.go](../../../internal/stremio/premeasure_checked.go) | Genbruger tidligere kontroller | `premeasureShortcut` |
| [premeasure_coverage.go](../../../internal/stremio/premeasure_coverage.go) | Opgør hvilke titler der er målt | `coveredPack` |
| [premeasure_demand.go](../../../internal/stremio/premeasure_demand.go) | Prioriterer nyligt efterspurgte titler og samordner samtidige målinger | `prioritizeDemand` |
| [premeasure_explore.go](../../../internal/stremio/premeasure_explore.go) | Vælger én udgave uden danske spor i metadata ud fra tidligere målinger | `exploreRank` |
| [premeasure_failures.go](../../../internal/stremio/premeasure_failures.go) | Husker udgaver, der fejlede tidligere nætter | `noteNightError` |
| [premeasure_files.go](../../../internal/stremio/premeasure_files.go) | Håndterer filer til forhåndsmåling | `saveCovered` |
| [premeasure_first_seen.go](../../../internal/stremio/premeasure_first_seen.go) | Registrerer første visning af lister og dansk tilgængelighed | `noteList` |
| [premeasure_library.go](../../../internal/stremio/premeasure_library.go) | Udvælger bibliotekstitler til måling | `libraryHasDanishSpeech` |
| [premeasure_main.go](../../../internal/stremio/premeasure_main.go) | Måler den primære kandidat | `premeasureOneMain` |
| [premeasure_measurements.go](../../../internal/stremio/premeasure_measurements.go) | Håndterer resultater af forhåndsmålinger | `startMeasureSet` |
| [premeasure_one.go](../../../internal/stremio/premeasure_one.go) | Udfører forhåndsmåling af én titel | `premeasureOne` |
| [premeasure_pass.go](../../../internal/stremio/premeasure_pass.go) | Gennemløber en målerunde | `premeasurePriorityPhase` |
| [premeasure_personal.go](../../../internal/stremio/premeasure_personal.go) | Finder næste episode ud fra igangværende afspilninger | `premeasureContinueWatching` |
| [premeasure_prepare.go](../../../internal/stremio/premeasure_prepare.go) | Klargør kandidat før måling | `premeasurePrepare` |
| [premeasure_queue.go](../../../internal/stremio/premeasure_queue.go) | Giver titler i samme fase et første forsøg før genforsøg | `premeasureRun` |
| [premeasure_rank.go](../../../internal/stremio/premeasure_rank.go) | Rangerer tegn på dansk tale før klargøring | `premeasureTier` |
| [premeasure_ready.go](../../../internal/stremio/premeasure_ready.go) | Genkender allerede klargjorte valg | `premeasureSearch` |
| [premeasure_report.go](../../../internal/stremio/premeasure_report.go) | Rapporterer målekørslens udfald | `coveredOutcome` |
| [premeasure_reserve.go](../../../internal/stremio/premeasure_reserve.go) | Reserverer kapacitet til måling | `reserved` |
| [premeasure_retry.go](../../../internal/stremio/premeasure_retry.go) | Vælger hvornår en måling skal gentages | `RetryPremeasure` |
| [premeasure_rows.go](../../../internal/stremio/premeasure_rows.go) | Udvælger katalogrækker til måling | `premeasureRows` |
| [premeasure_run.go](../../../internal/stremio/premeasure_run.go) | Udfører en målerunde med pauser og begrænset samtidighed | `premeasureRound` |
| [premeasure_schedule.go](../../../internal/stremio/premeasure_schedule.go) | Planlægger kommende målekørsler | `NextPremeasureSchedule` |
| [premeasure_selection.go](../../../internal/stremio/premeasure_selection.go) | Vælger udgave og tilgængelig kopi ud fra skøn, cache og reserver | `isPackEntry` |
| [premeasure_settings.go](../../../internal/stremio/premeasure_settings.go) | Fortolker indstillinger til forhåndsmåling | `loadPremeasureSettings` |
| [premeasure_store.go](../../../internal/stremio/premeasure_store.go) | Gemmer tilstand for forhåndsmåling | `effectiveEpisode` |
| [premeasure_summary.go](../../../internal/stremio/premeasure_summary.go) | Opsummerer målingernes status | `summarizePremeasureRun` |
| [premeasure_timer.go](../../../internal/stremio/premeasure_timer.go) | Styrer tidsudløsning af målinger | `Now` |
| [premeasure_tonight.go](../../../internal/stremio/premeasure_tonight.go) | Sætter aftenens målinger i kø | `PremeasureTonight` |
| [prepare_health.go](../../../internal/stremio/prepare_health.go) | Undgår klargøring af døde kilder og oversætter fejl | `prepareUnlessDead` |
| [prepared.go](../../../internal/stremio/prepared.go) | Validerer stier til klargjorte streams | `preparedPath` |
| [presentation.go](../../../internal/stremio/presentation.go) | Formaterer kvalitet, sprog og udgivelsesnavne | `displayQuality` |
| [preview_streams.go](../../../internal/stremio/preview_streams.go) | Viser forhåndsvisning af streamvalg | `previewDelay` |
| [prewarm.go](../../../internal/stremio/prewarm.go) | Forbereder lister inden for et dagsbudget | `take` |
| [profiles.go](../../../internal/stremio/profiles.go) | Indlæser og validerer profiler og opretter deres behandlere | `loadProfileConfigs` |
| [quality_audio.go](../../../internal/stremio/quality_audio.go) | Vurderer lydkvalitet | `audioRankFromValue` |
| [quality_compare.go](../../../internal/stremio/quality_compare.go) | Sammenligner udgivelser efter kvalitet | `resolutionRank` |
| [quality_description.go](../../../internal/stremio/quality_description.go) | Beskriver kvalitetsniveau | `releaseStream` |
| [quality_facts.go](../../../internal/stremio/quality_facts.go) | Udleder tekniske fakta til kvalitetsvalg | `qualityFromFacts` |
| [quality_source.go](../../../internal/stremio/quality_source.go) | Rangerer kildetyper | `titleSourceRank` |
| [raw_search_cache.go](../../../internal/stremio/raw_search_cache.go) | Genbruger rå søgeresultater | `cloneStreamEntries` |
| [readiness.go](../../../internal/stremio/readiness.go) | Forklarer dækning, valg og forbrug for profilen | `ExplainReadiness` |
| [ready_candidates.go](../../../internal/stremio/ready_candidates.go) | Finder klargjorte kandidater | `serveReadyCatalog` |
| [ready_choices.go](../../../internal/stremio/ready_choices.go) | Danner valg fra klargjorte streams | `persistReadyChoice` |
| [ready_for_you.go](../../../internal/stremio/ready_for_you.go) | Bygger det personlige katalog med klare titler | `readyForYouManifestRows` |
| [release_bans.go](../../../internal/stremio/release_bans.go) | Blokerer udgivelser fra streaming | `ReleaseBans` |
| [release_cache.go](../../../internal/stremio/release_cache.go) | Mellemlagrer fundne udgivelser | `invalidateRelease` |
| [release_failures.go](../../../internal/stremio/release_failures.go) | Registrerer mislykkede udgivelser | `MarkReleaseFailedFor` |
| [release_health_backend.go](../../../internal/stremio/release_health_backend.go) | Kobler udgivelsers helbred til lageret | `newHealthPersistQueue` |
| [release_key.go](../../../internal/stremio/release_key.go) | Danner nøgler til genkendelse af udgivelser | `normalizeReleaseTitle` |
| [release_language.go](../../../internal/stremio/release_language.go) | Læser sprog i navne og sætter fremmed tale, 3D og biografkopier bagest | `foreignDub` |
| [reliability.go](../../../internal/stremio/reliability.go) | Indlæser udgivergruppers pålidelighed | `loadReliabilityRanks` |
| [request.go](../../../internal/stremio/request.go) | Viser og indsender ønsker om film og sæsoner | `requestPage` |
| [request_log.go](../../../internal/stremio/request_log.go) | Logger profilkald med svarstatus og overførsel | `WriteHeader` |
| [selection_comparison.go](../../../internal/stremio/selection_comparison.go) | Sammenligner den tidligere og den nye rangering inden for udforskningens kvote | `compareChoices` |
| [selection_log.go](../../../internal/stremio/selection_log.go) | Gemmer profilens valg, begrundelser og fravalg | `recordSelection` |
| [selection_summary.go](../../../internal/stremio/selection_summary.go) | Opsummerer forbrug, træfsikkerhed og dækning | `selectionSummary` |
| [server_environment.go](../../../internal/stremio/server_environment.go) | Læser miljø, datasti og offentlig URL | `getenv` |
| [server_options.go](../../../internal/stremio/server_options.go) | Definerer serverens valgmuligheder | `Enabled` |
| [server_playback.go](../../../internal/stremio/server_playback.go) | Kobler afspilning til serveren | `Playback` |
| [server_start.go](../../../internal/stremio/server_start.go) | Samler og opretter streamingserveren | `NewServer` |
| [server_viewers.go](../../../internal/stremio/server_viewers.go) | Kobler seeradministration til serveren | `Viewers` |
| [sharing.go](../../../internal/stremio/sharing.go) | Definerer delingsadvarsler og kø til lagring | `newSharingPersistQueue` |
| [sharing_observation.go](../../../internal/stremio/sharing_observation.go) | Vurderer tegn på kontodeling | `sharingSessionActive` |
| [sharing_store.go](../../../internal/stremio/sharing_store.go) | Gemmer advarsler om kontodeling | `SharingAlerts` |
| [snapshot.go](../../../internal/stremio/snapshot.go) | Indlæser katalogets øjebliksbillede og slår titler op | `Genres` |
| [snapshot_live.go](../../../internal/stremio/snapshot_live.go) | Opdaterer aktive katalogdata | `currentSnapshot` |
| [source_probe.go](../../../internal/stremio/source_probe.go) | Afprøver streamkilder | `sampleSource` |
| [sources.go](../../../internal/stremio/sources.go) | Viser udbydernes status og seneste rapport | `providerStatus` |
| [sportsdb.go](../../../internal/stremio/sportsdb.go) | Henter sportsdata fra TheSportsDB | `wait` |
| [statefile.go](../../../internal/stremio/statefile.go) | Skriver tilstandsfiler i rækkefølge og gentager efter fejl | `schedule` |
| [stream_cache.go](../../../internal/stremio/stream_cache.go) | Genbruger streamlister og samordner klargøring ved åbning | `startStreamLoad` |
| [stream_forecast.go](../../../internal/stremio/stream_forecast.go) | Skønner dansk tale, læsbarhed og billedkompatibilitet for en udgave | `streamFeatures` |
| [stream_learning.go](../../../internal/stremio/stream_learning.go) | Lærer af tidligere målte spor og tilpasser kvoten for udforskning | `trainStreams` |
| [support.go](../../../internal/stremio/support.go) | Håndterer seerens fejlmeldinger | `supportLanguageCategory` |
| [support_heal.go](../../../internal/stremio/support_heal.go) | Forsøger at rette indmeldte problemer og registrerer handlinger | `healSupportReport` |
| [teen.go](../../../internal/stremio/teen.go) | Filtrerer titler i ungdomsprofiler | `ServeHTTP` |
| [title_pages.go](../../../internal/stremio/title_pages.go) | Mellemlagrer titelsider og sætter opslag i kø | `needsRefresh` |
| [title_store.go](../../../internal/stremio/title_store.go) | Gemmer og gendanner titelsider | `titleSource` |
| [tmdb.go](../../../internal/stremio/tmdb.go) | Kobler til TMDB for streamingmetadata | `Close` |
| [tmdb_artwork.go](../../../internal/stremio/tmdb_artwork.go) | Henter billeder fra TMDB | `Backdrop` |
| [tmdb_danish_episodes.go](../../../internal/stremio/tmdb_danish_episodes.go) | Henter danske episodeoplysninger fra TMDB | `DanishEpisodes` |
| [tmdb_dates.go](../../../internal/stremio/tmdb_dates.go) | Fortolker datoer fra TMDB | `searchName` |
| [tmdb_find.go](../../../internal/stremio/tmdb_find.go) | Finder TMDB-poster via eksterne id'er | `Meta` |
| [tmdb_full_meta.go](../../../internal/stremio/tmdb_full_meta.go) | Samler udvidede metadata fra TMDB | `FullMeta` |
| [tmdb_meta.go](../../../internal/stremio/tmdb_meta.go) | Omsætter TMDB-data til tilføjelsens metadata | `DanishMeta` |
| [tmdb_search.go](../../../internal/stremio/tmdb_search.go) | Søger efter titler hos TMDB | `Search` |
| [tmdb_title.go](../../../internal/stremio/tmdb_title.go) | Finder titeloplysninger hos TMDB | `TMDBMeta` |
| [tv_choices.go](../../../internal/stremio/tv_choices.go) | Udvælger og mærker streamvalg til tv | `tvChoices` |
| [tvdb_episodes.go](../../../internal/stremio/tvdb_episodes.go) | Henter episoder fra TVDB | `Episodes` |
| [ufc.go](../../../internal/stremio/ufc.go) | Definerer UFC-indhold | `id` |
| [ufc_artwork.go](../../../internal/stremio/ufc_artwork.go) | Finder billeder til UFC | `artworkFor` |
| [ufc_catalog.go](../../../internal/stremio/ufc_catalog.go) | Danner UFC-kataloget | `ufcDisplayName` |
| [ufc_events.go](../../../internal/stremio/ufc_events.go) | Henter UFC-begivenheder | `ufcEvents` |
| [usenet.go](../../../internal/stremio/usenet.go) | Definerer Usenet-resultater, valg og klargjort indhold | `releaseFact` |
| [usenet_choices.go](../../../internal/stremio/usenet_choices.go) | Sammensætter Usenet-valg | `capChoicesLocked` |
| [usenet_choices_rules.go](../../../internal/stremio/usenet_choices_rules.go) | Husker valg og rydder klargjorte poster | `rememberChoice` |
| [usenet_completeness.go](../../../internal/stremio/usenet_completeness.go) | Vurderer om søgeresultater er komplette | `noteCompleteness` |
| [usenet_entries.go](../../../internal/stremio/usenet_entries.go) | Omsætter udgivelser til poster med kvalitetsmærker | `releaseTitleFromURL` |
| [usenet_fallback.go](../../../internal/stremio/usenet_fallback.go) | Finder alternative Usenet-kilder | `Error` |
| [usenet_health.go](../../../internal/stremio/usenet_health.go) | Gemmer og indlæser status for Usenet-kilder | `healthKey` |
| [usenet_play.go](../../../internal/stremio/usenet_play.go) | Starter afspilning fra Usenet | `recordPath` |
| [usenet_prepare.go](../../../internal/stremio/usenet_prepare.go) | Klargør Usenet-indhold | `prepare` |
| [usenet_prepare_result.go](../../../internal/stremio/usenet_prepare_result.go) | Fortolker svar fra klargøring | `discardPreparationIntent` |
| [usenet_quality.go](../../../internal/stremio/usenet_quality.go) | Vurderer kvaliteten af Usenet-udgivelser | `values` |
| [usenet_search.go](../../../internal/stremio/usenet_search.go) | Søger efter Usenet-udgivelser | `mediaManagerTransport` |
| [usenet_serve.go](../../../internal/stremio/usenet_serve.go) | Leverer Usenet-streamen til afspilleren | `usenetPlay` |
| [viewer_changes.go](../../../internal/stremio/viewer_changes.go) | Opretter og fjerner seere og styrer delte links | `validViewerName` |
| [viewer_device.go](../../../internal/stremio/viewer_device.go) | Håndterer seerens enhed | `ValidDevice` |
| [viewer_dolby_vision.go](../../../internal/stremio/viewer_dolby_vision.go) | Håndterer seerens Dolby Vision-valg | `ValidDolbyVision` |
| [viewer_language.go](../../../internal/stremio/viewer_language.go) | Håndterer seerens sprogvalg | `ValidLanguage` |
| [viewer_request.go](../../../internal/stremio/viewer_request.go) | Knytter seer og profil til forespørgslen | `ValidViewerProfile` |
| [viewer_rotate.go](../../../internal/stremio/viewer_rotate.go) | Udskifter seerens adgangstoken | `rotate` |
| [viewer_state.go](../../../internal/stremio/viewer_state.go) | Vedligeholder seerens tilstand | `list` |
| [viewers.go](../../../internal/stremio/viewers.go) | Definerer seerens data og lagerkontrakt | `expired` |
| [viewers_http.go](../../../internal/stremio/viewers_http.go) | Modtager HTTP-kald om seere | `WriteHeader` |
| [watchlist.go](../../../internal/stremio/watchlist.go) | Vedligeholder seerens huskeliste | `watchlistVisibleItems` |
| [wrestling.go](../../../internal/stremio/wrestling.go) | Definerer wrestlingindhold | `wrestlingEventKey` |
| [wrestling_cache.go](../../../internal/stremio/wrestling_cache.go) | Mellemlagrer wrestlingdata | `wrestlingMetas` |
| [wrestling_events.go](../../../internal/stremio/wrestling_events.go) | Finder wrestlingbegivenheder | `wrestlingEvents` |
| [wrestling_wiki.go](../../../internal/stremio/wrestling_wiki.go) | Henter oplysninger om wrestling fra wiki | `eventID` |

| [silo_auth.go](../../../internal/stremio/silo_auth.go) | Håndterer Silo-login, tokens og kontoprofiler | `newSiloServer` |
| [silo_browse.go](../../../internal/stremio/silo_browse.go) | Besvarer Silo-biblioteker, forsider og katalogforespørgsler | `siloBrowseRoutes` |
| [silo_browse_cards.go](../../../internal/stremio/silo_browse_cards.go) | Danner Silo-kort for film, serier og episoder | `siloCardForItem` |
| [silo_compat.go](../../../internal/stremio/silo_compat.go) | Svarer på Silo-kompatibilitetsendepunkter og systemoplysninger | `handleSystemInfo` |
| [silo_item.go](../../../internal/stremio/silo_item.go) | Viser Silo-titelkort, versioner og detaljer | `handleCatalogItem` |
| [silo_ondemand.go](../../../internal/stremio/silo_ondemand.go) | Finder og omdanner on-demand-udgivelser til Silo-versioner | `siloUsenetVersions` |
| [silo_plan.go](../../../internal/stremio/silo_plan.go) | Bygger Silo-afspilningsplanen og vælger medietype og spor | `siloPlanMimeType` |
| [silo_playback.go](../../../internal/stremio/silo_playback.go) | Starter Silo-afspilning og klargør Usenet-udgivelser | `handlePlaybackStart` |
| [silo_playback_session.go](../../../internal/stremio/silo_playback_session.go) | Følger Silo-afspilningens fremdrift og stop | `handlePlaybackProgress` |
| [silo_probe.go](../../../internal/stremio/silo_probe.go) | Måler og registrerer filer til Silo-afspilning | `probeFile` |
| [silo_probe_format.go](../../../internal/stremio/silo_probe_format.go) | Normaliserer Silo-codecs, opløsninger og mediefiler | `normalizeSiloContainer` |
| [silo_seasons.go](../../../internal/stremio/silo_seasons.go) | Viser Silo-sæsoner og episoder | `handleSeriesSeasons` |
| [silo_state.go](../../../internal/stremio/silo_state.go) | Gemmer Silo-fremdrift, favoritter og huskeliste | `newSiloState` |
| [silo_state_routes.go](../../../internal/stremio/silo_state_routes.go) | Håndterer Silo-ruter for fremdrift og lister | `siloStateRoutes` |
| [silo_util.go](../../../internal/stremio/silo_util.go) | Danner Silo-id'er og læser JSON-svar | `siloViewerKey` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [addon_contract_test.go](../../../internal/stremio/addon_contract_test.go) | Test af tilføjelsens kontrakt | `TestManifestContractMainProfile` |
| [addon_test.go](../../../internal/stremio/addon_test.go) | Test · Definerer tilføjelsens tilstand og mellemlagre | `TestTokenGatesEveryRoute` |
| [art_test.go](../../../internal/stremio/art_test.go) | Test · Indlæser og anvender billedmanifest | `TestCollectionArtReplacesTileAndAddsLogo` |
| [assets_test.go](../../../internal/stremio/assets_test.go) | Test · Serverer logoer og mærker | `TestAssetsArePublicAndBadgeImagesExist` |
| [benchmarks_test.go](../../../internal/stremio/benchmarks_test.go) | Test af ydelse ved typiske kald | `BenchmarkSnapshotCatalogPage` |
| [born_after_unge_test.go](../../../internal/stremio/born_after_unge_test.go) | Test · Intet for unge er tilbage efter et skift til Børn | `TestMovedFromUngeToBornNothingOfUngeIsLeft` |
| [boxing_test.go](../../../internal/stremio/boxing_test.go) | Test · Beskriver boksekampe og kampdage | `TestBoxingRowMetaAndStreamSearch` |
| [cards_test.go](../../../internal/stremio/cards_test.go) | Test · Sammensætter titelkort til visning | `TestRecommendedPrefersDanishOverHigherResolution` |
| [catalog_deadline_test.go](../../../internal/stremio/catalog_deadline_test.go) | Test af svartidsfrist for katalog | `TestCatalogRowTimesOutWithoutBlocking` |
| [catalog_empty_rows_test.go](../../../internal/stremio/catalog_empty_rows_test.go) | Test af tomme katalogrækker | `TestSnapshotManifestHidesRowsWithoutTitlesUntilTheyReturn` |
| [catalog_lint_test.go](../../../internal/stremio/catalog_lint_test.go) | Test · Kontrollerer kvaliteten af katalogrækker | `TestCatalogLintFlagsRowsOverlappingMoreThanSixtyPercent` |
| [catalog_owner_test.go](../../../internal/stremio/catalog_owner_test.go) | Test · Leverer katalogvisninger til ejeren | `TestOwnerBuildRespectsBothLocksAndAudit` |
| [catalog_refresh_test.go](../../../internal/stremio/catalog_refresh_test.go) | Test · Opdaterer katalogindhold | `TestDefaultCatalogConfigIsInstalledOnlyWhenMissing` |
| [catalog_row_health_test.go](../../../internal/stremio/catalog_row_health_test.go) | Test · Vurderer den enkelte rækkes tilstand | `TestManifestSurvivesFailingRowAndAllRowsFailing` |
| [catalog_studio_test.go](../../../internal/stremio/catalog_studio_test.go) | Test · Validerer og redigerer katalogopsætning | `TestLintCatalogConfigFindsErrorsAndWarnings` |
| [catalog_wake_test.go](../../../internal/stremio/catalog_wake_test.go) | Test · Bygger katalogerne straks, når nøglen til TMDB gemmes | `TestCatalogsAreBuiltAtOnceWhenTheTMDBKeyIsSaved` |
| [catalogs_test.go](../../../internal/stremio/catalogs_test.go) | Test · Definerer biblioteker, rækker og filtre | `TestCatalogFiltersUseLibraryMetadata` |
| [cinemeta_test.go](../../../internal/stremio/cinemeta_test.go) | Test · Henter metadata gennem Cinemeta | `TestCinemetaSendsUserAgent` |
| [collection_editor_test.go](../../../internal/stremio/collection_editor_test.go) | Test · Håndterer redigering af samlinger | `TestCollectionEditorSavesChecksAndRemovesArt` |
| [collections_test.go](../../../internal/stremio/collections_test.go) | Test · Danner kataloger ud fra samlinger | `TestNuvioCollectionHasOneTilePerLibrary` |
| [concurrency_smoke_test.go](../../../internal/stremio/concurrency_smoke_test.go) | Test af samtidige kald til tilføjelsen | `TestAddonConcurrentSmoke` |
| [episode_range_test.go](../../../internal/stremio/episode_range_test.go) | Test · Genkender filer med flere afsnit ud fra navnet | `TestSeveralEpisodes` |
| [episodes_test.go](../../../internal/stremio/episodes_test.go) | Test · Samler episodernes data | `TestEpisodeRowsListNewAndUpcomingEpisodes` |
| [family_popular_test.go](../../../internal/stremio/family_popular_test.go) | Test · Definerer familiens populære titler | `TestBuiltinFamilyPopularRowIsAvailableInKatalogstudie` |
| [genres_test.go](../../../internal/stremio/genres_test.go) | Test · Normaliserer genrer til visning | `TestManifestListsEachLibraryAsItsOwnTypeWithDanishGenres` |
| [guest_pass_test.go](../../../internal/stremio/guest_pass_test.go) | Test af gæsteadgang | `TestGuestPassStopsWorkingAtItsEnd` |
| [helpers_test.go](../../../internal/stremio/helpers_test.go) | Hjælpere til Stremio-test | `routes` |
| [history_test.go](../../../internal/stremio/history_test.go) | Test · Indlæser seerhistorik og gemte pakker | `TestWatchHistoryPersistsAndMovesLatestToFront` |
| [http_cache_test.go](../../../internal/stremio/http_cache_test.go) | Test · Styrer HTTP-mellemlagring | `TestManifestAndCatalogUseETagAndConditionalRequests` |
| [kids_test.go](../../../internal/stremio/kids_test.go) | Test af børneadgang | `TestKidsManifestHasItsOwnIDAndOnlyKidsCatalogs` |
| [lanes_test.go](../../../internal/stremio/lanes_test.go) | Test · Kontrollerer om baggrundsarbejde er sat på pause | `TestPausedPremeasureLaneSkipsItsRunAndResumeWaitsForTheSchedule` |
| [library_cache_test.go](../../../internal/stremio/library_cache_test.go) | Test af bibliotekets mellemlager | `TestStaleLibraryIsAnsweredWhileItRefreshes` |
| [live_rows_test.go](../../../internal/stremio/live_rows_test.go) | Test · Bygger dynamiske rækker fra målte udgivelser | `TestReadyNowCatalogListsLibraryAndPreparedTitlesWithGenreAndKidsGuard` |
| [live_settings_test.go](../../../internal/stremio/live_settings_test.go) | Test · Validerer indstillinger og anvender dem under drift | `TestLiveSettingsApplyAtOnceAndFallBackToEnv` |
| [load_test.go](../../../internal/stremio/load_test.go) | Test af belastning af tilføjelsen | `TestLoadAddonConcurrentViewers` |
| [logging_test.go](../../../internal/stremio/logging_test.go) | Test · Logger hændelser fra tilføjelsen | `TestLogfRedactsTokensAndAPIKeysAndMarksFailures` |
| [measure_test.go](../../../internal/stremio/measure_test.go) | Test · Måler udgivelsens afspilningsegenskaber | `TestMeasuredTracksDecideDanishSpeech` |
| [measurement_insights_test.go](../../../internal/stremio/measurement_insights_test.go) | Test · Sammenfatter erfaringer fra målinger | `TestLoadExploreGroupsNeedsTwoMeasurementsAndHalfDanishAudio` |
| [measurement_policy_test.go](../../../internal/stremio/measurement_policy_test.go) | Test · Afprøver sprogvalg, budget og én klargøring ved listeåbning | `TestExploreAfterOneDisprovedHint` |
| [meta_danish_test.go](../../../internal/stremio/meta_danish_test.go) | Test · Vælger danske metadata | `TestApplyDanishMetaDanishTitleAndMissingOverviewFallback` |
| [meta_test.go](../../../internal/stremio/meta_test.go) | Test · Koordinerer opslag og mellemlagring af metadata | `TestSeriesMetaAddsEpisodesOnlyTVDBHas` |
| [min_side_ratelimit_test.go](../../../internal/stremio/min_side_ratelimit_test.go) | Test · Begrænser forespørgsler til Min side | `TestMinSideLimiterAllowsUpToLimit` |
| [movie_streams_test.go](../../../internal/stremio/movie_streams_test.go) | Test af filmstreams | `TestMoviePreviewSharesOneSearchAndKeepsAlternatives` |
| [nuvio_bridge_test.go](../../../internal/stremio/nuvio_bridge_test.go) | Test · Udveksler status og synkroniseringsordrer med Nuvio | `TestNuvioBridgeWritesOneRequestAndReadsTheResult` |
| [official_streams_test.go](../../../internal/stremio/official_streams_test.go) | Test · Finder officielle streamlinks | `TestOfficialEpisodeSourceRespectsEpisodeAndProfile` |
| [pacing_budget_test.go](../../../internal/stremio/pacing_budget_test.go) | Test af budget for forespørgsler | `TestTakeGrabRespectsViewerReserveWithoutConsumingOnRefusal` |
| [pack_health_test.go](../../../internal/stremio/pack_health_test.go) | Test af pakkens helbred | `TestBrokenPackFileStaysOutOfReadyLists` |
| [pack_preview_test.go](../../../internal/stremio/pack_preview_test.go) | Test af forhåndsvisning af pakker | `TestPackPreviewDuringSearch` |
| [pack_tracks_test.go](../../../internal/stremio/pack_tracks_test.go) | Test · Håndterer spor i udgivelsespakker | `TestPackLanguagesStayWithMeasuredEpisode` |
| [persist_queue_test.go](../../../internal/stremio/persist_queue_test.go) | Test · Sætter skrivninger i kø til varig lagring | `TestPersistenceRetriesInMutationOrder` |
| [personal_address_test.go](../../../internal/stremio/personal_address_test.go) | Test · En personlig adresse giver aldrig den fælles | `TestPersonalAddressNeverTurnsIntoTheSharedOne` |
| [playback_admission_test.go](../../../internal/stremio/playback_admission_test.go) | Test af adgang til afspilning | `TestConcurrentPlaybackAdmission` |
| [playback_backend_test.go](../../../internal/stremio/playback_backend_test.go) | Test · Definerer lagring af afspilningsdata | `TestPlaybackTrackerBackendImportsLegacyAndPersistsAsync` |
| [playback_disconnect_test.go](../../../internal/stremio/playback_disconnect_test.go) | Test · Fjerner en stoppet afspiller fra livevisningen | `TestStoppedPlayerLeavesTheLiveView` |
| [playback_merge_test.go](../../../internal/stremio/playback_merge_test.go) | Test af samling af afspilningssessioner | `TestSnapshotMergesSameWatchLiveSessions` |
| [playback_progress_test.go](../../../internal/stremio/playback_progress_test.go) | Test · Følger afspilningens fremdrift | `TestTailProbeDoesNotFinishAnEpisode` |
| [playback_safety_test.go](../../../internal/stremio/playback_safety_test.go) | Test af sikkerhed ved afspilning | `TestConcurrentLimitDecisionTable` |
| [playback_shield_test.go](../../../internal/stremio/playback_shield_test.go) | Test · Tæller samtidige streams og signalerer ledighed | `TestPlaybackShieldPausesBackgroundWorkUntilLiveEnds` |
| [playback_test.go](../../../internal/stremio/playback_test.go) | Test · Definerer afspilningstilstand og sessionsstyring | `TestPlaybackDashboardFollowsAViewersStream` |
| [plexshare_test.go](../../../internal/stremio/plexshare_test.go) | Test · Konfigurerer deling gennem Plex | `TestShareManifestAddsCatalogsWithLibraryPicker` |
| [portal_a11y_test.go](../../../internal/stremio/portal_a11y_test.go) | Test af portalens tilgængelighed | `TestPortalA11yFixturesMatchTemplate` |
| [portal_contract_test.go](../../../internal/stremio/portal_contract_test.go) | Test af portalens kontrakt | `TestPortalMinSideShowsPersonsOwnPage` |
| [portal_mutating_routes_test.go](../../../internal/stremio/portal_mutating_routes_test.go) | Test af portalruter der ændrer data | `TestPortalMutatingRoutesRejectMissingOrWrongCSRF` |
| [portal_streams_test.go](../../../internal/stremio/portal_streams_test.go) | Test af streams fra portalen | `TestPortalStreamsListsOnlyOwnActiveStreams` |
| [portal_test.go](../../../internal/stremio/portal_test.go) | Test · Håndterer seerens portal | `TestPortalShowsOnlyThePersonsOwnPage` |
| [premeasure_explore_choices_test.go](../../../internal/stremio/premeasure_explore_choices_test.go) | Test af valg af nye målekandidater | `TestPremeasureSearchSpacingPreventsConcurrentCollisions` |
| [premeasure_explore_test.go](../../../internal/stremio/premeasure_explore_test.go) | Test · Finder nye mål for måling | `TestExploreRankEqualRanksWithAndWithoutPreferredGroup` |
| [premeasure_failures_test.go](../../../internal/stremio/premeasure_failures_test.go) | Test · Husker udgaver, der fejlede tidligere nætter | `TestNightJobStopsRepeatingFailedUploads` |
| [premeasure_main_test.go](../../../internal/stremio/premeasure_main_test.go) | Test · Måler den primære kandidat | `TestPlaybackKnownExpiresAndBeginRecoversMetadata` |
| [premeasure_memory_test.go](../../../internal/stremio/premeasure_memory_test.go) | Test · Husker dagens budget og fejlede udgivelser efter en genstart | `TestARestartKeepsWhatIsLeftOfTodaysExploring` |
| [premeasure_overflow_test.go](../../../internal/stremio/premeasure_overflow_test.go) | Test af overløb ved forhåndsmåling | `TestPremeasurePackBeyondHistory` |
| [premeasure_personal_test.go](../../../internal/stremio/premeasure_personal_test.go) | Test · Finder næste episode ud fra igangværende afspilninger | `TestPremeasurePersonalTitlesComeBeforeGenericRows` |
| [premeasure_retry_test.go](../../../internal/stremio/premeasure_retry_test.go) | Test · Vælger hvornår en måling skal gentages | `TestRetryPremeasureRefusesWhileNightlyRunIsBusy` |
| [premeasure_schedule_test.go](../../../internal/stremio/premeasure_schedule_test.go) | Test · Planlægger kommende målekørsler | `TestChangingNightTimeMovesNextRunWithoutExtraRun` |
| [premeasure_summary_test.go](../../../internal/stremio/premeasure_summary_test.go) | Test · Opsummerer målingernes status | `TestSummarizePremeasureRun` |
| [premeasure_test.go](../../../internal/stremio/premeasure_test.go) | Test · Definerer forhåndsmåling af streams | `TestPremeasureTriesTheNextPromisingUploadUntilDanish` |
| [premeasure_tonight_test.go](../../../internal/stremio/premeasure_tonight_test.go) | Test · Sætter aftenens målinger i kø | `TestPremeasureTonightQueuesOnlyTonightWatchlistEpisodes` |
| [prepare_health_test.go](../../../internal/stremio/prepare_health_test.go) | Test · Undgår klargøring af døde kilder og oversætter fejl | `TestPrepareHealthAcrossRestart` |
| [prewarm_test.go](../../../internal/stremio/prewarm_test.go) | Test · Forbereder lister inden for et dagsbudget | `TestStreamListPreparesTopCardOnceWhenNothingIsReady` |
| [profiles_test.go](../../../internal/stremio/profiles_test.go) | Test · Indlæser og validerer profiler og opretter deres behandlere | `TestOneServerServesIsolatedProfilesAndExistingURLs` |
| [raw_search_cache_test.go](../../../internal/stremio/raw_search_cache_test.go) | Test · Genbruger rå søgeresultater | `TestRawSearchCacheEntriesExpireOnTime` |
| [readiness_test.go](../../../internal/stremio/readiness_test.go) | Test · Forklarer hvad der er klar til streaming og hvad der mangler | `TestPremeasureSummaryGroupsMissingReasons` |
| [ready_choices_test.go](../../../internal/stremio/ready_choices_test.go) | Test · Danner valg fra klargjorte streams | `TestSavedPackURLSurvivesRestartBeforeFirstPlayAndSeeking` |
| [ready_first_test.go](../../../internal/stremio/ready_first_test.go) | Test af prioritering af klargjorte streams | `TestReadyLibraryKeepsIndexerAlternativesWithoutPreparing` |
| [ready_for_you_test.go](../../../internal/stremio/ready_for_you_test.go) | Test · Bygger det personlige katalog med klare titler | `TestReadyForYouRowHidesWithoutPreparedTitles` |
| [release_bans_test.go](../../../internal/stremio/release_bans_test.go) | Test · Blokerer udgivelser fra streaming | `TestBannedReleaseDisappearsFromEveryIndexerUntilLifted` |
| [release_cache_test.go](../../../internal/stremio/release_cache_test.go) | Test · Mellemlagrer fundne udgivelser | `TestReleaseCacheAcrossEpisodesAndLoads` |
| [release_language_test.go](../../../internal/stremio/release_language_test.go) | Test · Læser sprog i navne og sætter fremmed tale, 3D og biografkopier bagest | `TestForeignAndStereoCopiesComeLast` |
| [reused_choice_test.go](../../../internal/stremio/reused_choice_test.go) | Test · Afspiller og spærrer den rigtige kopi efter en genstart | `TestReusedCopyKeepsPlayingAfterARestart` |
| [reliability_fixes_test.go](../../../internal/stremio/reliability_fixes_test.go) | Test af tidligere fejl i pålidelighed | `TestStartPreparationWaitForRecordRemovalHonorsCanceledContext` |
| [reliability_test.go](../../../internal/stremio/reliability_test.go) | Test · Indlæser udgivergruppers pålidelighed | `TestReliabilityRankForNormalizesGroupAndIgnoresEmpty` |
| [request_log_test.go](../../../internal/stremio/request_log_test.go) | Test · Logger profilkald med svarstatus og overførsel | `TestPlaybackLogsDescribeCompletedAndInterruptedTransfers` |
| [rotate_test.go](../../../internal/stremio/rotate_test.go) | Test af udskiftning af token | `TestRotateGivesANewAddressAndKeepsThePerson` |
| [scaling_hotpath_test.go](../../../internal/stremio/scaling_hotpath_test.go) | Test af skalering af hyppige kald | `TestCountingWriterRestoresSendfileSingleLimitedReader` |
| [sharing_test.go](../../../internal/stremio/sharing_test.go) | Test · Definerer delingsadvarsler og kø til lagring | `TestSharingAlertRecordsOnePersonalLinkFromTwoPublicAddresses` |
| [snapshot_test.go](../../../internal/stremio/snapshot_test.go) | Test · Indlæser katalogets øjebliksbillede og slår titler op | `TestSnapshotCatalogServesMetas` |
| [source_probe_test.go](../../../internal/stremio/source_probe_test.go) | Test · Afprøver streamkilder | `TestSourceSamplesDoNotDelayPlaybackOrRepeatForSeeks` |
| [sports_fixtures_test.go](../../../internal/stremio/sports_fixtures_test.go) | Test af sportsdata | `TestWrestlingParsingFixtures` |
| [statefile_test.go](../../../internal/stremio/statefile_test.go) | Test · Skriver tilstandsfiler i rækkefølge og gentager efter fejl | `TestOrderedFileWriterNeverLetsOlderSnapshotWin` |
| [stream_cache_test.go](../../../internal/stremio/stream_cache_test.go) | Test · Genbruger svar med streamvalg | `TestStreamCacheCapacity` |
| [stream_learning_test.go](../../../internal/stremio/stream_learning_test.go) | Test · Kontrollerer skøn, adskilte sprogkilder og optælling | `TestStreamLearningUsesIndependentLabels` |
| [stream_limit_test.go](../../../internal/stremio/stream_limit_test.go) | Test af grænse for samtidige streams | `TestStreamLimitRangeAndGuestPassDefault` |
| [stream_list_contract_test.go](../../../internal/stremio/stream_list_contract_test.go) | Test af streamlistens kontrakt | `TestStreamListsCarryStremioContractFields` |
| [stremio_fixes_test.go](../../../internal/stremio/stremio_fixes_test.go) | Test af tidligere fejl i tilføjelsen | `TestReadyFirstSavedPackCardFallsBackToSearchList` |
| [support_heal_test.go](../../../internal/stremio/support_heal_test.go) | Test · Forsøger at rette indmeldte problemer og registrerer handlinger | `TestLanguageReportMeasuresAndBansReleaseForOnlyThatTitle` |
| [support_test.go](../../../internal/stremio/support_test.go) | Test · Håndterer seerens fejlmeldinger | `TestSupportCategoriesOfferDanishAudioAndPlainLabels` |
| [teen_test.go](../../../internal/stremio/teen_test.go) | Test · Filtrerer titler i ungdomsprofiler | `TestNoTeenURLLeavesOutTheTeenSection` |
| [title_pages_test.go](../../../internal/stremio/title_pages_test.go) | Test · Mellemlagrer titelsider og sætter opslag i kø | `TestTitleRowWarmsOnlyFirstCardsAndSharesFetch` |
| [tmdb_connection_test.go](../../../internal/stremio/tmdb_connection_test.go) | Test af TMDB-forbindelse | `TestStreamLookupUsesCurrentWebsiteTMDBConnection` |
| [tmdb_meta_test.go](../../../internal/stremio/tmdb_meta_test.go) | Test · Omsætter TMDB-data til tilføjelsens metadata | `TestDanishMetaChoosesDanishTitleAndKeepsNordicOriginals` |
| [tmdb_search_test.go](../../../internal/stremio/tmdb_search_test.go) | Test · Søger efter titler hos TMDB | `TestTMDBSearchRowsFindTMDBOnlyTitles` |
| [tmdb_test.go](../../../internal/stremio/tmdb_test.go) | Test · Kobler til TMDB for streamingmetadata | `TestTMDBResolverFindsMovieAndSeriesAndCaches` |
| [token_test.go](../../../internal/stremio/token_test.go) | Test af adgangstoken | `TestEnabledAddonCreatesAndKeepsItsToken` |
| [tv_choices_test.go](../../../internal/stremio/tv_choices_test.go) | Test · Udvælger og mærker streamvalg til tv | `TestTVChoices` |
| [tv_fallback_test.go](../../../internal/stremio/tv_fallback_test.go) | Test af reservevalg til tv | `TestTVFallbackListOrder` |
| [ufc_test.go](../../../internal/stremio/ufc_test.go) | Test · Definerer UFC-indhold | `TestParseUFCEvents` |
| [usenet_fallback_test.go](../../../internal/stremio/usenet_fallback_test.go) | Test · Finder alternative Usenet-kilder | `TestFallbackRequiresExactEpisodeYearAndAudio` |
| [usenet_health_test.go](../../../internal/stremio/usenet_health_test.go) | Test · Gemmer og indlæser status for Usenet-kilder | `TestUsenetHealthMissingArticlesHiddenAndSkippedInFallback` |
| [usenet_parse_fuzz_test.go](../../../internal/stremio/usenet_parse_fuzz_test.go) | Test af tilfældige input til Usenet-fortolkning | `FuzzUsenetReleaseNamePresentation` |
| [usenet_presentation_test.go](../../../internal/stremio/usenet_presentation_test.go) | Test af visning af Usenet-resultater | `TestStreamCardPresentation` |
| [usenet_test.go](../../../internal/stremio/usenet_test.go) | Test · Definerer Usenet-resultater, valg og klargjort indhold | `TestUsenetMediaInfoPresentation` |
| [ux_fallback_test.go](../../../internal/stremio/ux_fallback_test.go) | Test af brugerens reservevisning | `TestDeadReleaseFallsBackToNextShownRelease` |
| [viewer_device_test.go](../../../internal/stremio/viewer_device_test.go) | Test · Håndterer seerens enhed | `TestViewerDevicePersistsWithoutChangingAddressOrDolbyVision` |
| [viewer_dolby_vision_test.go](../../../internal/stremio/viewer_dolby_vision_test.go) | Test · Håndterer seerens Dolby Vision-valg | `TestDolbyVisionChoicePerViewer` |
| [viewer_language_test.go](../../../internal/stremio/viewer_language_test.go) | Test · Håndterer seerens sprogvalg | `TestViewerPreferencesDefaultAndPersistPerPerson` |
| [viewer_links_test.go](../../../internal/stremio/viewer_links_test.go) | Test af seerlinks | `TestViewerNewAddressInvalidatesOldOneAtOnce` |
| [viewers_backend_test.go](../../../internal/stremio/viewers_backend_test.go) | Test af seerlagerets kontrakt | `TestViewerBackendImportsLegacyJSONAndPreservesExactTokens` |
| [viewers_test.go](../../../internal/stremio/viewers_test.go) | Test · Definerer seerens data og lagerkontrakt | `TestViewerTokenOpensItsProfileUnderItsOwnName` |
| [watchlist_test.go](../../../internal/stremio/watchlist_test.go) | Test · Vedligeholder seerens huskeliste | `TestMinListeSearchesOwnCatalogAndBecomesAPersonalRow` |
| [wrestling_test.go](../../../internal/stremio/wrestling_test.go) | Test · Definerer wrestlingindhold | `TestWrestlingRowsAndCollection` |
| [wrestling_wiki_test.go](../../../internal/stremio/wrestling_wiki_test.go) | Test · Henter oplysninger om wrestling fra wiki | `TestWrestlingRowsFromWikipedia` |
| [silo_test.go](../../../internal/stremio/silo_test.go) | Test · Afprøver Silo-login, katalog og afspilning | `TestSiloLoginProfilesRefreshAndCapabilities` |
| [release_failures_auto_test.go](../../../internal/stremio/release_failures_auto_test.go) | Test · Afprøver automatisk udelukkelse efter gentagne klargøringsfejl | `TestAutomaticReleaseFailureNeedsThreeCountableFailuresForSameTitle` |
