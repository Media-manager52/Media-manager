const credentialMarkers = [
  "authorization:", "cookie:", "x-plex-token:", "x-plex-token=", "x-api-key:", "api-key:",
  "api_key=", "apikey=", "apikey:", "token=", "token:", "secret=", "secret:", "password=",
  "password:", "passphrase=", "bearer ",
]

function redactURLs(text: string): string {
  return text.replace(/\b(?:https?|stremio):\/\/[^\s"'<>]+/g, (raw) => {
    const trailing = raw.match(/[),.;:]+$/)?.[0] ?? ""
    const url = trailing ? raw.slice(0, -trailing.length) : raw
    try {
      const parsed = new URL(url)
      if (parsed.username || parsed.password) {
        parsed.username = "[redacted]"
        parsed.password = ""
      }
      parsed.pathname = parsed.pathname
        .split("/")
        .map((segment) => (segment.length >= 16 ? "[redacted]" : segment))
        .join("/")
      for (const key of [...parsed.searchParams.keys()]) {
        const value = parsed.searchParams.get(key) ?? ""
        if (value.length >= 8 || /token|key|secret|pass|code|auth/i.test(key)) parsed.searchParams.set(key, "[redacted]")
      }
      if (parsed.hash) parsed.hash = "#[redacted]"
      return parsed.toString().replace(/%5Bredacted%5D|%5bredacted%5d/g, "[redacted]") + trailing
    } catch {
      return raw
    }
  })
}

/** Removes credentials, personal links and long tokens from text that may be logged. */
export function redactErrorText(value: string): string {
  return value
    .split(/\r?\n/)
    .map((line) => {
      let out = line.replace(/:\/\/[^/\s:@]+:[^/\s@]+@/g, "://[redacted]@")
      out = redactURLs(out)
      const lower = out.toLowerCase()
      let earliest = -1
      for (const marker of credentialMarkers) {
        const position = lower.indexOf(marker)
        if (position >= 0) {
          const cut = position + marker.length
          if (earliest < 0 || cut < earliest) earliest = cut
        }
      }
      if (earliest >= 0) out = `${out.slice(0, earliest)} [redacted]`
      out = out.replace(/\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\b/g, "[redacted]")
      out = out.replace(/\b(?=[A-Za-z0-9_-]*\d)(?=[A-Za-z0-9_-]*[A-Za-z])[A-Za-z0-9_-]{24,}\b/g, "[redacted]")
      return out
    })
    .join(" ")
}

/** One short console line for a page render error, safe to paste into a report. */
export function pageErrorLine(error: unknown): string {
  const rawName = error instanceof Error && error.name ? error.name : "Error"
  let message = error instanceof Error ? error.message : typeof error === "string" ? error : ""
  const trimmed = message.trim()
  if (/^[[{]/.test(trimmed) || /"(?:data|error|token|access_token)"\s*:/.test(trimmed)) message = "[svar udeladt]"
  const name = redactErrorText(rawName).replace(/\s+/g, " ").trim() || "Error"
  const clean = redactErrorText(message).replace(/\s+/g, " ").trim()
  const line = clean ? `[PageBoundary] ${name}: ${clean}` : `[PageBoundary] ${name}`
  return line.length > 240 ? `${line.slice(0, 237)}...` : line
}
