import { describe, expect, it } from "vitest"

import type { APIAdoptionItem } from "@/api/client"
import { mediaGuess, mediaGuessKey, proposedName, reviewTitleGuesses, seasonVariant, validSeasonVariant } from "@/lib/adoption"

const item = (id: string, relative: string, mediaID?: string) => ({
  id, batch_id: "b", original_relative: relative, media_id: mediaID,
  recognized_companions: [], unknown_companions: [], review_state: "needs_attention", execution_state: "pending",
}) as APIAdoptionItem

describe("mediaGuess for server-side search", () => {
  it("normalizes punctuation so the library search finds the title", () => {
    expect(mediaGuess("Spider.Man.2002.1080p.mkv")).toEqual({ title: "spider man", year: 2002 })
    expect(mediaGuess("Dune (2021)/Dune.2021.mkv")).toEqual({ title: "dune", year: 2021 })
  })
  it("keeps a year out of the title key in different guesses", () => {
    expect(mediaGuessKey({ title: "dune", year: 2021 })).not.toBe(mediaGuessKey({ title: "dune", year: 1984 }))
    expect(mediaGuessKey({ title: "Dune", year: 2021 })).toBe(mediaGuessKey({ title: "dune", year: 2021 }))
  })
})

describe("reviewTitleGuesses", () => {
  it("deduplicates guesses across review rows and skips rows that already have a title", () => {
    const guesses = reviewTitleGuesses([
      item("1", "Dune (2021)/a.mkv"),
      item("2", "Dune (2021)/b.mkv"),
      item("3", "Heat (1995)/c.mkv", "media-1"),
      item("4", "Dune (1984)/d.mkv"),
      item("5", "a.mkv"),
    ])
    expect(guesses).toEqual([{ title: "dune", year: 2021 }, { title: "dune", year: 1984 }])
  })
})

describe("seasonVariant", () => {
  it("reads the season folder and episode name", () => {
    expect(seasonVariant("Show (2020)/Season 3/Show.S03E01.mkv")).toBe("season:03")
    expect(seasonVariant("Show/Sæson 12/e1.mkv")).toBe("season:12")
    expect(seasonVariant("Show.s01e02.mkv")).toBe("season:01")
  })
  it("leaves it empty when unclear or contradictory", () => {
    expect(seasonVariant("Show/e1.mkv")).toBe("")
    expect(seasonVariant("Show/Season 1/Show.S02E01.mkv")).toBe("")
  })
  it("validates what the server accepts", () => {
    expect(validSeasonVariant("season:03")).toBe(true)
    expect(validSeasonVariant("season:3")).toBe(false)
  })
})

describe("proposedName", () => {
  it("keeps a file at its own place in the library", () => {
    expect(proposedName("/libraries/movies", "/libraries/movies", "A (2020)/a.mkv")).toBe("A (2020)/a.mkv")
    expect(proposedName("/libraries/movies/Gamle/2000", "/libraries/movies/", "A (2020)/a.mkv")).toBe("Gamle/2000/A (2020)/a.mkv")
  })
  it("does not treat a similar folder name as inside the library", () => {
    expect(proposedName("/libraries/movies2", "/libraries/movies", "a.mkv")).toBe("a.mkv")
  })
})
