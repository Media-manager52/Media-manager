/** Plain Danish names for the background task types. */
const taskNames: Record<string, string> = {
  "altmount.movie_reinspect_requested": "Tjek en film i AltMount igen",
  "altmount.output_reverify_requested": "Bekræft en fil i AltMount igen",
  "altmount.reconcile_requested": "Afstem med AltMount",
  "altmount.repair_sweep_requested": "Gennemgå AltMount-reparationer",
  "backup.create_requested": "Lav backup",
  "import_list.sync_requested": "Hent lister",
  "library.displaced_remove_requested": "Fjern erstattede filer",
  "library.publish_requested": "Læg filer i biblioteket",
  "library.unmanaged_broken_remove_requested": "Fjern ødelagte filer",
  "plex.confirm_requested": "Bekræft i Plex",
  "plex.displaced_refresh_requested": "Opdater Plex efter udskiftning",
  "plex.scan_requested": "Scan Plex",
  "release.retrieve_requested": "Hent en udgivelse",
  "seerr.reconcile": "Afstem med Seerr",
  "seerr.status_sync_requested": "Send status til Seerr",
  "workflow.discovery_rescan_requested": "Søg efter nye udgivelser",
  "workflow.search_requested": "Søg efter en titel",
  "workflow.transitioned": "Opdater et arbejde",
}

export const taskName = (eventType: string) => taskNames[eventType] ?? eventType
