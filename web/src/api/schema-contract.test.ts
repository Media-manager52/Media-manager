import { describe, expect, it } from "vitest"

import type { paths } from "@/api/schema"

type MediaQuery = NonNullable<paths["/api/v1/media"]["get"]["parameters"]["query"]>
type PlaybackQuery = NonNullable<paths["/api/v1/system/playback"]["get"]["parameters"]["query"]>

describe("generated OpenAPI schema", () => {
  it("documents the query parameters used by the web client", () => {
    const mediaQuery: MediaQuery = { q: "broen", limit: 6, offset: 0 }
    const playbackQuery: PlaybackQuery = { days: 30 }
    expect(mediaQuery.q).toBe("broen")
    expect(playbackQuery.days).toBe(30)
  })
})
