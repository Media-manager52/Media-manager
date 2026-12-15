import { createElement, Fragment, type ReactElement, type ReactNode } from "react"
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

function renderInRouter(element: ReactNode): string {
  return renderToStaticMarkup(createElement(MemoryRouter, null, element))
}

/**
 * Stands in for React's error boundary lifecycle while rendering to a string:
 * when a child throws during render the boundary records the failure and is
 * rendered again, exactly as React does after catching.
 */
function renderBoundary(boundary: PageBoundary): { html: string; crashed: unknown } {
  const logged = vi.spyOn(console, "error").mockImplementation(() => {})
  try {
    return { html: renderInRouter(boundary.render() as ReactNode), crashed: undefined }
  } catch (error) {
    boundary.state = { ...boundary.state, ...PageBoundary.getDerivedStateFromError() }
    boundary.componentDidCatch(error)
    return { html: renderInRouter(boundary.render() as ReactNode), crashed: error }
  } finally {
    logged.mockRestore()
  }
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

describe("PageBoundary around a crashing page", () => {
  function CrashingPage(): ReactElement {
    throw new Error("render failed")
  }

  it("shows the Danish fallback instead of a blank page when a page throws while rendering", () => {
    const boundary = mountBoundary(createElement(CrashingPage))
    const { html, crashed } = renderBoundary(boundary)
    expect(crashed).toBeInstanceOf(Error)
    expect(html).not.toBe("")
    expect(html).toContain("Noget gik galt")
  })

  it("re-renders the page on retry and succeeds once the page stops throwing", () => {
    let broken = true
    function FlakyPage(): ReactElement {
      if (broken) throw new Error("render failed")
      return createElement("h1", null, "Bibliotek")
    }
    const boundary = mountBoundary(createElement(FlakyPage))
    const first = renderBoundary(boundary)
    expect(first.crashed).toBeInstanceOf(Error)
    expect(first.html).not.toContain("Bibliotek")

    broken = false
    const fallback = boundary.render() as ReactElement<{ onRetry: () => void }>
    fallback.props.onRetry()

    const second = renderBoundary(boundary)
    expect(second.crashed).toBeUndefined()
    expect(second.html).toContain("Bibliotek")
    expect(second.html).not.toContain("Noget gik galt")
  })

  it("keeps the page crash inside the page area so the navigation around it stays usable", () => {
    const boundary = mountBoundary(createElement(CrashingPage))
    renderBoundary(boundary)
    const html = renderInRouter(
      createElement(
        "div",
        null,
        createElement(
          "nav",
          { "aria-label": "Hovedmenu" },
          createElement("a", { href: "/system" }, "System"),
        ),
        createElement("main", null, boundary.render() as ReactNode),
      ),
    )
    expect(html).toContain('href="/system"')
    expect(html).toContain("Hovedmenu")
    expect(html).toContain("Noget gik galt")
    expect(html.indexOf("Hovedmenu")).toBeLessThan(html.indexOf("Noget gik galt"))
  })

  it("never shows the raw error message or stack trace to the owner", () => {
    const withStack = Object.assign(new Error("Cannot read properties of undefined (reading 'entries')"), {
      stack: "Error: Cannot read properties of undefined (reading 'entries')\n    at FejlPage (web/src/pages/errors.tsx:42:17)",
    })
    const thrownValues: unknown[] = [
      withStack,
      "TypeError: boom at https://alice:hunter2@media.example.test/api?token=secret-value",
    ]
    const leaks = [
      "Cannot read properties",
      "reading 'entries'",
      "errors.tsx",
      "at FejlPage",
      "hunter2",
      "secret-value",
      "TypeError: boom",
    ]
    for (const thrown of thrownValues) {
      const boundary = mountBoundary(createElement(() => { throw thrown }))
      const { html, crashed } = renderBoundary(boundary)
      expect(crashed).toBeDefined()
      expect(html).toContain("Noget gik galt")
      for (const leak of leaks) expect(html).not.toContain(leak)
      expect(html).not.toMatch(/\bat \S+:\d+:\d+/)
    }
  })

  it("announces the fallback to screen readers and offers a keyboard-focusable retry button", () => {
    const boundary = mountBoundary(createElement(CrashingPage))
    const { html } = renderBoundary(boundary)

    // Announced: the card is either an alert or a live region.
    const announced = html.includes('role="alert"')
      || html.includes('aria-live="assertive"')
      || html.includes('aria-live="polite"')
    expect(announced).toBe(true)

    const start = html.indexOf("<button")
    const button = html.slice(start, html.indexOf("</button>") + "</button>".length)
    const openingTag = button.slice(0, button.indexOf(">") + 1)
    // Split the opening tag on spaces: real attributes stay whole, and the
    // Tailwind class value contributes tokens like `disabled:cursor-not-allowed`.
    const attributes = openingTag.slice("<button".length, -1).split(" ").filter((token) => token.trim() !== "")
    expect(button).toContain("Prøv igen")
    // A real `disabled` attribute, not the `disabled:` Tailwind variant in class.
    expect(attributes.some((token) => token === "disabled" || token.startsWith("disabled="))).toBe(false)
    expect(attributes).not.toContain('tabindex="-1"')
    expect(attributes).not.toContain('aria-hidden="true"')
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
