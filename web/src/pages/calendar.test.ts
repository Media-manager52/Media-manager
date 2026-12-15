import { describe, expect, it } from "vitest"

import { calendarBadge, copenhagenDay } from "@/pages/calendar"
import { premeasureTonightResultText } from "@/i18n"

describe("the calendar badge", () => {
  it("says an episode is coming when its day is ahead and it is not in Plex", () => {
    expect(calendarBadge({ workflow_state: "waiting" }, true).text).toBe("Kommer")
  })

  it("never hides progress, a problem or that an episode is already in Plex", () => {
    expect(calendarBadge({ workflow_state: "plex_confirmed" }, true).text).toBe("I Plex")
    expect(calendarBadge({ workflow_state: "downloading" }, true).text).toBe("Henter")
    expect(calendarBadge({ workflow_state: "needs_attention" }, true).text).toBe("Kræver handling")
  })

  it("shows the real state for today and earlier days", () => {
    expect(calendarBadge({ workflow_state: "waiting" }, false).text).toBe("Venter")
  })
})


describe("Klargør til i aften", () => {
  it("uses Europe/Copenhagen for tonight's date", () => {
    expect(copenhagenDay(new Date("2026-12-15T23:30:00Z"))).toBe("2026-12-16")
  })

  it("shows the plain-Danish queued, already-ready and shield results", () => {
    expect(premeasureTonightResultText({ status: "queued", queued: 2 })).toBe("2 titler sat i gang")
    expect(premeasureTonightResultText({ status: "already_ready", queued: 0 })).toBe("Allerede klar")
    expect(premeasureTonightResultText({ status: "waiting_for_shield", queued: 0 })).toBe("Klargøring venter, mens nogen ser med")
  })
})
