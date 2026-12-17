import { createElement } from "react"
import { MemoryRouter } from "react-router"
import { renderToStaticMarkup } from "react-dom/server"
import { describe, expect, it } from "vitest"

import { Badge, Button, Card, CardHeader, Dialog, Empty, KeyValue, PageHeader, PillNav, Progress, Segmented, Switch } from "@/components/ui"
import { ToastProvider } from "@/components/toast"

describe("ui primitives", () => {
  it("keeps button busy and disabled behaviour", () => {
    const busy = renderToStaticMarkup(createElement(Button, { busy: true }, "Gem"))
    expect(busy).toContain("disabled")
    expect(busy).toContain("aria-busy=\"true\"")
    expect(busy).toContain("animate-spin")
    expect(busy).toContain("bg-surface")
    const danger = renderToStaticMarkup(createElement(Button, { variant: "danger" }, "Slet"))
    expect(danger).toContain("bg-bad-soft")
    expect(danger).toContain("rounded-[10px]")
  })

  it("renders badges with tone backgrounds and card header layout", () => {
    expect(renderToStaticMarkup(createElement(Badge, { tone: "good", children: "OK" }))).toContain("bg-good-soft")
    expect(renderToStaticMarkup(createElement(Badge, { tone: "info", children: "Info" }))).toContain("bg-accent-soft")
    const header = renderToStaticMarkup(createElement(CardHeader, { title: "Titel", description: "Tekst" }))
    expect(header).toContain("px-[22px] pt-[18px]")
    expect(header).toContain("text-[12.5px]")
    const card = renderToStaticMarkup(createElement(Card, null, "Indhold"))
    expect(card).toContain("rounded-[16px]")
  })

  it("renders page header title, eyebrow and description", () => {
    const html = renderToStaticMarkup(createElement(PageHeader, { title: "Forside", eyebrow: "I dag", description: "Hej" }))
    expect(html).toContain("<h1")
    expect(html).toContain("var(--serif)")
    expect(html).toContain("tracking-[0.15em]")
  })

  it("renders accessible segmented, switch, progress and dialog markup", () => {
    const seg = renderToStaticMarkup(createElement(Segmented, { value: "a", options: [{ value: "a", label: "A", count: 2 }, { value: "b", label: "B" }], onChange: () => {}, label: "Filter" }))
    expect(seg).toContain('role="radiogroup"')
    expect(seg).toContain('role="radio"')
    expect(seg).toContain('aria-checked="true"')
    expect(seg).toContain('tabindex="0"')
    expect(seg).toContain('tabindex="-1"')
    expect(seg).toContain("rounded-[10px]")

    const sw = renderToStaticMarkup(createElement(Switch, { checked: true, onChange: () => {}, labelledBy: "x" }))
    expect(sw).toContain('role="switch"')
    expect(sw).toContain('aria-checked="true"')
    expect(sw).toContain("w-[42px]")

    const progress = renderToStaticMarkup(createElement(Progress, { value: 5, max: 10, label: "Fremdrift" }))
    expect(progress).toContain('role="progressbar"')
    expect(progress).toContain('aria-valuenow="5"')

    const dialog = renderToStaticMarkup(createElement(Dialog, { open: false, onClose: () => {}, title: "Bekræft", children: "Tekst" }))
    expect(dialog).toContain("<dialog")
    expect(dialog).toContain('aria-labelledby')
    expect(dialog).toContain('aria-label="Luk"')
    expect(dialog).toContain("shadow-lift")
  })

  it("renders empty, key value and underline pill nav", () => {
    expect(renderToStaticMarkup(createElement(Empty, { title: "Tomt", children: "Intet her" }))).toContain("Tomt")
    expect(renderToStaticMarkup(createElement(KeyValue, { items: [["Nøgle", "Værdi"]] }))).toContain("Nøgle")
    const nav = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(PillNav, { label: "Faner", items: [{ to: "/a", label: "Første" }, { to: "/b", label: "Anden" }] })))
    expect(nav).toContain('aria-label="Faner"')
    expect(nav).toContain("border-b border-line")
    expect(nav).toContain("Første")
  })

  it("renders the toast provider without toasts", () => {
    const html = renderToStaticMarkup(createElement(ToastProvider, null, createElement("p", null, "Side")))
    expect(html).toContain("Side")
  })
})
