import { createElement, Fragment, type ReactElement } from "react"
import { MemoryRouter } from "react-router"
import { renderToStaticMarkup } from "react-dom/server"
import { describe, expect, it, vi } from "vitest"

import { PageBoundary, PageErrorCard } from "@/components/page-boundary"
import { pageErrorLine, redactErrorText } from "@/lib/redaction"

function mountBoundary(children: unknown, resetKey?: string) {
  const boundary = new PageBoundary({ children: children as never, resetKey })
  boundary.setState = ((update: unknown) => {
    const next = typeof update === "function" ? (update as (state: typeof boundary.state) => Partial<typeof boundary.state>)(boundary.state) : update
    boundary.state = { ...boundary.state, ...(next as Partial<typeof boundary.state>) }
  }) as typeof boundary.setState
  return boundary
}

describe("PageBoundary", () => {
  it("shows the calm Danish card with retry and home link", () => {
    const html = renderToStaticMarkup(createElement(MemoryRouter, null, createElement(PageErrorCard, { onRetry: () => {} })))
    expect(html).toContain("Noget gik galt på denne side")
    expect(html).toContain("Prøv igen")
    expect(html).toContain("Tilbage til forsiden")
    expect(html).toContain('href="/"')
  })

  it("replaces a failed page with the card and remounts the page on retry", () => {
    const boundary = mountBoundary("sideindhold")
    const before = boundary.render() as ReactElement<{ children?: unknown }>
    expect(before.type).toBe(Fragment)

    boundary.state = { ...boundary.state, ...PageBoundary.getDerivedStateFromError() }
    const failed = boundary.render() as ReactElement<{ onRetry: () => void }>
    expect(failed.type).toBe(PageErrorCard)
    expect(renderToStaticMarkup(createElement(MemoryRouter, null, failed))).toContain("Noget gik galt på denne side")

    failed.props.onRetry()
    expect(boundary.state.failed).toBe(false)
    const after = boundary.render() as ReactElement<{ children?: unknown }>
    expect(after.type).toBe(Fragment)
    expect(after.props.children).toBe("sideindhold")
    expect(after.key).not.toBe(before.key)
  })

  it("clears the boundary when navigating to another page", () => {
    const boundary = mountBoundary("sideindhold", "/næste")
    boundary.state = { ...boundary.state, ...PageBoundary.getDerivedStateFromError() }
    boundary.componentDidUpdate({ resetKey: "/fejl" })
    expect(boundary.state.failed).toBe(false)
  })

  it("logs one concise redacted line using the redaction helper", () => {
    const error = new Error(
      "Authorization: Bearer super-secret-token https://alice:hunter2@media.example.test/v/AbCdEfGhIjKlMnOpQrSt1234/manifest.json",
    )
    const spy = vi.spyOn(console, "error").mockImplementation(() => {})
    mountBoundary("x").componentDidCatch(error)
    expect(spy).toHaveBeenCalledTimes(1)
    const line = String(spy.mock.calls[0][0])
    spy.mockRestore()
    expect(line).toBe(pageErrorLine(error))
    expect(line).toMatch(/^\[PageBoundary\] Error: /)
    expect(line).not.toMatch(/\n/)
    for (const secret of ["super-secret-token", "hunter2", "AbCdEfGhIjKlMnOpQrSt1234"]) {
      expect(line).not.toContain(secret)
    }
    expect(line).toContain("[redacted]")
  })
})

describe("redactErrorText", () => {
  it("removes tokens, credentials and personal links in every credential shape", () => {
    const cases = [
      "Authorization: Bearer secret-one",
      "https://user:hunter2@media.example.test/api",
      "https://media.example.test/v/PersonalToken1234567890/manifest.json",
      "stremio://media.example.test/AnotherPersonalToken12345/manifest.json",
      "api failed token=secret-two",
      "password: secret-three",
      "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.signature",
      "long standalone AbCdEfGhIjKlMnOpQrStUv123456",
    ]
    for (const input of cases) {
      const redacted = redactErrorText(input)
      expect(redacted).toContain("[redacted]")
      for (const secret of ["secret-one", "hunter2", "PersonalToken1234567890", "AnotherPersonalToken12345", "secret-two", "secret-three", "signature", "AbCdEfGhIjKlMnOpQrStUv123456"]) {
        expect(redacted).not.toContain(secret)
      }
    }
  })

  it("never logs a full API response body", () => {
    const line = pageErrorLine(new Error('{"data":{"entries":[{"token":"abc"}]}}'))
    expect(line).not.toContain("entries")
    expect(line).toContain("[svar udeladt]")
  })
})
