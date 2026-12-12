import { describe, expect, it } from "vitest"

import type { APIRequest } from "@/api/client"
import { attentionLabel, errorMessage, stateLabel, stateTone } from "@/i18n"
import { requestLifecycleTone, requestMatchesFilter } from "@/lib/media-manager-requests"

function req(lifecycle: string): APIRequest {
  return {
    id: "req-1",
    request_id: "1",
    seerr_instance_id: "seerr-1",
    media_kind: "movie",
    title: "Eksempel",
    seerr_state: "2",
    workflow_count: 1,
    confirmed_count: 0,
    attention_count: 0,
    season_count: 0,
    available_seasons: 0,
    lifecycle,
    updated_at: "2026-12-12T10:00:00Z",
  }
}

describe("media-manager-requests and i18n lifecycle states", () => {
  it("classifies downloading as active and pending as attention", () => {
    expect(requestMatchesFilter(req("downloading"), "active")).toBe(true)
    expect(requestLifecycleTone("downloading")).toBe("info")
    expect(requestMatchesFilter(req("pending"), "attention")).toBe(true)
    expect(requestLifecycleTone("pending")).toBe("warn")
    expect(stateLabel("pending")).toBe("Afventer godkendelse")
    expect(stateTone("pending")).toBe("warn")
  })

  it("maps quality_policy_changed and commission_required to Danish", () => {
    expect(attentionLabel("quality_policy_changed")).toBe("Kvalitetsprofilen blev ændret")
    expect(errorMessage({ code: "commission_required", message: "raw" })).toContain("godkendes igen")
  })
})
