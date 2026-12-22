import { ApiError } from "@/api/client"
import { readdirSync, readFileSync } from "node:fs"
import { join } from "node:path"
import { fileURLToPath } from "node:url"
import { describe, expect, it } from "vitest"

import { actionLabel, activityActorLabel, activityLabel, attentionLabel, catalogFailureText, catalogLintRowLabel, catalogLintSummary, catalogLintWarningText, componentOutcomeLabel, errorMessage, humanize, indexerROIAmbiguousNameHint, indexerROIVerdictLabel, indexerROIVerdictTone, notificationDeliveryLabel, notificationDeliveryTone, premeasureTonightResultText, queueEventLabel, releaseBlockScopeLabel, repairReasonLabel, stateLabel, stateTone, translateDetail, workflowDisplayState } from "@/i18n"

describe("labels", () => {
  it("translates known workflow states and keeps unknown codes readable", () => {
    expect(stateLabel("plex_confirmed")).toBe("I Plex")
    expect(stateLabel("needs_attention")).toBe("Kræver handling")
    expect(stateLabel("brand_new_state")).toBe("Brand new state")
    expect(stateLabel(undefined)).toBe("Ukendt")
  })

  it("never shows a confirmed state as anything but good", () => {
    expect(stateTone("plex_confirmed")).toBe("good")
    expect(stateTone("needs_attention")).toBe("warn")
    expect(stateTone("waiting")).toBe("neutral")
  })

  it("names attention codes and actions in Danish", () => {
    expect(attentionLabel("duplicate_package_no_alternate")).toContain("intet alternativ")
    expect(attentionLabel("")).toBe("")
    expect(actionLabel("reconcile_altmount").label).toBe("Tjek AltMount igen")
    expect(actionLabel("future_action").label).toBe("Future action")
    expect(humanize("a_b")).toBe("A b")
  })

  it("gives every indexer return verdict a plain Danish label", () => {
    expect(indexerROIVerdictLabel("giver_meget")).toBe("Giver meget")
    expect(indexerROIVerdictLabel("giver_lidt")).toBe("Giver lidt")
    expect(indexerROIVerdictLabel("bruger_kun_forespoergsler")).toBe("Bruger kun forespørgsler")
    expect(indexerROIVerdictLabel("ingen_data")).toBe("Ingen data endnu")
    expect(indexerROIVerdictTone("giver_meget")).toBe("good")
    expect(indexerROIVerdictTone("bruger_kun_forespoergsler")).toBe("warn")
    expect(indexerROIAmbiguousNameHint).toBe("Navnet deles med en anden indexer, så seer- og fejltal ikke kan fordeles.")
  })
})

describe("translateDetail", () => {
  it("translates the common waiting explanations and keeps numbers", () => {
    expect(translateDetail("All 4 acquisition slots in this round were used. Scheduled discovery will wait for a newly observed eligible release; opening another round requires the owner."))
      .toBe("Alle 4 forsøg i runden er brugt. Media Manager holder øje med nye udgivelser. En ny runde kan starte af sig selv, når der findes en ny udgivelse, der passer til titlen; du kan også selv starte den.")
    expect(translateDetail("All 2 acquisition slots in this round were used. Scheduled discovery will wait for a newly observed eligible release; another round is opened by the owner, or for a new upload that fits this title when automatic rounds are on."))
      .toBe("Alle 2 forsøg i runden er brugt. Media Manager holder øje med nye udgivelser. En ny runde kan starte af sig selv, når der findes en ny udgivelse, der passer til titlen; du kan også selv starte den.")
    expect(translateDetail("All 3 acquisition slots in this round were used. Scheduled discovery will wait for a newly observed eligible release; when automatic rounds are on another round opens once one is found, otherwise the owner opens it."))
      .toBe("Alle 3 forsøg i runden er brugt. Media Manager holder øje med nye udgivelser. En ny runde kan starte af sig selv, når der findes en ny udgivelse, der passer til titlen; du kan også selv starte den.")
    expect(translateDetail("no eligible release yet")).toBe("Ingen egnet udgivelse fundet endnu.")
    expect(translateDetail("movie release contains only Blu-ray or DVD disc streams, no playable media file")).toBe("Udgivelsen er en hel Blu-ray- eller DVD-disk uden en afspillelig videofil.")
    expect(translateDetail("movie release contains no playable media file")).toBe("Udgivelsen indeholder ingen afspillelig videofil.")
    expect(translateDetail("release is an untouched Blu-ray or DVD disc, which never holds one playable media file")).toBe("Udgivelsen er en hel Blu-ray- eller DVD-disk, og den kan aldrig blive til én afspillelig fil.")
  })

  it("translates the most common attention explanations and keeps file names and counts", () => {
    expect(translateDetail("8 failed outputs are retained (limit 8); owner storage review is required before another NZB request."))
      .toBe("8 fejlede downloads er gemt (grænse 8). Ryd op i lageret, før der hentes igen.")
    expect(translateDetail("bounded media-info inspection failed for Show.S01E02.mkv: media-info probe failed"))
      .toBe("Filen kunne ikke undersøges (media-info fejlede): Show.S01E02.mkv")
    expect(translateDetail("The next eligible release resolved to an exact package already submitted in this workflow, and no unexcluded eligible candidate remains."))
      .toMatch(/^Den næste egnede udgivelse/)
    expect(translateDetail("AltMount reported completion, but its read-only output was still unavailable after five minutes. Verify the shared-folder mount before retrying."))
      .toMatch(/^AltMount meldte færdig/)
  })

  it("shows unknown server text unchanged, so no detail is lost", () => {
    expect(translateDetail("bounded media-info inspection failed for x.mkv")).toBe("bounded media-info inspection failed for x.mkv")
    expect(translateDetail(undefined)).toBe("")
  })
})

describe("workflowDisplayState", () => {
  it("shows a season whose every episode is in Plex as in Plex", () => {
    expect(workflowDisplayState({ state: "waiting", covered_by_episodes: true })).toBe("plex_confirmed")
    expect(workflowDisplayState({ state: "waiting" })).toBe("waiting")
    expect(workflowDisplayState({ state: "needs_attention", covered_by_episodes: true })).toBe("needs_attention")
  })
})

describe("release exclusion reasons", () => {
  it("are shown in Danish", () => {
    expect(translateDetail("exact NZB package was already submitted in this workflow")).toBe("Præcis samme pakke er allerede prøvet i dette arbejde.")
    expect(translateDetail("selected release NZB access was rejected after one bounded request (newznab_http_403)")).toBe("Indexeren afviste adgang til NZB-filen (newznab_http_403).")
  })

  it("name the real season-pack problem", () => {
    expect(translateDetail("season pack is incomplete; 2 expected episodes are missing")).toBe("Sæsonpakken er ufuldstændig; 2 afsnit mangler.")
    expect(translateDetail("season pack is needs_review; first problem: duplicate (S01E02) and 1 more")).toBe("Sæsonpakken skal tjekkes; første problem: et afsnit findes mere end én gang (S01E02) og 1 til.")
    // Older rows said "0 expected episodes are missing" for a pack held for review.
    expect(translateDetail("season pack is needs_review; 0 expected episodes are missing")).toBe("Sæsonpakken skal tjekkes.")
  })
})

describe("errorMessage", () => {
  it("shows common server errors in Danish and keeps the rest", () => {
    expect(errorMessage(new ApiError("Database is unavailable", 503, "database_unavailable"))).toBe("Databasen svarer ikke lige nu. Prøv igen om lidt.")
    expect(errorMessage(new ApiError("a very specific reason", 409, "some_new_code"))).toBe("a very specific reason")
    expect(errorMessage(new TypeError("Failed to fetch"))).toBe("Media Manager kunne ikke nås. Tjek forbindelsen, og prøv igen.")
    expect(errorMessage("plain")).toBe("plain")
  })

  it("translates the most common waiting reason", () => {
    expect(translateDetail("Releases were observed but none satisfied the required release evidence; a paced retry is scheduled.")).toContain("ingen opfylder profilens krav")
    expect(translateDetail("Four candidates failed NZB retrieval in this round; owner review is required. Submission slots were not consumed by these failures.")).toMatch(/^Fire udgivelser/)
  })
})

describe("API error codes", () => {
  const walk = (dir: string): string[] =>
    readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
      const path = join(dir, entry.name)
      if (entry.isDirectory()) return walk(path)
      return entry.name.endsWith(".go") && !entry.name.endsWith("_test.go") ? [path] : []
    })

  const sourceCodes = (): Set<string> => {
    const root = fileURLToPath(new URL("../../internal/", import.meta.url))
    const codes = new Set<string>()
    const add = (pattern: RegExp) => {
      for (const file of [...walk(join(root, "httpapi")), ...walk(join(root, "postgres"))]) {
        const source = readFileSync(file, "utf8")
        for (const match of source.matchAll(pattern)) codes.add(match[1])
      }
    }
    add(/writeError(?:Hint)?\([^,]+,\s*[^,]+,\s*"([a-z0-9_]+)"/g)
    add(/writeConflict\([^,]+,\s*[^,]+,\s*"([a-z0-9_]+)"/g)
    add(/(?:dbcore\.)?[Rr]efuse\(\s*"([a-z0-9_]+)"/g)
    add(/\{\s*postgres\.Err\w+,\s*"([a-z0-9_]+)"/g)
    add(/return \d+,\s*"([a-z0-9_]+)",\s*"/g)
    add(/queueWorkflowAction\([^,]+,[^,]+,[^,]+,\s*"([a-z0-9_]+)"/g)
    return codes
  }

  it("has Danish text for every API error code the server can send", () => {
    const codes = sourceCodes()
    expect(codes.size).toBeGreaterThan(200)
    const missing = [...codes].filter((code) => errorMessage(new ApiError("server message", 500, code)) === "server message").sort()
    expect(missing).toEqual([])
  })
})

describe("the texts a full walk of the site found in English", () => {
  it("translates repair details and keeps the facts", () => {
    expect(translateDetail("replacement confirmed in Plex; the old file was retired")).toBe("Erstatningen er bekræftet i Plex, og den gamle fil er fjernet.")
    expect(translateDetail("replacement confirmed in Plex; the old symlink was removed")).toBe("Erstatningen er bekræftet i Plex, og den gamle fil er fjernet.")
    expect(translateDetail("the file has no da audio track; a dubbed replacement is being acquired")).toBe("Filen har ikke dansk tale. Media Manager henter en udgave med dansk tale.")
    expect(translateDetail("season 3 episode 7 could not be verified: Plex and TMDB disagree on the episode (numbering differs)")).toBe("Sæson 3 afsnit 7 kunne ikke bekræftes, fordi Plex og TMDB nummererer afsnittene forskelligt.")
    expect(translateDetail("Plex has no single item at /media/Serier/A/a.mkv")).toBe("Plex har ikke ét bestemt emne for filen: /media/Serier/A/a.mkv")
    expect(translateDetail("AltMount no longer has the published file (its Usenet articles went missing); a replacement is being acquired")).toContain("forsvundet hos Usenet")
  })

  it("labels activity, queue, indexer answers and repair reasons", () => {
    expect(attentionLabel("duplicate_package_skip_limit")).toBe("Samme pakke dukkede op for mange gange")
    expect(activityLabel("library.repair_opened")).toBe("Reparation startet")
    expect(activityLabel("workflow.queued")).toBe("Status: Henter")
    expect(activityLabel("workflow.created")).toBe("Arbejde oprettet")
    expect(activityLabel("future.thing_done")).toBe("Future thing done")
    expect(activityActorLabel("owner")).toBe("Dig")
    expect(activityActorLabel("robot_two")).toBe("Robot two")
    expect(queueEventLabel("release.retrieve_requested")).toBe("Hentning af NZB")
    expect(queueEventLabel("future.event")).toBe("Future event")
    expect(componentOutcomeLabel("no_results")).toBe("OK")
    expect(componentOutcomeLabel("success")).toBe("OK")
    expect(repairReasonLabel("missing_required_audio")).toBe("Mangler dansk tale")
    expect(repairReasonLabel("something_new")).toBe("Something new")
  })

  it("labels notification deliveries, activity events and release blocks in Danish", () => {
    expect(notificationDeliveryLabel("pending")).toBe("Afventer")
    expect(notificationDeliveryLabel("delivered")).toBe("Leveret")
    expect(notificationDeliveryLabel("failed")).toBe("Fejlede")
    expect(notificationDeliveryLabel("future_state")).toBe("Future state")
    expect(notificationDeliveryTone("delivered")).toBe("good")
    expect(notificationDeliveryTone("failed")).toBe("bad")
    expect(notificationDeliveryTone("pending")).toBe("info")
    expect(releaseBlockScopeLabel("native_release")).toBe("Én udgivelse")
    expect(releaseBlockScopeLabel("pack_release")).toBe("Sæsonpakke")
    expect(releaseBlockScopeLabel("something_new")).toBe("Something new")
    expect(activityLabel("backup.failed")).toBe("Backup fejlede")
    expect(activityLabel("adoption.execution_failed")).toBe("Overtagelse fejlede")
    expect(activityLabel("subtitle.output_reverification_failed")).toBe("Sprogkontrol fejlede")
    expect(activityLabel("release.unblocked")).toBe("Blokering fjernet")
    expect(activityLabel("workflow.published_release_rejected")).toBe("Udgivelse kasseret")
  })
})

describe("catalog linter wording", () => {
  const row = (id: string, name: string, library = "Film") => ({ id, name, library })

  it("summarises the warning count in Danish", () => {
    expect(catalogLintSummary(0)).toBe("Ingen advarsler")
    expect(catalogLintSummary(1)).toBe("1 advarsel")
    expect(catalogLintSummary(3)).toBe("3 advarsler")
  })

  it("names the affected rows in plain Danish", () => {
    expect(catalogLintRowLabel(row("a", "Populære"))).toBe("Film · Populære")
    expect(catalogLintRowLabel(row("a", "Film · Populære"))).toBe("Film · Populære")
    expect(catalogLintWarningText({ code: "catalog_rows_overlap", rows: [row("a", "Populære"), row("b", "Nye")], percent: 75 }))
      .toBe('Rækkerne "Film · Populære" og "Film · Nye" viser næsten de samme titler (75 % af titlerne går igen).')
    expect(catalogLintWarningText({ code: "catalog_row_empty", rows: [row("a", "Tom")] }))
      .toBe('Rækken "Film · Tom" er tom og viser ingen titler endnu.')
    expect(catalogLintWarningText({ code: "catalog_row_too_few", rows: [row("a", "Kort")], count: 3, limit: 5 }))
      .toBe('Rækken "Film · Kort" viser kun 3 titler (færre end 5).')
    expect(catalogLintWarningText({ code: "catalog_row_duplicate_name", rows: [row("a", "Populære"), row("b", "Populære")], count: 2 }))
      .toBe('Biblioteket "Film" har 2 rækker med samme navn: "Populære".')
    expect(catalogLintWarningText({ code: "catalog_kids_talk_soap", rows: [row("a", "Populære", "Børnefilm")], count: 1, titles: ["The Tonight Show"] }))
      .toBe('Rækken "Børnefilm · Populære" indeholder 1 titel, der er talkshow eller sæbeopera (fx "The Tonight Show").')
    expect(catalogLintWarningText({ code: "catalog_kids_age_above_limit", rows: [row("a", "Populære", "Børnefilm")], count: 2, age_limit: 7, titles: ["Otte", "Ti"] }))
      .toBe('Rækken "Børnefilm · Populære" indeholder 2 titler over aldersgrænsen på 7 år (fx "Otte", "Ti").')
    expect(catalogLintWarningText({ code: "something_new", rows: [] })).toBe("Something new")
  })
})

describe("why a catalog build failed", () => {
  const log = (line: string) => ["== 22-12-2026 03:45 main ==", "Henter rækker", line, "exit status 1"]
  it("names what the owner can act on", () => {
    expect(catalogFailureText(log('RuntimeError: HTTP 401: {"status_code":7,"status_message":"Invalid API key: You must be granted a valid key.","success":false}'))).toContain("Ret den under Forbindelser")
    expect(catalogFailureText(log("urllib.error.URLError: <urlopen error [Errno 111] Connection refused>"))).toBe("TMDB kunne ikke nås.")
    expect(catalogFailureText(log("OSError: [Errno 28] No space left on device"))).toContain("ikke mere plads")
  })
  it("reads only the newest build, and says nothing when the log does not", () => {
    expect(catalogFailureText([...log("RuntimeError: HTTP 401: {}"), "== 23-12-2026 03:45 main ==", "exit status 1"])).toBe("")
    expect(catalogFailureText([])).toBe("")
  })
})

describe("the button that prepares tonight's episodes", () => {
  it("tells nothing on tonight from everything ready", () => {
    expect(premeasureTonightResultText({ status: "nothing_tonight", queued: 0 })).toContain("sendes i aften")
    expect(premeasureTonightResultText({ status: "already_ready", queued: 0 })).toBe("Allerede klar")
  })
})
