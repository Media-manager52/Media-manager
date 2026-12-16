import { EventEmitter } from "node:events"
import { mkdir, mkdtemp, writeFile } from "node:fs/promises"
import { request as httpRequest, type IncomingHttpHeaders } from "node:http"
import type { AddressInfo } from "node:net"
import { gunzipSync } from "node:zlib"
import { tmpdir } from "node:os"
import { join } from "node:path"
import { afterAll, beforeAll, describe, expect, it } from "vitest"

// The server reads ./dist next to server.mjs; point it at a temp copy.
let base = ""
let close: () => void = () => {}
const largeAsset = "console.log('compressible');".repeat(200)
let serverModule: {
  createWebServer: () => import("node:http").Server
  installShutdown: (server: import("node:http").Server, target: EventEmitter, exit: (code: number) => void) => () => void
}

beforeAll(async () => {
  const dir = await mkdtemp(join(tmpdir(), "mm-web-"))
  await mkdir(join(dir, "dist", "assets"), { recursive: true })
  await writeFile(join(dir, "dist", "index.html"), "<!doctype html><title>t</title>")
  await writeFile(join(dir, "dist", "assets", "app-abc.js"), "console.log(1)")
  await writeFile(join(dir, "dist", "assets", "big-abc.js"), largeAsset)
  await writeFile(join(dir, "secret.txt"), "outside dist")
  const source = await import("node:fs/promises").then((fs) => fs.readFile(new URL("../server.mjs", import.meta.url), "utf8"))
  await writeFile(join(dir, "server.mjs"), source)
  serverModule = await import(join(dir, "server.mjs"))
  const server = serverModule.createWebServer()
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
  close = () => server.close()
})
afterAll(() => close())

describe("static web server", () => {
  it("serves client routes as the app shell with security headers", async () => {
    const response = await fetch(`${base}/bibliotek/123`)
    expect(response.status).toBe(200)
    expect(await response.text()).toContain("<title>t</title>")
    expect(response.headers.get("content-security-policy")).toContain("default-src 'self'")
    expect(response.headers.get("cache-control")).toBe("no-cache")
    expect(response.headers.get("x-content-type-options")).toBe("nosniff")
  })

  it("caches hashed assets forever", async () => {
    const response = await fetch(`${base}/assets/app-abc.js`)
    expect(response.status).toBe(200)
    expect(response.headers.get("cache-control")).toContain("immutable")
  })

  it("never serves files outside dist", async () => {
    for (const path of ["/../secret.txt", "/%2e%2e/secret.txt", "/assets/..%2f..%2fsecret.txt"]) {
      const response = await fetch(`${base}${path}`)
      expect(await response.text()).not.toContain("outside dist")
    }
  })

  it("does not answer for the API or accept writes", async () => {
    for (const path of ["/api", "/api/v1/dashboard", "/health", "/health/ready", "/radarr/api/v3/movie", "/sonarr/api/v3/series", "/radarr4k/api/v3/movie", "/sonarr4k/api/v3/series"]) {
      expect((await fetch(`${base}${path}`)).status).toBe(404)
    }
    expect((await fetch(`${base}/`, { method: "POST" })).status).toBe(405)
    expect((await fetch(`${base}/missing.png`)).status).toBe(404)
  })

  it("never marks index.html as immutable through an /assets/.. traversal", async () => {
    const response = await fetch(`${base}/assets/%2e%2e/index.html`)
    expect(response.status).toBe(200)
    expect(response.headers.get("cache-control")).toBe("no-cache")
  })

  it("closes cleanly on SIGTERM", async () => {
    const server = serverModule.createWebServer()
    await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve))
    const signals = new EventEmitter()
    let exitCode: number | undefined
    const exited = new Promise<void>((resolve) => {
      serverModule.installShutdown(server, signals, (code: number) => { exitCode = code; resolve() })
    })
    signals.emit("SIGTERM")
    await exited
    expect(exitCode).toBe(0)
    expect(server.listening).toBe(false)
  })
})

function rawGet(path: string, headers: Record<string, string>): Promise<{ status: number; headers: IncomingHttpHeaders; body: Buffer }> {
  return new Promise((resolve, reject) => {
    const request = httpRequest(`${base}${path}`, { headers }, (response) => {
      const chunks: Buffer[] = []
      response.on("data", (chunk: Buffer) => chunks.push(chunk))
      response.on("end", () => resolve({ status: response.statusCode ?? 0, headers: response.headers, body: Buffer.concat(chunks) }))
    })
    request.on("error", reject)
    request.end()
  })
}

describe("static asset compression and revalidation", () => {
  it("returns an ETag and 304 for an unchanged asset", async () => {
    const first = await rawGet("/assets/big-abc.js", { "accept-encoding": "identity" })
    expect(first.status).toBe(200)
    expect(first.headers.vary).toContain("Accept-Encoding")
    expect(first.headers.etag).toBeTruthy()
    expect(first.body.toString()).toBe(largeAsset)
    const conditional = await rawGet("/assets/big-abc.js", { "if-none-match": String(first.headers.etag) })
    expect(conditional.status).toBe(304)
    expect(conditional.body.length).toBe(0)
    expect(conditional.headers.etag).toBe(first.headers.etag)
  })

  it("gzips text assets only when accepted", async () => {
    const compressed = await rawGet("/assets/big-abc.js", { "accept-encoding": "gzip" })
    expect(compressed.status).toBe(200)
    expect(compressed.headers["content-encoding"]).toBe("gzip")
    expect(compressed.headers["content-length"]).toBeUndefined()
    expect(gunzipSync(compressed.body).toString()).toBe(largeAsset)
    const refused = await rawGet("/assets/big-abc.js", { "accept-encoding": "gzip;q=0" })
    expect(refused.headers["content-encoding"]).toBeUndefined()
    expect(refused.body.toString()).toBe(largeAsset)
  })
})
