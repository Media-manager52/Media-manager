import { afterEach, describe, expect, it, vi } from "vitest"

import { formatBytes, formatDate, formatRelative, formatTraffic, formatWeekday, pluralize } from "@/format"

afterEach(() => { vi.unstubAllEnvs() })

describe("format", () => {
  const now = Date.parse("2026-11-03T12:00:00Z")
  it("formats relative times in Danish", () => {
    expect(formatRelative("2026-11-03T11:59:50Z", now)).toBe("lige nu")
    expect(formatRelative("2026-11-03T15:00:00Z", now)).toBe("om 3 timer")
    expect(formatRelative("2026-11-01T12:00:00Z", now)).toBe("i forgårs")
    // Late on Sunday is "i går" all of Monday, also after 36 hours.
    const evening = Date.parse("2026-11-03T20:00:00Z")
    expect(formatRelative("2026-11-02T06:00:00Z", evening)).toBe("i går")
    expect(formatRelative("2026-11-01T22:30:00Z", evening)).toBe("i forgårs")
    expect(formatRelative("2026-11-05T06:00:00Z", evening)).toBe("i overmorgen")
    expect(formatRelative(undefined, now)).toBe("—")
    expect(formatRelative("not a date", now)).toBe("—")
  })

  it("formats sizes and counts", () => {
    expect(formatBytes(0)).toBe("—")
    expect(formatBytes(1536)).toBe("1,5 KB")
    expect(formatBytes(3.4 * 1024 ** 3)).toBe("3,4 GB")
    expect(pluralize(1, "sag", "sager")).toBe("1 sag")
    expect(pluralize(1200, "sag", "sager")).toBe("1.200 sager")
  })

  it("shows Usenet traffic in the units a quota is sold in, and nothing as 0", () => {
    expect(formatTraffic(50_000_000_000)).toBe("50 GB")
    expect(formatTraffic(1_500_000)).toBe("1,5 MB")
    expect(formatTraffic(0)).toBe("0 B")
    expect(formatTraffic(undefined)).toBe("—")
  })

  it("keeps an air date on its own day west of Greenwich", async () => {
    vi.stubEnv("TZ", "America/New_York")
    expect(new Date("2026-11-05T00:00:00Z").getDate()).toBe(4)
    vi.resetModules()
    const west = await import("@/format")
    expect(west.formatDate("2026-11-05T00:00:00Z")).toBe(formatDate("2026-11-05T12:00:00Z"))
    expect(west.formatDate("2026-11-05")).toBe(formatDate("2026-11-05T12:00:00Z"))
    expect(west.formatWeekday("2026-11-05T00:00:00Z")).toBe(formatWeekday("2026-11-05T12:00:00Z"))
    // A real time still belongs to the day it has where the reader is.
    expect(west.formatDate("2026-11-05T02:30:00Z")).toBe(formatDate("2026-11-04T12:00:00Z"))
  })
})
