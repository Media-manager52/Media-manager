// Production static server for the Media Manager web UI.
//
// No dependencies: it serves the built files in ./dist, falls back to
// index.html for client routes, and sets strict security headers. The API is
// a separate service; the public edge routes /api there, so this server never
// proxies, stores or sees credentials.
import { createReadStream } from "node:fs"
import { stat } from "node:fs/promises"
import { createServer } from "node:http"
import { pipeline } from "node:stream"
import { createGzip } from "node:zlib"
import { extname, join, normalize, relative, sep } from "node:path"
import { fileURLToPath } from "node:url"

const root = join(fileURLToPath(new URL(".", import.meta.url)), "dist")
const port = Number(process.env.PORT ?? 3000)
const host = process.env.HOST ?? "0.0.0.0"

const types = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".webp": "image/webp",
  ".ico": "image/x-icon",
  ".json": "application/json",
  ".woff2": "font/woff2",
  ".txt": "text/plain; charset=utf-8",
}

// Artwork comes from TMDB/Plex image hosts; everything else is same-origin.
export const contentSecurityPolicy = [
  "default-src 'self'",
  "script-src 'self'",
  "style-src 'self' 'unsafe-inline'",
  "img-src 'self' data: https://image.tmdb.org https://artworks.thetvdb.com https://*.thetvdb.com https://us.simkl.in https://images.metahub.space https://r2.thesportsdb.com https://www.thesportsdb.com",
  "font-src 'self'",
  "connect-src 'self'",
  "frame-ancestors 'none'",
  "base-uri 'none'",
  "form-action 'self'",
  "object-src 'none'",
].join("; ")

const baseHeaders = {
  "Content-Security-Policy": contentSecurityPolicy,
  "X-Content-Type-Options": "nosniff",
  "Referrer-Policy": "no-referrer",
  "Cross-Origin-Opener-Policy": "same-origin",
  "Permissions-Policy": "camera=(), microphone=(), geolocation=()",
}

const apiPrefixes = ["/api/", "/health/", "/radarr/", "/sonarr/", "/radarr4k/", "/sonarr4k/"]

function isAPIPath(urlPath) {
  for (const prefix of apiPrefixes) {
    if (urlPath.startsWith(prefix) || urlPath === prefix.slice(0, -1)) return true
  }
  return false
}

function compressibleType(contentType) {
  return ["text/", "application/json", "image/svg+xml"].some((prefix) => contentType.startsWith(prefix))
}

function acceptsGzip(header) {
  for (const part of String(header ?? "").split(",")) {
    const [rawEncoding, ...params] = part.trim().split(";")
    if (rawEncoding.trim().toLowerCase() !== "gzip") continue
    for (const param of params) {
      const [name, value] = param.trim().split("=")
      if (name?.toLowerCase() === "q") {
        const quality = Number(value)
        return Number.isFinite(quality) && quality > 0
      }
    }
    return true
  }
  return false
}

function etagMatches(header, etag) {
  const value = String(header ?? "").trim()
  if (!value) return false
  if (value === "*") return true
  const want = etag.replace(/^W\//, "")
  return value.split(",").some((candidate) => candidate.trim().replace(/^W\//, "") === want)
}

async function resolveFile(urlPath) {
  let decoded
  try {
    decoded = decodeURIComponent(urlPath)
  } catch {
    return null
  }
  const candidate = normalize(join(root, decoded))
  if (candidate !== root && !candidate.startsWith(root + sep)) return null
  try {
    const info = await stat(candidate)
    if (info.isFile()) return { path: candidate, relative: relative(root, candidate).split(sep).join("/"), size: info.size, mtimeMs: info.mtimeMs }
  } catch { /* not a file: client route */ }
  return null
}

export function createWebServer() {
  return createServer(async (request, response) => {
    if (request.method !== "GET" && request.method !== "HEAD") {
      response.writeHead(405, { ...baseHeaders, Allow: "GET, HEAD" })
      response.end()
      return
    }
    let urlPath
    try {
      urlPath = new URL(request.url ?? "/", "http://localhost").pathname
    } catch {
      response.writeHead(400, { ...baseHeaders, "Content-Type": "text/plain; charset=utf-8" })
      response.end("Bad request")
      return
    }
    if (isAPIPath(urlPath)) {
      // These belong to the API service; answering here would hide a routing mistake.
      response.writeHead(404, { ...baseHeaders, "Content-Type": "application/json" })
      response.end('{"error":{"code":"not_found","message":"The API is served by the API service."}}')
      return
    }
    let file = await resolveFile(urlPath)
    const isAsset = Boolean(file) && file.relative.startsWith("assets/")
    if (!file) {
      // Unknown file-like paths are a real 404; everything else is a client route.
      if (extname(urlPath) !== "") {
        response.writeHead(404, { ...baseHeaders, "Content-Type": "text/plain; charset=utf-8" })
        response.end("Not found")
        return
      }
      file = await resolveFile("/index.html")
      if (!file) {
        response.writeHead(503, baseHeaders)
        response.end("UI build missing")
        return
      }
    }
    const contentType = types[extname(file.path)] ?? "application/octet-stream"
    const etag = `W/"${file.size.toString(16)}-${Math.trunc(file.mtimeMs).toString(16)}"`
    const compressible = file.size >= 1024 && compressibleType(contentType)
    const headers = {
      ...baseHeaders,
      "Content-Type": contentType,
      ETag: etag,
      // Hashed assets never change; the HTML must always be revalidated.
      "Cache-Control": isAsset ? "public, max-age=31536000, immutable" : "no-cache",
    }
    if (compressible) headers.Vary = "Accept-Encoding"
    if (etagMatches(request.headers["if-none-match"], etag)) {
      response.writeHead(304, headers)
      response.end()
      return
    }
    const gzip = compressible && acceptsGzip(request.headers["accept-encoding"])
    if (gzip) {
      headers["Content-Encoding"] = "gzip"
    } else {
      headers["Content-Length"] = file.size
    }
    response.writeHead(200, headers)
    if (request.method === "HEAD") {
      response.end()
      return
    }
    const stream = createReadStream(file.path)
    const streams = gzip ? [stream, createGzip(), response] : [stream, response]
    pipeline(...streams, (error) => {
      if (!error) return
      if (!response.headersSent) response.writeHead(500, baseHeaders)
      response.destroy()
    })
  })
}

/** Stop cleanly on SIGTERM/SIGINT so container stops never wait for SIGKILL. */
export function installShutdown(server, target = process, exit = (code) => process.exit(code)) {
  let closing = false
  const stop = () => {
    if (closing) return
    closing = true
    const force = setTimeout(() => exit(0), 5_000)
    force.unref?.()
    server.close(() => {
      clearTimeout(force)
      exit(0)
    })
    server.closeIdleConnections?.()
  }
  target.on("SIGTERM", stop)
  target.on("SIGINT", stop)
  return () => {
    target.off?.("SIGTERM", stop)
    target.off?.("SIGINT", stop)
  }
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const server = createWebServer()
  installShutdown(server)
  server.listen(port, host, () => {
    console.log(`media-manager-web listening on http://${host}:${port}`)
  })
}
