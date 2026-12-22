import { describe, expect, it } from "vitest"

import type { APILibraryRoot } from "@/api/client"
import { checkText, altMountSilent, displaySetupSteps, recommendedText, setupIssues, setupStepDetail, suggestDestination, suggestSourceRoot } from "@/lib/setup"

const root = (plex: string, destination: string, source = "/mnt/altmount"): APILibraryRoot => ({
  id: plex, media_kind: "movie", name: plex, destination_root: destination, plex_visible_root: plex, source_visible_root: source, is_default: false, enabled: true,
})

describe("library folder suggestions", () => {
  it("maps the Plex path the way most existing roots do", () => {
    const roots = [root("/media/Film", "/srv/media/Film"), root("/media/Serier", "/srv/media/Serier"), root("/mnt/media-manager/libraries/movies", "/libraries/movies")]
    expect(suggestDestination(roots, "/media/Film 4K")).toBe("/srv/media/Film 4K")
  })

  it("maps a shared prefix", () => {
    expect(suggestDestination([root("/data/plex/Film", "/library/Film")], "/data/plex/Dokumentar")).toBe("/library/Dokumentar")
  })

  it("keeps the Plex path when nothing is known", () => {
    expect(suggestDestination([], "/media/Film")).toBe("/media/Film")
    expect(suggestDestination([root("/a/x", "/b/y")], "/media/Film")).toBe("/media/Film")
  })

  it("suggests the AltMount folder the existing roots use", () => {
    expect(suggestSourceRoot([])).toBe("/mnt/altmount")
    expect(suggestSourceRoot([root("/a", "/a", "/mnt/nzb"), root("/b", "/b", "/mnt/nzb"), root("/c", "/c")])).toBe("/mnt/nzb")
  })
})

describe("setup texts", () => {
  it("translates known connection checks and keeps unknown ones", () => {
    expect(checkText("Plex answered and shows 4 libraries")).toBe("Plex svarer og har 4 biblioteker.")
    expect(checkText("AltMount answered, but /mnt/altmount is not a folder Media Manager can see")).toContain("/mnt/altmount")
    expect(checkText("something new")).toBe("something new")
    expect(checkText("TMDB accepted the token; title search uses it")).toContain("TMDB godtog")
    expect(checkText("TMDB did not accept the token; use the long \"API Read Access Token\", not the short API key")).toContain("lange")
  })

  it("points a missing TMDB at Connections and names TMDB via Seerr as done", () => {
    expect(setupStepDetail({ id: "metadata", done: false, optional: false, detail: "Add TMDB under Connections for title search, posters and descriptions" })).toContain("Forbindelser")
    expect(setupStepDetail({ id: "metadata", done: true, optional: true, detail: "TMDB via Seerr" })).toBe("TMDB via Seerr")
  })

  it("shows the server's name for done steps and a Danish hint otherwise", () => {
    expect(setupStepDetail({ id: "plex", done: true, optional: false, detail: "Plex hjemme" })).toBe("Plex hjemme")
    expect(setupStepDetail({ id: "indexer", done: true, optional: false, detail: "3 commissioned" })).toBe("3 godkendt")
    expect(setupStepDetail({ id: "indexer", done: false, optional: false, detail: "Add an indexer and commission it" })).toContain("indexer")
    expect(setupStepDetail({ id: "metadata", done: true, optional: true, detail: "Plex" })).toContain("via Plex")
    expect(setupStepDetail({ id: "usenet", done: true, optional: false, detail: "2 news servers" })).toBe("2 servere klar")
    expect(setupStepDetail({ id: "usenet", done: true, optional: false, detail: "1 news servers" })).toBe("1 server klar")
    expect(setupStepDetail({ id: "usenet", done: false, optional: false, detail: "Add your news-server login under Usenet servers" })).toContain("Usenet-servere")
    expect(setupStepDetail({ id: "usenet", done: false, optional: false, detail: "AltMount did not answer; open Usenet servers to check" })).toContain("AltMount svarede ikke")
    expect(setupStepDetail({ id: "seerr", done: false, optional: true, detail: "Seerr is saved; Seerr intake starts after the API restarts with it configured" })).toContain("genstartet")
  })
})

describe("recommendedText", () => {
  it("describes a proposed library in Danish", () => {
    const text = recommendedText({ id: "movie_root", state: "create", name: "Film", root: { media_kind: "movie", name: "Film", destination_root: "/libraries/movies", plex_visible_root: "/data/movies", source_visible_root: "/mnt/altmount", is_default: true, enabled: true } })
    expect(text).toBe("Opretter som standard. Plex-biblioteket \"Film\" i /data/movies; Media Manager lægger filerne i /libraries/movies.")
  })
  it("says why a step cannot be done", () => {
    expect(recommendedText({ id: "series_root", state: "blocked", reason: "no_plex_library" })).toContain("intet seriebibliotek")
    expect(recommendedText({ id: "series_root", state: "create", name: "Serier", creates_plex_library: true, root: { media_kind: "series", name: "Serier", destination_root: "/libraries/tv", plex_visible_root: "/libraries/tv", source_visible_root: "/mnt/altmount", is_default: true, enabled: true } })).toBe("Opretter Plex-biblioteket \"Serier\" (dansk) med mappen /libraries/tv og bruger det som standard; Media Manager lægger filerne i /libraries/tv.")
    expect(recommendedText({ id: "movie_root", state: "blocked", reason: "folder_not_shared", detail: "/data/movies" })).toContain("(/data/movies)")
    expect(recommendedText({ id: "movie_profile", state: "created", name: "Dansk tekst eller tale" })).toBe("Oprettet \"Dansk tekst eller tale\" som standard: kræver danske undertekster eller dansk tale.")
    expect(recommendedText({ id: "movie_profile", state: "exists", name: "Min profil" })).toBe("Findes allerede: Min profil. Den bliver ikke ændret.")
  })
})

describe("setup issues on Status", () => {
  const step = (id: string, done: boolean, detail = "", optional = false) => ({ id, done, optional, detail }) as Parameters<typeof setupIssues>[0][number]

  it("does not call an AltMount that is down a missing Usenet server", () => {
    const silent = step("usenet", false, "AltMount did not answer: connection refused")
    expect(altMountSilent(silent)).toBe(true)
    expect(setupIssues([step("indexer", true), silent])).toEqual(["AltMount svarer ikke (se Indstillinger → Usenet-servere)"])
    expect(setupIssues([step("indexer", false), silent])).toEqual(["AltMount svarer ikke (se Indstillinger → Usenet-servere)", "Opsætningen mangler: Tilføj en indexer"])
    expect(setupIssues([step("usenet", false)])).toEqual(["Opsætningen mangler: Tilføj din Usenet-server"])
  })

  it("says what a missing TMDB key does", () => {
    expect(setupIssues([step("metadata", false, "Add a TMDB token; without it the catalogs in Nuvio and Stremio stay empty")])).toEqual(["Opsætningen mangler: Tilføj en TMDB-nøgle (uden den er rækkerne i Nuvio og Stremio tomme)"])
    expect(setupIssues([step("metadata", false)])).toEqual(["Opsætningen mangler: Søgning, plakater og beskrivelser"])
    expect(setupIssues([step("seerr", false, "", true), step("metadata", true)])).toEqual([])
  })
})

describe("setup checklist", () => {
  const step = (id: string, done: boolean, detail = "") => ({ id, done, optional: false, detail }) as Parameters<typeof displaySetupSteps>[0][number]
  it("shows the four library and profile steps as one", () => {
    const steps = [step("plex", true), step("indexer", false), step("movie_root", true, "Film"), step("series_root", false), step("movie_profile", true, "Dansk"), step("series_profile", false), step("metadata", false)]
    const shown = displaySetupSteps(steps)
    expect(shown.map((entry) => entry.id)).toEqual(["plex", "indexer", "libraries", "metadata"])
    expect(shown[2].done).toBe(false)
    expect(setupStepDetail(shown[2])).toContain("Brug anbefalet opsætning")
  })
  it("is done when all four are done and names what was set up", () => {
    const shown = displaySetupSteps([step("movie_root", true, "Film"), step("series_root", true, "Serier"), step("movie_profile", true, "Dansk"), step("series_profile", true, "Dansk")])
    expect(shown).toEqual([{ id: "libraries", done: true, optional: false, detail: "Film, Serier, Dansk" }])
  })
  it("asks for the address in Nuvio or Stremio, and counts who has one", () => {
    expect(setupStepDetail(step("player", false, "Give each person an address"))).toContain("Lav en adresse til hver person")
    expect(setupStepDetail(step("player", false, "Turn on the Stremio and Nuvio addon"))).toContain("slået fra")
    expect(setupStepDetail(step("player", true, "1 people"))).toBe("1 person har sin egen adresse.")
    expect(setupStepDetail(step("player", true, "4 people"))).toBe("4 personer har deres egen adresse.")
    expect(setupStepDetail(step("player", true, "Shared address"))).toBe("Den fælles adresse er i brug.")
  })
  it("tells a Seerr address that cannot work from one waiting for a restart", () => {
    expect(setupStepDetail(step("seerr", false, "Seerr is saved; Seerr intake starts after the API restarts with it configured"))).toContain("når Media Manager er genstartet")
    expect(setupStepDetail(step("seerr", false, "Seerr is saved with an address that does not start with http:// or https://"))).toContain("Adressen på Seerr skal begynde med http://")
  })
  it("says that the rows are empty without a TMDB key", () => {
    expect(setupStepDetail(step("metadata", false, "Add TMDB under Connections; the catalogs in Nuvio and Stremio stay empty without it"))).toContain("Uden den er alle rækker i Nuvio og Stremio tomme")
  })
})
