import { describe, expect, it } from "vitest"

import { stremioAppLink } from "@/components/stremio-addon"

describe("Stremio install link", () => {
  it("opens the manifest in the Stremio app", () => {
    expect(stremioAppLink("https://stremio.example.test/abc/manifest.json")).toBe("stremio://stremio.example.test/abc/manifest.json")
  })
})
