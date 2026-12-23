/**
 * Danish owner-facing labels. The API speaks stable English codes; this file is
 * the only place they become words, so a new code shows up here or falls back
 * to a readable form of the code itself — never to a guess.
 */
import type { CatalogLintRow, CatalogLintWarning } from "@/api/client"
import type { Tone } from "@/lib/tone"

export const streamDevices = { "": "Automatisk", "4k": "4K-tv", hd: "HD-tv", mobile: "Mobil" }

const stateLabels: Record<string, string> = {
  monitored: "Overvåges",
  waiting: "Venter",
  searching: "Søger",
  candidate_selected: "Udgivelse valgt",
  submitting: "Sendes til AltMount",
  transport_unknown: "Afsendelse uafklaret",
  queued: "Henter",
  downloading: "Henter",
  streaming_ready: "Klar til streaming",
  import_complete: "Importeret",
  verifying: "Kontrolleres",
  publishing: "Udgives",
  plex_scanning: "Plex scanner",
  plex_confirmed: "I Plex",
  needs_attention: "Kræver handling",
  held: "Afventer",
  blocked: "Blokeret",
  quarantined: "I karantæne",
  cancelled: "Annulleret",
  failed: "Fejlet",
  available: "Tilgængelig",
  not_approved: "Afventer godkendelse",
  pending: "Afventer godkendelse",
  approved_in_seerr: "Godkendt i Seerr",
  declined: "Afvist",
  deleted: "Slettet i Seerr",
}

/**
 * The state an owner sees for a workflow. A season acquired episode by episode
 * is complete once every episode is in Plex, although its season workflow
 * itself stays waiting.
 */
export function workflowDisplayState(workflow: { state: string; covered_by_episodes?: boolean }): string {
  return workflow.state === "waiting" && workflow.covered_by_episodes ? "plex_confirmed" : workflow.state
}

export function stateLabel(state: string | undefined | null): string {
  if (!state) return "Ukendt"
  return stateLabels[state] ?? humanize(state)
}

export function stateTone(state: string | undefined | null): Tone {
  switch (state) {
    case "plex_confirmed":
    case "available":
      return "good"
    case "needs_attention":
    case "blocked":
    case "quarantined":
    case "transport_unknown":
    case "not_approved":
    case "pending":
      return "warn"
    case "failed":
    case "declined":
      return "bad"
    case "searching":
    case "candidate_selected":
    case "submitting":
    case "queued":
    case "downloading":
    case "streaming_ready":
    case "import_complete":
    case "verifying":
    case "publishing":
    case "plex_scanning":
    case "approved_in_seerr":
      return "info"
    default:
      return "neutral"
  }
}

const attentionLabels: Record<string, string> = {
  duplicate_package_no_alternate: "Kun samme pakke fundet – intet alternativ",
  duplicate_package_skip_limit: "Samme pakke dukkede op for mange gange",
  altmount_submission_rejected: "AltMount afviste udgivelsen",
  subtitle_verification_failed: "Sprogkontrollen fejlede",
  altmount_output_unavailable: "AltMount-filen kan ikke læses",
  altmount_mount_unavailable: "AltMount-drevet er ikke tilgængeligt",
  output_inspection_failed: "Filen bestod ikke kontrollen",
  retained_failed_output_limit: "Grænsen for gemte fejlede filer er nået",
  release_retrieval_failed: "NZB kunne ikke hentes",
  release_retrieval_limit: "Grænsen for NZB-hentninger er nået",
  altmount_job_attention: "AltMount-jobbet kræver handling",
  altmount_identity_unresolved: "AltMount-jobbet kan ikke genkendes",
  seerr_snapshot_changed: "Seerr har ændret anmodningen",
  seerr_request_revoked: "Anmodningen blev trukket tilbage i Seerr",
  publication_failed: "Udgivelse til biblioteket fejlede",
  plex_timeout: "Plex fandt ikke filen i tide",
  round_exhausted_waiting_new_identity: "Alle forsøg brugt – venter på en ny udgivelse",
  subtitle_requirements_unverified: "Danske undertekster kunne ikke bekræftes",
  release_movie_year_conflict: "Udgivelsens år passer ikke",
  season_expectation_missing: "Sæsonens afsnit kendes ikke",
  quality_policy_changed: "Kvalitetsprofilen blev ændret",
}

export function attentionLabel(code: string | undefined | null): string {
  if (!code) return ""
  return attentionLabels[code] ?? humanize(code)
}

/** The Danish label when the code is a known attention code, otherwise undefined. */
export function knownAttentionLabel(code: string): string | undefined {
  return attentionLabels[code]
}

const downloadStageLabels: Record<string, string> = {
  queued: "I kø",
  downloading: "Henter",
  paused: "På pause",
  repairing: "Reparerer",
  extracting: "Udpakker",
  processing: "Behandler",
  verifying: "Kontrollerer",
  completed: "Færdig",
  failed: "Fejlet",
}

/** What AltMount is doing with the current download. */
export function downloadStageLabel(stage: string): string {
  return downloadStageLabels[stage.toLowerCase()] ?? humanize(stage)
}

const actionLabels: Record<string, { label: string; help: string }> = {
  search: { label: "Søg nu", help: "Én søgning hos alle indexere, med normal pacing." },
  discover: { label: "Led efter nye udgivelser", help: "Finder nye udgivelser uden at hente noget." },
  open_next_round: { label: "Start ny runde", help: "Prøver den nye udgivelse som opdagelsen fandt." },
  open_round_from_known: { label: "Prøv kendte udgivelser", help: "Starter en runde med den bedste udgivelse, der endnu ikke er prøvet." },
  reconcile_altmount: { label: "Tjek AltMount igen", help: "Læser AltMount-jobbet igen og fortsætter. Henter ikke en ny NZB." },
  reconfirm_plex: { label: "Bekræft i Plex igen", help: "Beder Plex om at finde den præcise fil igen." },
  reject_published_release: { label: "Kassér udgivelsen og søg igen", help: "Fjerner filen fra biblioteket, kasserer udgivelsen og prøver en anden. Brug den, når udgivelsen er ødelagt eller forkert." },
  cancel: { label: "Annullér", help: "Stopper arbejdet. Filer, der allerede ligger i biblioteket, bliver liggende." },
  retry_access_rejected_release: { label: "Prøv afvist udgivelse igen", help: "Prøver den udgivelse, som indexeren afviste med 401/403." },
  recover_altmount_submission: { label: "Afklar afsendelse", help: "Tjekker en afsendelse til AltMount, der ikke fik svar. Den sender ikke filen igen." },
  reverify_retained_output: { label: "Kontrollér gemt fil igen", help: "Kører sprogkontrollen igen på en gemt fil. Henter ikke noget nyt." },
  reinspect_retained_movie: { label: "Undersøg film igen", help: "Undersøger den seneste uklare filmfil én gang til. Henter ikke noget nyt." },
  revive_rejected_archives: { label: "Genoplív afviste arkiver", help: "Giver udgivelser, der blev afvist som arkiver, en ny chance." },
  relocate_links: { label: "Flyt til andet bibliotek", help: "Flytter de udgivne links til en anden biblioteksmappe. Selve filen bliver ikke rørt." },
}

export function actionLabel(action: string): { label: string; help: string } {
  return actionLabels[action] ?? { label: humanize(action), help: "" }
}

const repairReasons: Record<string, string> = {
  corrupted: "Ødelagt fil",
  missing_required_audio: "Mangler dansk tale",
  missing_file: "Fil forsvundet",
  owner_requested: "Ønsket erstattet",
}

export function repairReasonLabel(reason: string): string {
  return repairReasons[reason] ?? humanize(reason)
}

const componentOutcomes: Record<string, string> = {
  success: "OK",
  no_results: "OK",
  rate_limited: "Søgegrænse nået",
  auth_failed: "Login afvist",
  system_failure: "Fejl",
  cancelled: "Afbrudt",
}

const componentKinds: Record<string, string> = {
  newznab: "Indexer",
  oldboys: "Indexer",
  altmount: "Download",
  plex: "Afspiller",
  seerr: "Anmodninger",
  tmdb: "Titeloplysninger",
  mdblist: "Kataloger",
}

/** What a connection is used for, shown beside its name on the status page. */
export function componentKindLabel(kind: string): string {
  return componentKinds[kind] ?? humanize(kind)
}

/** The last answer from a connection or indexer on the status page. */
export function componentOutcomeLabel(outcome: string): string {
  return componentOutcomes[outcome] ?? humanize(outcome)
}

const activityActions: Record<string, string> = {
  "library.repair_opened": "Reparation startet",
  "upgrade.displaced_link_removed": "Gammelt link fjernet efter udskiftning",
  "library.links_relocated": "Links flyttet til andet bibliotek",
  "library.root_updated": "Biblioteksmappe ændret",
  "media.created": "Titel oprettet",
  "media.archived": "Titel arkiveret",
  "media.archived_unpublished": "Titel arkiveret uden filer",
  "media.recycle_planned": "Filer planlagt til papirkurven",
  "media.identity_released_after_recycle": "Titel frigivet efter papirkurven",
  "media.unarchived": "Titel gendannet fra arkivet",
  "notice.disk_low": "Advarsel: Disken er næsten fuld",
  "notice.backup_overdue": "Advarsel: Backup er for gammel",
  "notice.backup_key_missing": "Advarsel: Der bliver ikke taget backup",
  "notice.indexer_failing": "Advarsel: En indexer virker ikke",
  "notice.altmount_unreachable": "Advarsel: AltMount svarer ikke",
  "notice.catalog_refresh_failed": "Advarsel: Katalogopdateringen fejlede",
  "notice.certificate_expiring": "Advarsel: Certifikatet udløber snart",
  "notice.owner_digest": "Daglig oversigt fra Media Manager",
  "media.metadata_refreshed": "Titeloplysninger opdateret",
  "request.intake": "Anmodning modtaget",
  "season.airing_coordinated": "Igangværende sæson planlagt",
  "adoption.discovered": "Filer fundet til overtagelse",
  "adoption.item_reviewed": "Fil gennemgået til overtagelse",
  "adoption.plan_approved": "Overtagelsesplan godkendt",
  "adoption.execution_queued": "Overtagelse sat i kø",
  "adoption.execution_completed": "Overtagelse gennemført",
  "adoption.execution_failed": "Overtagelse fejlede",
  "release.nfo_checked": "NFO-fil tjekket",
  "release.blocked": "Udgivelse blokeret",
  "release.unblocked": "Blokering fjernet",
  "backup.requested": "Backup bestilt",
  "backup.verified": "Backup kontrolleret",
  "backup.offsite_requested": "Ekstern kopiering bestilt",
  "backup.failed": "Backup fejlede",
  "backup.offsite_failed": "Ekstern kopiering fejlede",
  "seerr.route_saved": "Seerr-rute gemt",
  "seerr.route_removed": "Seerr-rute fjernet",
  "seerr.request_approved_by_owner": "Anmodning godkendt",
  "seerr.request_declined_by_owner": "Anmodning afvist",
  "newznab.commissioned": "Indexer godkendt",
  "oldboys.commissioned": "Indexer godkendt",
  "oldboys.credentials_saved": "Indexer-login gemt",
  "oldboys.budget_set": "Indexerbudget ændret",
  "prowlarr.backup_imported": "Prowlarr-backup importeret",
  "integration.settings_changed": "Forbindelse ændret",
  "integration.connection_updated": "Forbindelse opdateret",
  "integration.secret_saved": "Adgangsoplysninger gemt",
  "integration.seerr_webhook_configured": "Seerr-webhook sat op",
  "integration.bundled_altmount_added": "Indbygget AltMount tilføjet",
  "altmount.image_switched": "AltMount-billede skiftet",
  "plex.access_fixed": "Plex-adgang rettet",
  "quality_profile.policy_applied": "Kvalitetsprofil anvendt",
  "quality_profile.deleted": "Kvalitetsprofil slettet",
  "library.root_deleted": "Biblioteksmappe slettet",
  "integration.deleted": "Forbindelse slettet",
  "usenet_server.created": "Usenet-server tilføjet",
  "usenet_server.changed": "Usenet-server ændret",
  "usenet_server.deleted": "Usenet-server slettet",
  "usenet_server.reordered": "Usenet-servernes rækkefølge ændret",
  "output.movie_reinspection_requested": "Film sat til ny undersøgelse",
  "subtitle.output_reverification_requested": "Ny sprogkontrol bestilt",
  "subtitle.output_reverified": "Sprogkontrol kørt igen",
  "subtitle.output_reverification_failed": "Sprogkontrol fejlede",
  "workflow.created": "Arbejde oprettet",
  "workflow.adopted_replacement_authorized": "Erstatning af overtaget fil godkendt",
  "workflow.archive_rejections_revived": "Afviste arkiver fik en ny chance",
  "workflow.plex_reconfirm_requested": "Plex bedt om at bekræfte igen",
  "workflow.access_rejected_release_retried": "Afvist udgivelse prøvet igen",
  "workflow.discovery_requested": "Bedt om at lede efter nye udgivelser",
  "workflow.acquisition_round_opened": "Ny runde startet af sig selv, fordi en ny udgivelse passede",
  "workflow.quality_policy_applied": "Kvalitetsprofil anvendt på arbejdet",
  "workflow.published_release_rejected": "Udgivelse kasseret",
  "import_list.created": "Liste oprettet",
  "import_list.updated": "Liste ændret",
  "import_list.deleted": "Liste slettet",
  "import_list.snapshot_ingested": "Liste læst",
  "collection.created": "Titelsamling oprettet",
  "collection.deleted": "Titelsamling slettet",
  "catalog.build_requested": "Katalog bestilt til genbygning",
  "notification.destination_created": "Notifikation tilføjet",
  "notification.destination_state_changed": "Notifikation slået til eller fra",
  "streaming_viewer.created": "Person tilføjet",
  "streaming_viewer.updated": "Person ændret",
  "streaming_viewer.deleted": "Person slettet",
  "streaming_viewer.token_rotated": "Ny adresse lavet",
  "streaming_viewer.legacy_imported": "Personer importeret",
  "recycle.adopted_restore_requested": "Gendannelse af overtaget fil bestilt",
  "recycle.adopted_restore_completed": "Overtaget fil gendannet",
  "recycle.adopted_restore_needs_attention": "Gendannelse af overtaget fil kræver handling",
  "recycle.real_file_purge_confirmed": "Sletning af overtaget fil bekræftet",
  "recycle.real_file_purged": "Overtaget fil slettet for altid",
  "upgrade.adopted_recycle_planned": "Overtaget fil planlagt til papirkurven",
}

/** One activity line. A workflow's state changes are stored as workflow.<state>. */
export function activityLabel(action: string): string {
  const known = activityActions[action]
  if (known) return known
  if (action.startsWith("workflow.")) return `Status: ${stateLabel(action.slice("workflow.".length))}`
  return humanize(action.replaceAll(".", " "))
}

const activityActors: Record<string, string> = { owner: "Dig", worker: "Baggrundsarbejde", policy: "Regler", seerr: "Seerr", system: "System", migration: "Opdatering" }

export function activityActorLabel(actor: string): string {
  return activityActors[actor] ?? humanize(actor)
}

const queueEvents: Record<string, string> = {
  "workflow.search_requested": "Søgning",
  "workflow.discovery_rescan_requested": "Leder efter nye udgivelser",
  "workflow.transitioned": "Statusskift",
  "seerr.reconcile": "Tjek af Seerr",
  "seerr.status_sync_requested": "Status sendes til Seerr",
  "altmount.reconcile_requested": "Tjek af AltMount",
  "altmount.repair_sweep_requested": "Tjek af ødelagte filer",
  "altmount.movie_reinspect_requested": "Ny undersøgelse af film",
  "altmount.output_reverify_requested": "Ny sprogkontrol",
  "release.retrieve_requested": "Hentning af NZB",
  "library.publish_requested": "Udgivelse til biblioteket",
  "library.displaced_remove_requested": "Fjernelse af udskiftet fil",
  "library.unmanaged_broken_remove_requested": "Fjernelse af ødelagt link",
  "plex.scan_requested": "Plex-scanning",
  "plex.confirm_requested": "Plex-bekræftelse",
  "plex.displaced_refresh_requested": "Plex opdateres efter udskiftning",
  "backup.create_requested": "Backup",
}

export function queueEventLabel(event: string): string {
  return queueEvents[event] ?? humanize(event.replaceAll(".", " "))
}

export function kindLabel(kind: string | undefined): string {
  if (kind === "movie") return "Film"
  if (kind === "series") return "Serie"
  return "Ukendt"
}

/** Turns an unknown code into readable text without pretending to translate it. */
export function humanize(code: string): string {
  const text = code.replaceAll("_", " ").trim()
  return text ? text[0].toUpperCase() + text.slice(1) : code
}

const languageNames: Record<string, string> = {
  da: "Dansk", en: "Engelsk", sv: "Svensk", no: "Norsk", nb: "Norsk", fi: "Finsk", de: "Tysk", fr: "Fransk",
  es: "Spansk", it: "Italiensk", nl: "Hollandsk", pl: "Polsk", pt: "Portugisisk", ja: "Japansk", ko: "Koreansk",
  zh: "Kinesisk", ru: "Russisk", tr: "Tyrkisk", ar: "Arabisk", hi: "Hindi", is: "Islandsk",
  // Three-letter codes as files and Plex tag them.
  dan: "Dansk", eng: "Engelsk", swe: "Svensk", nor: "Norsk", nob: "Norsk", fin: "Finsk", ger: "Tysk", deu: "Tysk",
  fre: "Fransk", fra: "Fransk", spa: "Spansk", ita: "Italiensk", dut: "Hollandsk", nld: "Hollandsk", pol: "Polsk", jpn: "Japansk",
  por: "Portugisisk", kor: "Koreansk", chi: "Kinesisk", zho: "Kinesisk", rus: "Russisk", tur: "Tyrkisk", ara: "Arabisk", hin: "Hindi",
  ice: "Islandsk", isl: "Islandsk", cze: "Tjekkisk", ces: "Tjekkisk", gre: "Græsk", ell: "Græsk", heb: "Hebraisk", hun: "Ungarsk",
  rum: "Rumænsk", ron: "Rumænsk", ukr: "Ukrainsk", tha: "Thai", vie: "Vietnamesisk", ind: "Indonesisk", hrv: "Kroatisk",
}

export function languageName(code: string | undefined): string {
  if (!code) return ""
  return languageNames[code.toLowerCase()] ?? code.toUpperCase()
}

const playbackFailureLabels: Record<string, string> = {
  unknown: "Ukendt årsag",
}

/** Plain Danish for the failure code a finished playback session recorded. */
export function playbackFailureLabel(code: string | undefined): string {
  if (!code) return "Ukendt årsag"
  return playbackFailureLabels[code] ?? humanize(code)
}

const playbackFailureExplanations: Record<string, string> = {
  terminated_by_admin: "Afspilningen blev stoppet fra Afspilning. Personen kan starte igen om to minutter.",
  concurrent_stream_limit: "Grænsen for samtidige afspilninger blev nået. Luk en anden afspilning, eller hæv grænsen under personens indstillinger.",
}

/** Plain Danish explanation of why a live or stopped playback failed. */
export function playbackFailureExplanation(code: string): string {
  return playbackFailureExplanations[code] ?? "Serveren meldte en fejl under afspilningen. Prøv et andet valg på listen; kilden kan være i stykker."
}

export function reliabilityRankLabel(rank: number): string {
  if (rank > 0) return "Foretrækkes"
  if (rank < 0) return "Nedprioriteres"
  return "Neutral"
}

const nameHintLabels: Record<string, string> = {
  NORDiC: "NORDiC",
  DANiSH: "DANiSH",
  MULTi: "MULTi",
  DK: "DK",
  none: "Intet dansk mærke",
}

/** The release-name hint an insight row was classified into. */
export function nameHintLabel(hint: string): string {
  return nameHintLabels[hint] ?? hint
}

const indexerROIVerdictLabels: Record<string, string> = {
  giver_meget: "Giver meget",
  giver_lidt: "Giver lidt",
  bruger_kun_forespoergsler: "Bruger kun forespørgsler",
  ingen_data: "Ingen data endnu",
}

/** The plain Danish return verdict for one indexer. */
export function indexerROIVerdictLabel(verdict: string): string {
  return indexerROIVerdictLabels[verdict] ?? humanize(verdict)
}

export function indexerROIVerdictTone(verdict: string): Tone {
  switch (verdict) {
    case "giver_meget":
      return "good"
    case "giver_lidt":
      return "info"
    case "bruger_kun_forespoergsler":
      return "warn"
    default:
      return "neutral"
  }
}

/** Shown when playback or failure evidence could not be attributed to a shared display name. */
export const indexerROIAmbiguousNameHint = "Navnet deles med en anden indexer, så seer- og fejltal ikke kan fordeles."

/**
 * Danish versions of the server's most common explanations. Anything not
 * listed is shown as the server wrote it, so no detail is ever lost.
 */
/** How a used-up title gets its next round: by a fitting new upload or by the owner. */
const nextRoundText = "En ny runde kan starte af sig selv, når der findes en ny udgivelse, der passer til titlen; du kan også selv starte den."

const detailPatterns: Array<[RegExp, (match: RegExpMatchArray) => string]> = [
  [/^no eligible release yet$/i, () => "Ingen egnet udgivelse fundet endnu."],
  [/^movie release contains only Blu-ray or DVD disc streams, no playable media file$/, () => "Udgivelsen er en hel Blu-ray- eller DVD-disk uden en afspillelig videofil."],
  [/^movie release contains no playable media file$/, () => "Udgivelsen indeholder ingen afspillelig videofil."],
  [/^release is an untouched Blu-ray or DVD disc, which never holds one playable media file$/, () => "Udgivelsen er en hel Blu-ray- eller DVD-disk, og den kan aldrig blive til én afspillelig fil."],
  [/^replacement confirmed in Plex; the old (?:file was retired|symlink was removed)$/, () => "Erstatningen er bekræftet i Plex, og den gamle fil er fjernet."],
  [/^the file has no ([a-z]{2,3}) audio track; a dubbed replacement is being acquired$/, (m) => `Filen har ikke ${languageName(m[1]).toLowerCase()} tale. Media Manager henter en udgave med ${languageName(m[1]).toLowerCase()} tale.`],
  [/^no dubbed release was found; the current file stays and is tried again later$/, () => "Ingen udgave med tale fundet. Den nuværende fil bliver liggende, og der prøves igen senere."],
  [/^AltMount reports missing Usenet articles; a replacement is being acquired$/, () => "AltMount melder, at dele af filen mangler hos Usenet. Media Manager henter en erstatning."],
  [/^AltMount no longer has the published file \(its Usenet articles went missing\); a replacement is being acquired$/, () => "AltMount har ikke længere filen, fordi dele af den er forsvundet hos Usenet. Media Manager henter en erstatning."],
  [/^the owner asked for this file to be replaced; it keeps playing until the replacement is confirmed$/, () => "Du har bedt om en erstatning. Filen kan afspilles, indtil erstatningen er bekræftet."],
  [/^the title's original language is ([a-z]{2,3}); its own audio needs no upgrade$/, (m) => `Titlens originalsprog er ${languageName(m[1]).toLowerCase()}, så talen behøver ingen udskiftning.`],
  [/^season (\d+) episode (\d+) could not be verified: Plex and TMDB disagree on the episode \(numbering differs\)$/, (m) => `Sæson ${m[1]} afsnit ${m[2]} kunne ikke bekræftes, fordi Plex og TMDB nummererer afsnittene forskelligt.`],
  [/^Plex has no single item at (.+)$/, (m) => `Plex har ikke ét bestemt emne for filen: ${m[1]}`],
  [/^All (\d+) acquisition slots in this round were used\. Scheduled discovery will wait for a newly observed eligible release; opening another round requires the owner\.$/,
    (m) => `Alle ${m[1]} forsøg i runden er brugt. Media Manager holder øje med nye udgivelser. ${nextRoundText}`],
  [/^All (\d+) acquisition slots in this round were used\. Scheduled discovery will wait for a newly observed eligible release; another round is opened by the owner, or for a new upload that fits this title when automatic rounds are on\.$/,
    (m) => `Alle ${m[1]} forsøg i runden er brugt. Media Manager holder øje med nye udgivelser. ${nextRoundText}`],
  [/^All (\d+) acquisition slots in this round were used\. Scheduled discovery will wait for a newly observed eligible release; when automatic rounds are on another round opens once one is found, otherwise the owner opens it\.$/,
    (m) => `Alle ${m[1]} forsøg i runden er brugt. Media Manager holder øje med nye udgivelser. ${nextRoundText}`],
  [/^Two release-attributable acquisition slots were used\. Scheduled discovery will wait for a newly observed eligible release; opening another round requires the owner\.$/,
    () => `To forsøg i runden er brugt. Media Manager holder øje med nye udgivelser. ${nextRoundText}`],
  [/^Completed season has no season pack observed; released episodes are acquired individually\.$/,
    () => "Der er ingen sæsonpakke, så afsnittene hentes hver for sig."],
  [/^Airing season: released episodes are acquired individually as they air; future episodes are not searched before their release date\.$/,
    () => "Sæsonen sendes stadig: afsnit hentes, efterhånden som de bliver sendt."],
  [/^The next eligible release resolved to an exact package already submitted in this workflow, and no unexcluded eligible candidate remains\.$/,
    () => "Den næste egnede udgivelse er præcis den samme pakke, som allerede er prøvet, og der er ingen andre egnede kandidater tilbage."],
  [/^AltMount reported completion, but its read-only output was still unavailable after five minutes\. Verify the shared-folder mount before retrying\.$/,
    () => "AltMount meldte færdig, men filen kunne stadig ikke læses efter fem minutter. Tjek den delte mappe, før du prøver igen."],
  [/^(\d+) failed outputs are retained \(limit (\d+)\); owner storage review is required before another NZB request\.$/,
    (m) => `${m[1]} fejlede downloads er gemt (grænse ${m[2]}). Ryd op i lageret, før der hentes igen.`],
  [/^bounded media-info inspection failed for (.+): media-info probe failed$/,
    (m) => `Filen kunne ikke undersøges (media-info fejlede): ${m[1]}`],
  [/^fast-fail segment check failed: no regular files were successfully processed \(all files failed validation\)$/,
    () => "Udgivelsen mangler dele hos Usenet-udbyderne (hurtigtjekket fejlede)."],
  [/^failed to parse NZB file: NZB file contains only PAR2 files\..*$/, () => "NZB-filen indeholder kun reparationsfiler (PAR2). Der mangler dele hos udbyderne."],
  [/^no files were successfully processed \(all files failed validation\)$/, () => "Ingen af filerne kunne bruges; alle fejlede kontrollen."],
  [/^exact NZB package was already submitted in this workflow$/, () => "Præcis samme pakke er allerede prøvet i dette arbejde."],
  [/^NZB validation failed: invalid NZB: total size is zero$/, () => "NZB-filen er ugyldig (størrelsen er 0)."],
  [/^The file is incomplete or missing parts\..*$/, () => "Filen er ufuldstændig: nogle dele findes ikke hos nogen af dine Usenet-udbydere."],
  [/^selected release NZB could not be retrieved after two bounded requests \((.+)\)$/, (m) => `NZB-filen kunne ikke hentes fra indexeren efter to forsøg (${m[1]}).`],
  [/^selected release NZB access was rejected after one bounded request \((.+)\)$/, (m) => `Indexeren afviste adgang til NZB-filen (${m[1]}).`],
  [/^no valid first RAR part found in archive$/, () => "Arkivet mangler sin første RAR-del."],
  [/^no files with allowed extensions found\b.*$/, () => "Udgivelsen indeholder ingen video- eller undertekstfiler."],
  [/^movie release does not have one unambiguous primary media file$/, () => "Udgivelsen har ikke én tydelig filmfil."],
  [/^Releases were observed but none satisfied the required release evidence; a paced retry is scheduled\.$/,
    () => "Der er fundet udgivelser, men ingen opfylder profilens krav endnu. Media Manager søger igen senere."],
  [/^AltMount did not expose the stable upload name within 30 minutes\..*$/,
    () => "AltMount viste ikke uploadens navn inden for 30 minutter. Start ikke en ny søgning, før du har tjekket i AltMount, at den første upload ikke blev modtaget."],
  [/^The bounded exact-package duplicate skip limit was reached; owner review is required\.$/,
    () => "Den samme pakke dukkede op for mange gange. Se på arbejdet, og vælg hvad der skal ske."],
  [/^(\w+) candidates failed NZB retrieval in this round; owner review is required\..*$/,
    (m) => `${({ Four: "Fire", Three: "Tre", Two: "To" } as Record<string, string>)[m[1]] ?? m[1]} udgivelser kunne ikke hentes fra indexeren i denne runde. Se på arbejdet. Rundens forsøg er ikke brugt af disse fejl.`],
  [/^fast-fail segment check inconclusive\b.*$/, () => "AltMounts hurtigtjek af udgivelsen blev ikke færdigt i tide."],
  [/^failed to resolve embedded NZB\b.*430 no such article.*$/s, () => "Udgivelsen mangler dele hos Usenet-udbyderen (430 no such article)."],
  [/^the selected release's indexer is switched off or not commissioned; another release is tried$/,
    () => "Indexeren for den valgte udgivelse er slået fra eller ikke godkendt, så en anden udgivelse prøves."],
  [/^season pack is (incomplete|needs_review|invalid)(?:; (\d+) expected episodes are missing)?(?:; first problem: ([a-z_]+)(?: \((.+?)\))?(?: and (\d+) more)?)?$/,
    (m) => seasonPackText(m)],
  [/^Indexer is disabled in the Prowlarr backup$/, () => "Indexeren er slået fra i Prowlarr-backuppen."],
  [/^Prowlarr settings could not be decoded$/, () => "Indstillingerne i Prowlarr-backuppen kunne ikke læses."],
  [/^A safe Newznab API endpoint was not found$/, () => "Der blev ikke fundet en sikker Newznab-adresse."],
  [/^Only Usenet Newznab indexers can be imported into the first release$/, () => "Kun Usenet-indexere af typen Newznab kan importeres i denne udgave."],
]

const packVerdicts: Record<string, string> = { incomplete: "er ufuldstændig", needs_review: "skal tjekkes", invalid: "er ugyldig" }
const packIssues: Record<string, string> = {
  duplicate: "et afsnit findes mere end én gang",
  unexpected: "en fil hører ikke til sæsonen",
  ambiguous: "en fil kunne ikke knyttes til et bestemt afsnit",
  unsafe_path: "en fil har en usikker sti",
  path_collision: "to filer ville få samme navn",
}

function seasonPackText(m: RegExpMatchArray): string {
  const parts = [`Sæsonpakken ${packVerdicts[m[1]] ?? m[1]}`]
  if (m[2] && m[2] !== "0") parts.push(m[2] === "1" ? "1 afsnit mangler" : `${m[2]} afsnit mangler`)
  if (m[3]) parts.push(`første problem: ${packIssues[m[3]] ?? humanize(m[3])}${m[4] ? ` (${m[4]})` : ""}${m[5] ? ` og ${m[5]} til` : ""}`)
  return `${parts.join("; ")}.`
}

export function translateDetail(text: string | undefined | null): string {
  if (!text) return ""
  const trimmed = text.trim()
  for (const [pattern, render] of detailPatterns) {
    const match = trimmed.match(pattern)
    if (match) return render(match)
  }
  return trimmed
}

/**
 * Danish text for the server's common error codes. A code not listed keeps
 * the server's own message, so no detail is lost.
 */
const errorCodes: Record<string, string> = {
  database_unavailable: "Databasen svarer ikke lige nu. Prøv igen om lidt.",
  database_error: "Media Manager kunne ikke læse eller gemme i databasen. Prøv igen om lidt.",
  internal_error: "Der skete en uventet fejl i Media Manager. Prøv igen.",
  overview_unavailable: "Opsummeringen kunne ikke læses lige nu. Prøv igen om lidt.",
  not_found: "Det findes ikke (længere). Genindlæs siden.",
  not_published: "Filen er ikke længere en aktuel AltMount-fil i biblioteket. Genindlæs titlen, før du prøver igen.",
  publication_in_flight: "Filen er stadig ved at blive udgivet. Vent, til arbejdet er færdigt, og prøv igen.",
  invalid_path: "Filens AltMount-sti er ugyldig. Genindlæs titlen; vælg ikke en anden filsti selv.",
  invalid_id: "Adressen er ugyldig.",
  unauthorized: "Du er ikke logget ind. Log ind igen via Cosmos, og genindlæs siden.",
  concurrent_modification: "Det blev ændret imens. Genindlæs siden, og prøv igen.",
  altmount_job_active: "AltMount arbejder stadig på et job. Vent, til det er færdigt.",
  workflow_not_cancellable: "Arbejdet kan ikke annulleres nu, fordi det henter, udgiver eller er færdigt.",
  plex_not_timed_out: "Plex er ikke gået i stå med at bekræfte filen, så det kan ikke prøves igen endnu.",
  no_commissioned_indexer: "Der er ingen godkendt indexer, der kan søge efter titlen. Tilføj eller godkend en under Kilder.",
  no_known_eligible_release: "Alle kendte egnede udgivelser er allerede prøvet.",
  no_release_ready: "Der er ingen ny egnet udgivelse klar endnu.",
  round_already_open: "Der er allerede en runde i gang.",
  round_exhausted: "Runden har brugt alle forsøg.",
  round_attempt_limit_reached: "Runden har brugt alle forsøg.",
  retained_output_limit_reached: "Grænsen for gemte fejlede downloads er nået. Ryd op i lageret først.",
  workflow_in_flight: "Arbejdet er allerede i gang.",
  publication_started: "Udgivelsen til Plex er allerede begyndt.",
  owner_recovery_required: "Arbejdet skal afklares, før det kan fortsætte.",
  library_root_in_use: "Mappen bruges stadig af titler eller Seerr-regler. En mappe, der har haft titler, kan slås fra, men ikke slettes.",
  library_root_disabled: "Mappen er slået fra.",
  secret_storage_unavailable: "Serveren kan ikke gemme nøgler endnu (SECRET_ENCRYPTION_KEY mangler).",
  viewer_exists: "Der findes allerede en person med det navn.",
  invalid_viewer: "Skriv et navn på 1-40 tegn.",
  invalid_device: "Vælg Automatisk, 4K-tv, HD-tv eller Mobil.",
  invalid_dolby_vision: "Vælg Ja, Nej eller Ved ikke for Dolby Vision.",
  invalid_language: "Vælg Dansk tale, Dansk tekst eller Ingen krav.",
  catalog_busy: "Et katalogbyggeri er allerede i gang.",
  premeasure_busy: "En klargøring kører allerede. Vent lidt, og prøv igen.",
  premeasure_failed: "Titlen kunne ikke prøves igen lige nu. Prøv igen om lidt.",
  catalog_disabled: "Katalogbyggeren er slået fra.",
  catalog_missing: "Katalogprofilen eller rækken findes ikke.",
  catalog_start_failed: "Byggeriet kunne ikke startes.",
  catalog_unavailable: "Katalogstatus kunne ikke læses.",
  stremio_off: "Tilføjelsen til Stremio og Nuvio kører ikke.",
  lane_protected: "Backup, beskeder og oprydning af databasen kan aldrig sættes på pause.",
  metadata_unavailable: "Titelsøgning er ikke sat op. Log ind med Plex (eller tilføj TMDB) under Indstillinger → Forbindelser.",
  seerr_unavailable: "Seerr svarer ikke lige nu. Prøv igen om lidt.",
  invalid_configuration: "Biblioteket og kvalitetsprofilen passer ikke sammen, eller et af dem er slået fra.",
  execution_failed: "Overtagelsen kunne ikke startes, og ingen filer er flyttet. Tjek, at titlerne ikke er i gang med noget andet.",
  unsafe_source_root: "Mappen skal være bibliotekets mappe eller en mappe inde i den.",
  scan_limit: "Mappen har mere end 50.000 filer. Vælg en undermappe.",
  scan_failed: "Mappen kunne ikke læses. Tjek, at den findes, og at Media Manager kan se den.",
  adoption_plan_failed: "Planen kunne ikke oprettes ud fra mappen. Prøv en undermappe.",
  review_failed: "Filen kunne ikke godkendes. Tjek titel, navn og sæson. Navnet må ikke allerede være i brug.",
  approval_failed: "Planen kunne ikke låses. Alle filer skal være gennemgået, og højst 25 må være godkendt.",
  confirmation_required: "Bekræftelsen skal skrives præcist som vist.",
  invalid_older_than_days: "Alderen skal være mellem 7 og 3.650 dage.",
  replacement_confirmation_required: "Overtagelsen kan erstatte en fil, du allerede har, og kræver en ekstra bekræftelse.",
  relocation_in_progress: "Titlen er allerede ved at blive flyttet. En afbrudt flytning skal gøres færdig: vælg det samme bibliotek igen.",
  quality_profile_changed: "Profilen er blevet ændret imens, så intet er gemt. Luk vinduet, åbn profilen igen, og lav ændringen igen.",
  quality_profile_in_use: "Profilen bruges af titler i biblioteket eller en Seerr-regel. Vælg en anden profil, de skal flyttes til, eller slå profilen fra under Rediger.",
  quality_profile_replacement_invalid: "Den valgte profil kan ikke overtage. Den skal være slået til og gælde samme slags (film eller serier).",
  library_root_is_default: "Standardmappen kan ikke slettes. Gør først en anden mappe til standard.",
  integration_enabled: "Slå den fra, før den slettes.",
  integration_in_use: "Den kan ikke slettes, fordi den har været brugt: dens søgninger, downloads eller anmodninger er en del af titlernes historik. Lad den være slået fra i stedet.",
  invalid_name: "Navnet er tomt eller bruges allerede af en anden mappe af samme slags.",
  quality_profile_is_default: "Standardprofilen kan ikke slettes. Gør først en anden profil til standard.",
  altmount_not_configured: "Usenet-servere styres gennem AltMount. Tilføj AltMount under Indstillinger → Forbindelser, og slå den til.",
  altmount_unavailable: "AltMount svarer ikke, eller den afviste Media Managers login. Test AltMount under Indstillinger → Forbindelser.",
  usenet_server_last_active: "Det er den eneste aktive Usenet-server, og uden den kan intet hentes. Tilføj eller slå en anden server til først.",
  invalid_usenet_server: "Tjek felterne: adressen (fx news.eksempel.dk uden http://), porten (1-65535), brugernavn og adgangskode.",
  policy_application_failed: "Opgaverne ændrede sig imens, så intet blev flyttet over på profilen. Prøv igen.",
  commission_required: "Indexeren skal godkendes igen, før den kan slås til.",
  duplicate_indexer_url: "Der findes allerede en indexer med denne adresse.",
  commission_failed: "Indexeren kunne ikke godkendes. Tjek adresse og nøgle.",
  commissioning_unavailable: "Godkendelse af indexere er ikke tilgængelig lige nu.",
  backup_in_progress: "Der kører allerede en sikkerhedskopi. Vent, til den er færdig.",
  backup_not_configured: "Sikkerhedskopiering er ikke sat op på serveren.",
  backup_failed: "Sikkerhedskopien mislykkedes. Prøv igen eller se fejlloggen.",
  offsite_not_configured: "Ekstern sikkerhedskopi er ikke sat op endnu.",
  backup_not_verified: "Sikkerhedskopien er endnu ikke bekræftet og kan ikke gendannes.",
  not_pending: "Handlingen afventer ikke længere bekræftelse.",
  restore_failed: "Gendannelsen mislykkedes. Se fejlloggen for detaljer.",
  viewer_not_saved: "Brugeren kunne ikke gemmes. Prøv igen.",
  settings_not_saved: "Indstillingerne kunne ikke gemmes. Prøv igen.",
  history_not_cleared: "Historikken kunne ikke slettes. Prøv igen.",
  history_clear_unconfirmed: "Sletningen af den fælles historik kunne ikke bekræftes. Kontrollér historikken, før du prøver igen.",
  already_blocked: "Denne udgivelse er allerede blokeret.",
  invalid_block: "Blokeringen kunne ikke gemmes. Tjek omfang og begrundelse.",
  invalid_candidate: "Udgivelsen kunne ikke genkendes.",
  invalid_expiry: "Udløbstiden skal være 30 dage, 90 dage eller uden udløb.",
  backup_integrity_failed: "Sikkerhedskopien stemmer ikke længere med sit kontrolsum-tjek.",
  offsite_unavailable: "Den eksterne sikkerhedskopi kunne ikke hentes eller bestod ikke kontrollen.",
  access_retry_failed: "Afvist udgivelse kunne ikke prøves igen. Genindlæs arbejdet, og prøv igen.",
  access_retry_not_eligible: "Denne udgivelse kan ikke prøves igen, fordi den ikke længere er en afvist udgivelse, der kan hentes.",
  altmount_container_not_found: "Der blev ikke fundet nogen AltMount-container i Cosmos.",
  altmount_folder_refused: "AltMount afviste mappen. Tjek mappen under Indstillinger → Forbindelser.",
  altmount_recovery_required: "Arbejdet skal afklares med det nuværende AltMount-job, før der kan søges igen.",
  altmount_switch_failed: "Media Managers AltMount kunne ikke skiftes. Prøv igen, eller se fejlloggen.",
  altmount_switch_rolled_back: "Skiftet kunne ikke gennemføres, så den gamle AltMount er sat tilbage igen.",
  altmount_switch_unavailable: "Det er ikke muligt at skifte AltMount gennem Cosmos lige nu.",
  altmount_version_newer: "AltMount kører en nyere udgave end den, Media Manager kan skifte til.",
  altmount_version_unknown: "AltMounts udgave kunne ikke læses.",
  archive_refused: "Titlen har filer i biblioteket. Fjern eller arkivér dem, før titlen arkiveres.",
  backup_too_large: "Prowlarr-backuppen er større end 128 MB.",
  ban_not_saved: "Blokeringen kunne ikke gemmes. Prøv igen.",
  bans_unavailable: "De blokerede udgivelser kunne ikke læses. Prøv igen om lidt.",
  bridge_busy: "Nuvio-arbejdet er allerede i gang. Prøv igen om lidt.",
  bridge_failed: "Anmodningen kunne ikke gemmes. Prøv igen.",
  bridge_missing: "Nuvio-forbindelsen findes ikke endnu.",
  cancel_failed: "Arbejdet kunne ikke annulleres lige nu. Genindlæs arbejdet, og prøv igen.",
  collection_create_failed: "Titelsamlingen kunne ikke oprettes. Tjek navn og valgte titler.",
  collections_unavailable: "Denne profil gemmer ikke billeder til samlinger.",
  cosmos_unauthorized: "Cosmos accepterede ikke API-nøglen. Tjek nøglen, og prøv igen.",
  cosmos_unreachable: "Cosmos kunne ikke nås. Tjek adressen, og prøv igen.",
  create_failed: "Titlen kunne ikke oprettes. Prøv igen.",
  discovery_failed: "Der kunne ikke ledes efter nye udgivelser lige nu. Prøv igen om lidt.",
  discovery_not_applicable: "Der kan kun ledes efter nye udgivelser for arbejde, der venter, og hvor runden er brugt op.",
  dry_run_failed: "Den skrivebeskyttede gennemgang kunne ikke gennemføres. Prøv igen om lidt.",
  duplicate_snapshot: "Denne IMDb-eksport er allerede gennemgået.",
  empty_patch: "Der er ingen ændringer at gemme.",
  health_unavailable: "Systemets tilstand kunne ikke hentes. Prøv igen om lidt.",
  host_unavailable: "Serverens mål kunne ikke hentes lige nu.",
  identity_conflict: "Titlens id'er stemmer ikke overens med den titel, der allerede findes.",
  import_failed: "Prowlarr-gennemgangen kunne ikke gemmes. Prøv igen.",
  import_list_exists: "Der findes allerede en liste med det navn eller den adresse.",
  import_list_has_history: "Listen har gennemgåede snapshots og kan ikke slettes. Slå den fra i stedet.",
  import_list_not_followed: "Kun en liste, du følger, og som er slået til, kan læses nu. Slå listen til først.",
  intake_failed: "Anmodningen fra Seerr kunne ikke gemmes. Prøv igen om lidt.",
  intake_not_running: "Denne server modtager endnu ikke anmodninger fra Seerr-forbindelsen.",
  invalid_area: "Det valgte område findes ikke.",
  invalid_attention: "Vælg om arbejdet kræver handling.",
  invalid_authentication: "Vælg enten login uden adgangskode eller login med konto.",
  invalid_backup: "Sikkerhedskopiens reference er ugyldig.",
  invalid_base_url: "Adressen skal begynde med http:// eller https:// og må ikke indeholde brugernavn, adgangskode, ? eller #. Eksempel: http://seerr:5055",
  invalid_category: "Kategorien skal være ét ord.",
  invalid_collection: "Titelsamlingen har et ugyldigt navn eller indhold.",
  invalid_content_type: "Vælg en IMDb-eksport som CSV-fil.",
  invalid_default_change: "Der skal altid være en standardmappe for film eller serier.",
  invalid_destination: "Notifikationen mangler et navn eller en gyldig adresse, eller navnet er allerede i brug.",
  invalid_event: "Hændelsen fra Seerr kunne ikke læses.",
  invalid_field: "Denne forbindelses adresse kan ikke ændres her.",
  invalid_grab_limit: "Grænsen for hentninger skal være mellem 1 og 5000.",
  invalid_guesses: "Send mellem 1 og 50 titelforslag.",
  invalid_identity: "Vælg film eller serie og et gyldigt IMDb-id.",
  invalid_import_list: "Listen mangler et navn eller en gyldig adresse, eller navnet er allerede i brug.",
  invalid_integration: "Forbindelsen findes ikke, eller dens indstillinger er ugyldige.",
  invalid_integration_kind: "Her kan kun ændres Plex, AltMount, Seerr, TMDB og MDBList.",
  invalid_job_id: "AltMount-jobbets id er ugyldigt.",
  invalid_json: "Indholdet, der blev sendt, er ikke gyldig JSON i det rigtige format.",
  invalid_kind: "Vælg film eller serie.",
  invalid_level: "Vælg niveauet DEBUG, INFO, WARN eller ERROR.",
  invalid_library_root: "Biblioteksmappen mangler et navn eller en gyldig sti.",
  invalid_limit: "Antallet skal være mellem 1 og 1000.",
  invalid_list_url: "Adressen er ikke en offentlig MDBList-liste.",
  invalid_local_read_only_root: "Mappen skal være en fuld sti inde i API-containeren.",
  invalid_max_concurrent_streams: "Vælg 0 (uden grænse) eller mellem 1 og 20 samtidige streams.",
  invalid_media: "En eller flere titler i samlingen findes ikke.",
  invalid_metadata: "Titeloplysningerne er for store eller uden for det tilladte.",
  invalid_minimum_interval: "Pausen mellem kald skal være mellem 3 og 600 sekunder.",
  invalid_mode: "Vælg enten at tjekke eller at opdatere.",
  invalid_offset: "Startpositionen skal være 0 eller større.",
  invalid_oldboys_budget: "Skriv dagens søgegrænse og den valgfrie hentegrænse som hele tal.",
  invalid_oldboys_credentials: "Indtast API-token, Pass Key (PID) og RSS Key (RID).",
  invalid_page_limit: "Sidestørrelsen gælder kun for Newznab-indexere og skal være mellem 1 og 500.",
  invalid_picture: "Billedet kunne ikke bruges. Vælg et gyldigt billede.",
  invalid_profile: "En person med børne-tilføjelsen kan kun skiftes mellem Unge og Børn.",
  invalid_prowlarr_backup: "Filen er ikke en gyldig Prowlarr-backup.",
  invalid_quality_preset: "Den valgte kvalitetsprofil-forskrift findes ikke.",
  invalid_quality_profile: "Kvalitetsprofilen skal indeholde regler for udgivelser.",
  invalid_query: "Søgeteksten er for lang.",
  invalid_query_limit: "Grænsen for søgninger skal være mellem 1 og 50.000.",
  invalid_range: "Datointervallet er ugyldigt.",
  invalid_release: "Udgivelsens navn skal være mellem 1 og 500 tegn.",
  invalid_reply: "Svaret må højst være 500 tegn.",
  invalid_request: "Anmodningen mangler oplysninger eller har et ugyldigt format.",
  invalid_root: "Biblioteksmappen kunne ikke findes.",
  invalid_season: "Sæsonoplysninger findes kun for serier.",
  invalid_secret: "Adgangskoden eller nøglen er ugyldig.",
  invalid_seerr_route: "Seerr-reglen mangler en gyldig mappe eller kvalitetsprofil.",
  invalid_settings: "Indstillingerne er ugyldige.",
  invalid_snapshot: "IMDb-eksporten er tom eller større end 2 MB.",
  invalid_sort: "Vælg en gyldig sortering.",
  invalid_state: "Vælg en gyldig status for arbejdet.",
  invalid_status: "Vælg en gyldig filterstatus.",
  invalid_streaming_path: "Filens sti skal være en gyldig sti i AltMount.",
  invalid_streaming_search: "Vælg en film eller et afsnit med gyldigt id, titel og år.",
  invalid_verdict: "Vælg Egnet, Holdt tilbage eller Afvist.",
  json_required: "Send oplysningerne som JSON.",
  library_root_update_failed: "Biblioteksmappen kunne ikke ændres. Prøv igen.",
  library_root_wrong_edition: "Målmappen rummer en anden udgave (almindelig eller 4K) af titler.",
  library_root_wrong_kind: "Målmappen bruges ikke til film eller serier af denne slags.",
  link_awaiting_plex: "En del af titlen ligger i biblioteket, men Plex har ikke bekræftet den endnu. Flyt den, når Plex har bekræftet.",
  media_exists: "Titlen findes allerede i biblioteket.",
  media_has_open_work: "Titlen har arbejde i gang. Annullér eller afslut det, før titlen slettes.",
  media_has_own_files: "Titlen har filer, du selv havde i biblioteket, og dem sletter Media Manager ikke sammen med titlen. Filer, som en bedre udgave har erstattet, ligger under System → Papirkurv og kan slettes dér efter 30 dage.",
  media_removed: "Titlen blev fjernet fra biblioteket tidligere og kan ikke tilføjes som ny igen.",
  metadata_error: "Søgningen efter titeloplysninger hos TMDB fejlede. Prøv igen om lidt.",
  metadata_persistence_failed: "Titeloplysningerne kunne ikke gemmes. Prøv igen.",
  no_current_links: "Arbejdet har ingen aktuelle filer i sin biblioteksmappe.",
  no_plex: "Media Manager har ingen Plex-forbindelse.",
  not_an_indexer: "Her kan kun ændres indstillinger for indexere.",
  not_configured: "Modtagelse af anmodninger fra Seerr er ikke sat op.",
  not_ready: "Databasen eller dens opsætning er ikke klar endnu. Prøv igen om lidt.",
  not_undoable: "Der er ingen gemt blokering at fjerne for denne handling.",
  nothing_to_move: "Ingen del af titlen ligger i en anden biblioteksmappe af samme udgave.",
  oldboys_budget_unavailable: "OldBoys-budgettet kunne ikke gemmes. Prøv igen.",
  oldboys_commission_failed: "OldBoys kunne ikke godkendes og er fortsat slået fra. Tjek login og ventetider, og prøv igen.",
  oldboys_credentials_unavailable: "OldBoys' adgangsoplysninger kunne ikke læses eller gemmes.",
  oldboys_not_commissioned: "Godkend og slå OldBoys til, før du sætter budget.",
  origin_rejected: "Anmodninger fra et andet websted afvises. Brug Media Manager-siden.",
  payload_too_large: "Anmodningen er større end 256 KB.",
  plex_access_failed: "Media Manager kunne ikke rette Plex-adgangen. Prøv igen, eller se fejlloggen.",
  plex_access_unavailable: "Det er ikke muligt at rette Plex gennem Cosmos lige nu.",
  plex_container_not_found: "Der blev ikke fundet nogen Plex-container i Cosmos.",
  plex_folder_refused: "Plex afviste mappen. Tjek mappen under Indstillinger → Forbindelser.",
  plex_login_expired: "Login hos Plex er udløbet eller allerede brugt. Prøv igen.",
  plex_login_failed: "Plex kunne ikke starte et login. Prøv igen om lidt.",
  plex_login_unavailable: "Login med Plex er ikke tilgængeligt på denne server.",
  plex_login_waiting: "Du har ikke godkendt Media Manager hos Plex endnu.",
  plex_server_unknown: "Vælg en af de Plex-servere og adresser, Media Manager har fundet.",
  plex_unavailable: "Plex svarer ikke, eller den afviste Media Managers adgang. Tjek forbindelsen under Indstillinger → Forbindelser.",
  policy_changed: "Kvalitetsprofilen er blevet ændret, efter runden blev brugt op. Anvend den nye kvalitetsprofil i stedet for at starte en ny runde.",
  publication_identity_required: "Titlen skal have et år og en bekræftet identitet, som Plex understøtter, før der kan søges.",
  publication_not_rejectable: "Kun arbejde, hvor Plex ikke fandt filen i tide, eller udgivelsen fejlede, kan kasseres.",
  purge_not_confirmed: "Filen kan ikke slettes endnu. Dine egne filer gemmes i mindst 30 dage, efter at en bedre udgave har erstattet dem.",
  ready_release_no_longer_eligible: "Den fundne udgivelse passer ikke længere. Vent på, at der ledes igen.",
  recommended_setup_unavailable: "Den anbefalede opsætning er ikke tilgængelig lige nu.",
  reconciliation_failed: "AltMount-jobbet kunne ikke tjekkes sikkert. Prøv igen om lidt.",
  reconfirmation_failed: "Plex-bekræftelsen kan ikke prøves igen for dette arbejde.",
  reconfirmation_rejected: "Plex-bekræftelsen kunne ikke sættes i gang igen. Genindlæs arbejdet.",
  recovery_failed: "Arbejdet har ingen uafklaret afsendelse til AltMount.",
  recycle_failed: "Titlen kunne ikke flyttes til papirkurven. Prøv igen.",
  reinspection_failed: "Den gemte filmfil kunne ikke undersøges sikkert lige nu.",
  release_rejection_failed: "Udgivelsen kan ikke kasseres sikkert lige nu.",
  release_rejection_refused: "Udgivelsen kan ikke kasseres i denne tilstand. Genindlæs arbejdet.",
  relocate_failed: "Titlen kunne ikke flyttes til den anden mappe. Prøv igen.",
  restore_not_confirmed: "Filen kan ikke lægges tilbage nu. Titlen har arbejde i gang, eller den nye udgave er allerede skiftet ud. Afslut arbejdet, og prøv igen.",
  reverification_failed: "Den gemte fil kan ikke kontrolleres sikkert lige nu.",
  revival_failed: "De afviste arkiver kunne ikke genoplives. Prøv igen.",
  round_not_waiting: "Arbejdet venter ikke på en ny runde.",
  round_open_failed: "Der kunne ikke startes en ny runde lige nu. Prøv igen om lidt.",
  search_failed: "Søgningen kunne ikke sættes i gang. Genindlæs arbejdet, og prøv igen.",
  secret_save_failed: "Adgangskoden eller nøglen kunne ikke gemmes. Prøv igen.",
  seerr_error: "Seerr bekræftede ikke beslutningen. Prøv igen om lidt.",
  seerr_webhook_failed: "Seerr-webhooken kunne ikke sættes op. Tjek forbindelsen til Seerr.",
  self_unknown: "Media Manager kan ikke finde sin egen container.",
  settings_unavailable: "Indstillingerne kunne ikke læses lige nu.",
  settings_update_failed: "Indstillingerne kunne ikke ændres. Genindlæs siden, og prøv igen.",
  snapshot_failed: "Listen kunne ikke gemmes til gennemgang. Prøv igen.",
  streaming_choice_expired: "Valget er udløbet. Opdatér listen over udgivelser, og vælg igen.",
  streaming_preparation_failed: "AltMount kunne ikke klargøre den valgte udgivelse. Vælg en anden.",
  streaming_preparation_timeout: "Klargøringen i AltMount blev ikke færdig i tide. Opdatér listen og prøv igen.",
  streaming_preparation_unavailable: "AltMount kan ikke klargøre lige nu. Prøv igen om lidt, og tjek AltMount-forbindelsen, hvis det bliver ved.",
  streaming_release_failed: "AltMount kunne ikke åbne udgivelsen. Vælg en anden.",
  streaming_episode_missing: "Udgivelsen indeholder ikke det valgte afsnit. Vælg en anden.",
  streaming_release_ambiguous: "AltMount fandt ikke præcis én afspillelig videofil i udgivelsen. Vælg en anden.",
  streaming_release_dead: "Dele af udgivelsen mangler hos Usenet. Vælg en anden udgivelse.",
  streaming_background_deferred: "Klargøringen venter på ledig kvote eller en ny udgave i cachen.",
  streaming_retrieval_unavailable: "Den valgte udgivelse kunne ikke hentes. Prøv igen senere.",
  streaming_search_unavailable: "Søgningen kunne ikke gennemføres. Prøv igen om lidt.",
  streaming_unavailable: "Streaming er ikke tilgængeligt lige nu.",
  support_unavailable: "Fejlrapporterne kunne ikke læses lige nu.",
  tmdb_identity_required: "Opdatering af titeloplysninger kræver et bekræftet TMDB-id.",
  unarchive_refused: "Titlen ligger i papirkurven. Gendan den derfra.",
  undo_failed: "Den automatiske handling kunne ikke fortrydes.",
  upgrades_disabled: "Kvalitetsprofilen leder ikke efter bedre udgaver.",
  usenet_server_rejected: "AltMount afviste ændringen. Tjek felterne, og prøv igen.",
  workflow_already_open: "Der er allerede et åbent arbejde for dette afsnit eller denne sæson.",
  workflow_create_failed: "Arbejdet kunne ikke oprettes. Prøv igen.",
  workflow_not_searchable: "Der kan ikke søges for arbejdet i dets nuværende tilstand.",
}

export const ownerAttentionLimitMessage = (limit: number): string =>
  `Der er for mange sager, der kræver din handling (mere end ${limit}). Prøv igen senere.`

export const supportBundleErrorMessage = (status: number): string =>
  `Supportfilen kunne ikke hentes (HTTP ${status}). Prøv igen om lidt.`

/** Headline for an attention code, in plain Danish. */
export function attentionHeadlineText(code: string | undefined, state?: string): { label: string; tone: "warn" | "bad" } {
  const value = code ?? ""
  if (value.startsWith("subtitle") || value.includes("verification") || value === "output_inspection_failed") return { label: "Kontrollen fejlede", tone: "warn" }
  if (value.startsWith("round_exhausted") || value === "no_acceptable_release" || value === "no_eligible_candidate") return { label: "Ingen egnet udgivelse", tone: "warn" }
  if (value.startsWith("altmount") || value === "infrastructure_attention") return { label: "Download kræver dig", tone: "warn" }
  if (value === "season_expectation_missing") return { label: "Sæsondetaljer mangler", tone: "warn" }
  if (state === "quarantined" || state === "transport_unknown") return { label: "Du skal handle", tone: "bad" }
  return { label: "Kræver din beslutning", tone: "warn" }
}

const retryDateFormat = new Intl.DateTimeFormat("da-DK", { weekday: "short", day: "numeric", month: "short" })

/** When Media Manager will try again on its own, in plain Danish. */
export function retryPlanText(workflow: { retry_discovery_state?: string; next_rescan_at?: string } | undefined, now = Date.now()): string {
  if (!workflow) return "Prøver ikke automatisk igen"
  if (workflow.retry_discovery_state === "ready") return "Ny udgivelse fundet · venter på din godkendelse"
  if (workflow.next_rescan_at) {
    const minutes = Math.round((new Date(workflow.next_rescan_at).getTime() - now) / 60000)
    if (minutes <= 0) return "Prøver automatisk igen nu"
    if (minutes < 60) return `Prøver igen om ${minutes} min`
    const hours = Math.floor(minutes / 60)
    if (hours < 48) return minutes % 60 === 0 ? `Prøver igen om ${hours} t` : `Prøver igen om ${hours} t ${minutes % 60} min`
    return `Prøver igen ${retryDateFormat.format(new Date(workflow.next_rescan_at))}`
  }
  if (workflow.retry_discovery_state === "waiting") return "Venter på en ny egnet udgivelse"
  return "Prøver ikke automatisk igen"
}

/** A replacement request is an acquisition attempt, never proof of a new file. */
export function replacementOutcomeText(outcome: string): string {
  const messages: Record<string, string> = {
    opened: "Søgningen efter en erstatning er sat i gang. Den nuværende fil beholdes, indtil erstatningen er bekræftet i Plex.",
    attached: "Der søges allerede efter en erstatning til titlen. Filen er knyttet til det arbejde.",
    already_open: "Der er allerede en erstatningssag for denne fil.",
    needs_attention: "Filen kan ikke erstattes automatisk. Se årsagen under System → Reparationer.",
  }
  return messages[outcome] ?? "Svaret kunne ikke genkendes. Se status under System → Reparationer, før du prøver igen."
}

/** Plain Danish for one single-title premeasure retry result. */
export function premeasureRetryResultText(outcome: string, reason?: string): string {
  const text = reason?.trim()
  if (text) return text
  const labels: Record<string, string> = {
    covered: "Titlen er klargjort.",
    ready: "Der var allerede en klar udgave.",
    library: "Titlen ligger i biblioteket.",
    missing: "Titlen mangler stadig en klar udgave.",
  }
  return labels[outcome] ?? "Forsøget er gennemført."
}

/** Plain Danish for the Kalender page's "Klargør til i aften" result. */
export function premeasureTonightResultText(result: { status?: string; queued?: number }): string {
  switch (result.status) {
    case "waiting_for_shield":
      return "Klargøring venter, mens nogen ser med"
    case "rate_limited":
      return "Klargøringen er allerede sat i gang."
    case "queued": {
      const queued = result.queued ?? 0
      if (queued <= 0) return "Allerede klar"
      return queued === 1 ? "1 titel sat i gang" : `${queued} titler sat i gang`
    }
    case "nothing_tonight":
      return "Ingen serier fra jeres Min liste sendes i aften"
    case "already_ready":
    default:
      return "Allerede klar"
  }
}

export function errorMessage(error: unknown): string {
  if (typeof error === "object" && error !== null) {
    const code = (error as { code?: unknown }).code
    if (typeof code === "string" && errorCodes[code]) return errorCodes[code]
    // fetch() rejects with a TypeError when the server cannot be reached.
    if (error instanceof TypeError && /fetch|network/i.test(error.message)) return "Media Manager kunne ikke nås. Tjek forbindelsen, og prøv igen."
  }
  return error instanceof Error ? error.message : String(error)
}

export function externalCopyLabel(state: string): string {
  const labels: Record<string, string> = {
    confirmed: "Ekstern kopi bekræftet",
    failed: "Ekstern kopiering fejlede",
    pending: "Afventer ekstern kopi",
    unknown: "Ekstern kopi mangler fuld bekræftelse",
    not_configured: "Ingen ekstern kopi dokumenteret",
  }
  return labels[state] ?? "Ekstern kopistatus er ukendt"
}

export function backupStateLabel(state: string, localFileDeleted = false): string {
  if (localFileDeleted) return "Filen er slettet"
  return ({ verified: "Database kontrolleret", failed: "Backup fejlet", queued: "I kø", running: "Kører" } as Record<string, string>)[state] ?? "Ukendt backupstatus"
}

const listSyncDetails: Record<string, string> = {
  list_not_found: "Listen findes ikke eller er ikke offentlig på MDBList. Tjek adressen, og at listen er offentlig.",
  list_too_long: "Listen har over 5.000 titler. Del den op i mindre lister på MDBList.",
  mdblist_unavailable: "MDBList kunne ikke nås. Media Manager prøver igen om en time.",
  plex_unavailable: "Plex kunne ikke læses, så Media Manager kan ikke se, hvad du allerede har. Intet er tilføjet; listen læses igen om en time.",
  metadata_unavailable: "Titlerne kan ikke slås op, fordi der mangler forbindelse til Plex, TMDB eller Seerr. Tilføj den under Indstillinger → Forbindelser.",
}

/** Why the last read of a followed list did not go through. */
export function listSyncDetail(code: string | undefined): string {
  if (!code) return ""
  return listSyncDetails[code] ?? humanize(code)
}

const listEntryStates: Record<string, string> = {
  pending: "Venter",
  added: "Tilføjet",
  in_library: "Fandtes allerede",
  removed_earlier: "Fjernet af dig før",
  failed: "Prøves igen",
}

export function listEntryLabel(state: string): string {
  return listEntryStates[state] ?? humanize(state)
}

export function listEntryTone(state: string): Tone {
  switch (state) {
    case "added":
    case "in_library":
      return "good"
    case "failed":
      return "warn"
    default:
      return "neutral"
  }
}

const listEntryDetails: Record<string, string> = {
  in_plex: "Ligger allerede i Plex.",
  metadata_failed: "TMDB kunne ikke give oplysninger om titlen.",
  identity_missing: "TMDB mangler år eller id for titlen.",
  no_episodes: "TMDB har ingen afsnit for serien endnu.",
  defaults_missing: "Listens mappe eller profil er ikke tilgængelig.",
  no_commissioned_indexer: "Der er ingen godkendt indexer, der kan søge efter titlen.",
  add_failed: "Titlen kunne ikke tilføjes.",
}

/** Why a title from a list could not be added yet; it is tried again on the next read. */
export function listEntryDetail(code: string | undefined): string {
  if (!code) return ""
  return listEntryDetails[code] ?? humanize(code)
}

const catalogLabels: Record<string, string> = {
  main: "Hovedprofil", kids: "Børneprofil", unknown: "Udfald ukendt", installed: "Nyt katalog taget i brug",
  unchanged: "Gennemført · samme indhold", held: "Tilbageholdt · for mange rækker eller titler forsvandt", failed: "Byggeriet mislykkedes",
}
export const catalogLabel = (code: string) => catalogLabels[code] ?? humanize(code)

/** Why the newest catalog build failed, from the last error in its log; "" when it does not say. */
export function catalogFailureText(log: string[]): string {
  const build = log.slice(log.findLastIndex((line) => line.startsWith("== ")) + 1)
  const error = build.findLast((line) => /^[\w.]*(Error|Exception): /.test(line) || line.startsWith("katalogbyggeriet fejlede: ")) ?? ""
  if (/HTTP 401\b/.test(error)) return "TMDB afviste nøglen. Ret den under Forbindelser."
  if (/HTTP 429\b/.test(error)) return "TMDB tog ikke imod flere opslag lige nu."
  if (/URLError|TimeoutError|timed out/.test(error)) return "TMDB kunne ikke nås."
  if (/no space left/i.test(error)) return "Serveren har ikke mere plads på disken."
  return ""
}

/** Button label and status message for moving a row in Katalogstudie. */
export function catalogMoveLabel(direction: "up" | "down"): string {
  return direction === "up" ? "Flyt op" : "Flyt ned"
}

export function catalogMoveStatus(direction: "up" | "down"): string {
  return direction === "up" ? "Flyttet op" : "Flyttet ned"
}

/** "Ingen advarsler", "1 advarsel" or "3 advarsler" for Katalogstudie. */
export function catalogLintSummary(count: number): string {
  if (count <= 0) return "Ingen advarsler"
  return count === 1 ? "1 advarsel" : `${count} advarsler`
}

export function catalogLintRowLabel(row: CatalogLintRow): string {
  const name = row.name.trim()
  const library = row.library.trim()
  return library && !name.startsWith(`${library} · `) ? `${library} · ${name}` : name
}

function quoted(values: string[]): string {
  return values.map((value) => `"${value}"`).join(", ")
}

/** Plain-Danish explanation of one catalog linter warning. */
export function catalogLintWarningText(warning: CatalogLintWarning): string {
  const labels = warning.rows.map(catalogLintRowLabel)
  const titles = warning.titles?.filter(Boolean) ?? []
  const sample = titles.length > 0 ? ` (fx ${quoted(titles)})` : ""
  const count = warning.count ?? 0
  const plural = count === 1 ? "titel" : "titler"
  switch (warning.code) {
    case "catalog_rows_overlap":
      return `Rækkerne ${labels.map((label) => `"${label}"`).join(" og ")} viser næsten de samme titler (${warning.percent ?? 0} % af titlerne går igen).`
    case "catalog_row_empty":
      return `Rækken "${labels[0] ?? ""}" er tom og viser ingen titler endnu.`
    case "catalog_row_too_few":
      return `Rækken "${labels[0] ?? ""}" viser kun ${count} ${plural} (færre end ${warning.limit ?? 5}).`
    case "catalog_row_duplicate_name": {
      const library = warning.rows[0]?.library.trim() ?? ""
      const names = [...new Set(warning.rows.map((row) => row.name.trim()))]
      const total = warning.count ?? warning.rows.length
      if (names.length === 1) return `Biblioteket "${library}" har ${total} rækker med samme navn: "${names[0]}".`
      return `Biblioteket "${library}" har rækker med samme navn: ${quoted(names)}.`
    }
    case "catalog_kids_talk_soap":
      return `Rækken "${labels[0] ?? ""}" indeholder ${count} ${plural}, der er talkshow eller sæbeopera${sample}.`
    case "catalog_kids_age_above_limit":
      return `Rækken "${labels[0] ?? ""}" indeholder ${count} ${plural} over aldersgrænsen på ${warning.age_limit ?? 0} år${sample}.`
    case "catalog_snapshot_missing":
      return "Kataloget er ikke bygget endnu, så rækkerne kan ikke tjekkes for titler, overlap og alder."
    default:
      return humanize(warning.code)
  }
}

const notificationDeliveryStates: Record<string, string> = {
  pending: "Afventer",
  delivered: "Leveret",
  failed: "Fejlede",
}

export function notificationDeliveryLabel(state: string): string {
  return notificationDeliveryStates[state] ?? humanize(state)
}

export function notificationDeliveryTone(state: string): Tone {
  if (state === "delivered") return "good"
  if (state === "failed") return "bad"
  return "info"
}

const releaseBlockScopes: Record<string, string> = {
  native_release: "Én udgivelse",
  pack_release: "Sæsonpakke",
}

export function releaseBlockScopeLabel(scope: string): string {
  return releaseBlockScopes[scope] ?? humanize(scope)
}

const supportActionStatuses: Record<string, string> = {
  applied: "Udført",
  undone: "Fortrudt",
  no_change: "Intet at ændre",
  skipped: "Ikke udført",
  failed: "Kunne ikke udføres",
}

export function supportActionStatusLabel(status: string): string {
  return supportActionStatuses[status] ?? humanize(status)
}

export function supportActionStatusTone(status: string): Tone {
  if (status === "applied") return "good"
  if (status === "failed") return "bad"
  if (status === "undone") return "neutral"
  return "warn"
}

const backgroundLaneNames: Record<string, string> = {
  premeasure: "Nattekørsel",
  explore: "Udforskning af udgaver",
  catalog_refresh: "Katalogbygning",
  backup: "Backup",
  notification: "Beskeder",
  cleanup: "Oprydning af databasen",
}

export function backgroundLaneName(id: string): string {
  return backgroundLaneNames[id] ?? humanize(id)
}

const backgroundLaneHelpText: Record<string, string> = {
  premeasure: "Måler og gør titler klar om natten, så de kan afspilles med det samme.",
  explore: "Prøver også udgaver uden dansk spor i navnet, når der ikke er et oplagt valg.",
  catalog_refresh: "Bygger kataloget til Stremio og Nuvio hver nat.",
  backup: "Sikkerhedskopiering kører altid og kan ikke sættes på pause.",
  notification: "Beskeder kører altid og kan ikke sættes på pause.",
  cleanup: "Oprydning i databasen kører altid og kan ikke sættes på pause.",
}

export function backgroundLaneHelp(id: string): string {
  return backgroundLaneHelpText[id] ?? ""
}

export function backgroundLaneStatus(lane: { paused: boolean; pausable: boolean }): string {
  if (!lane.pausable) return "Kører altid"
  return lane.paused ? "Sat på pause" : "Kører"
}
