import { describe, expect, it } from "vitest"

import { supportActionStatusLabel } from "@/i18n"
import { filterSupportTickets, isSupportCategory, supportActionUndoable, supportCategoriesIn, supportCategoryLabels } from "@/lib/support"

describe("problem reports", () => {
  it("names the two automatic report choices in plain Danish", () => {
    expect(supportCategoryLabels.wrong_language).toBe("Forkert sprog")
    expect(supportCategoryLabels.wont_start).toBe("Starter ikke")
  })

  it("only offers one-click undo for an applied automatic ban or failure", () => {
    expect(supportActionUndoable({ kind: "ban_release", status: "applied" })).toBe(true)
    expect(supportActionUndoable({ kind: "fail_release", status: "applied" })).toBe(true)
    expect(supportActionUndoable({ kind: "ban_release", status: "undone" })).toBe(false)
    expect(supportActionUndoable({ kind: "language_check", status: "applied" })).toBe(false)
  })

  it("turns automatic action status codes into Danish", () => {
    expect(supportActionStatusLabel("applied")).toBe("Udført")
    expect(supportActionStatusLabel("undone")).toBe("Fortrudt")
    expect(supportActionStatusLabel("failed")).toBe("Kunne ikke udføres")
  })
})

describe("report filtering", () => {
  const ticket = (id: string, viewer: string, message: string, category: "danish_audio" | "wrong_language" | "wont_start") => ({
    id, viewer, message, category,
  })
  const tickets = [
    ticket("1", "Søren", "Året i filmen er forkert", "danish_audio"),
    ticket("2", "Mette", "Kun engelsk tale i udgaven", "wrong_language"),
    ticket("3", "Øvind", "Den starter ikke på tv'et", "wont_start"),
  ]

  it("searches the report text and the person's name without caring about case", () => {
    expect(filterSupportTickets(tickets, { query: "ENGELSK" }).map((item) => item.id)).toEqual(["2"])
    expect(filterSupportTickets(tickets, { query: "søren" }).map((item) => item.id)).toEqual(["1"])
    expect(filterSupportTickets(tickets, { query: "  øvind  " }).map((item) => item.id)).toEqual(["3"])
  })

  it("handles æ, ø and å in both lowercase and uppercase", () => {
    expect(filterSupportTickets(tickets, { query: "året" }).map((item) => item.id)).toEqual(["1"])
    expect(filterSupportTickets(tickets, { query: "ÅRET" }).map((item) => item.id)).toEqual(["1"])
    expect(filterSupportTickets(tickets, { query: "på" }).map((item) => item.id)).toEqual(["3"])
    expect(filterSupportTickets(tickets, { query: "søren" }).map((item) => item.id)).toEqual(["1"])
  })

  it("filters by category and combines it with the search", () => {
    expect(filterSupportTickets(tickets, { category: "wont_start" }).map((item) => item.id)).toEqual(["3"])
    expect(filterSupportTickets(tickets, { query: "tale", category: "danish_audio" }).map((item) => item.id)).toEqual([])
    expect(filterSupportTickets(tickets, { query: "udgaven", category: "wrong_language" }).map((item) => item.id)).toEqual(["2"])
    expect(filterSupportTickets(tickets, { query: "", category: "" })).toHaveLength(3)
  })

  it("lists the categories the reports actually have and recognises URL values", () => {
    expect(supportCategoriesIn(tickets)).toEqual(["danish_audio", "wrong_language", "wont_start"])
    expect(supportCategoriesIn([])).toEqual([])
    expect(isSupportCategory("wrong_language")).toBe(true)
    expect(isSupportCategory("unknown")).toBe(false)
  })
})
