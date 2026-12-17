// Validates the static GitHub Pages site before it is uploaded.
//
// Usage: node scripts/check-site.mjs
//
// Checks required files, local asset references, in-page anchors, the social
// preview dimensions, and that scripts, styles and fonts are self-hosted.

import { access, readFile } from "node:fs/promises"
import { dirname, resolve } from "node:path"
import process from "node:process"

const root = resolve(new URL("..", import.meta.url).pathname)
const site = resolve(root, "site")
const htmlPath = resolve(site, "index.html")
const cssPath = resolve(site, "styles.css")
const errors = []

async function exists(path) {
  try {
    await access(path)
    return true
  } catch {
    return false
  }
}

async function checkFile(path, label) {
  if (!(await exists(path))) errors.push(`${label} (missing)`)
}

await checkFile(htmlPath, "site/index.html")
await checkFile(cssPath, "site/styles.css")
await checkFile(resolve(site, "app.js"), "site/app.js")
await checkFile(resolve(site, "assets/favicon.svg"), "site/assets/favicon.svg")

const previewPath = resolve(site, "assets/social-preview.png")
if (await exists(previewPath)) {
  const png = await readFile(previewPath)
  const signature = png.subarray(0, 8).toString("hex")
  if (signature !== "89504e470d0a1a0a") {
    errors.push("site/assets/social-preview.png (not a PNG)")
  } else {
    const width = png.readUInt32BE(16)
    const height = png.readUInt32BE(20)
    if (width !== 1280 || height !== 640) {
      errors.push(`site/assets/social-preview.png (is ${width}x${height}, expected 1280x640)`)
    }
  }
}

const html = await readFile(htmlPath, "utf8")
const css = await readFile(cssPath, "utf8")

async function checkLocal(fromFile, value, label, { requireRelative = false } = {}) {
  const raw = value.trim()
  if (!raw || raw.startsWith("data:") || raw.startsWith("mailto:")) return
  if (/^https?:\/\//.test(raw) || raw.startsWith("//")) return
  const clean = raw.split(/[?#]/)[0]
  if (!clean) return
  if (requireRelative && !clean.startsWith("./")) {
    errors.push(`${label} -> ${raw} (must use a relative ./ path)`)
    return
  }
  if (clean.startsWith("/")) {
    errors.push(`${label} -> ${raw} (root-relative paths break project Pages)`)
    return
  }
  if (!(await exists(resolve(dirname(fromFile), clean)))) {
    errors.push(`${label} -> ${raw} (missing target)`)
  }
}

// HTML: local scripts, styles, images and fonts must exist and stay local.
for (const match of html.matchAll(/<script\b[^>]*\bsrc="([^"]+)"/g)) {
  if (/^https?:\/\//.test(match[1]) || match[1].startsWith("//")) {
    errors.push(`site/index.html script -> ${match[1]} (external scripts are not allowed)`)
  } else {
    await checkLocal(htmlPath, match[1], "site/index.html script", { requireRelative: true })
  }
}

for (const match of html.matchAll(/<link\b[^>]*>/g)) {
  const tag = match[0]
  if (!/rel="(?:stylesheet|preload|icon)"/.test(tag)) continue
  const href = /\bhref="([^"]+)"/.exec(tag)?.[1]
  if (!href) continue
  if (/^https?:\/\//.test(href) || href.startsWith("//")) {
    errors.push(`site/index.html link -> ${href} (external assets are not allowed)`)
  } else {
    await checkLocal(htmlPath, href, "site/index.html link", { requireRelative: true })
  }
}

for (const match of html.matchAll(/<img\b[^>]*\bsrc="([^"]*)"/g)) {
  if (match[1] === "") continue
  if (/^https?:\/\//.test(match[1]) || match[1].startsWith("//")) {
    errors.push(`site/index.html image -> ${match[1]} (external assets are not allowed)`)
  } else {
    await checkLocal(htmlPath, match[1], "site/index.html image", { requireRelative: true })
  }
}

// HTML: every in-page anchor must point at a real id.
const ids = new Set([...html.matchAll(/\bid="([^"]+)"/g)].map((match) => match[1]))
for (const match of html.matchAll(/\bhref="#([^"]+)"/g)) {
  if (!ids.has(match[1])) errors.push(`site/index.html anchor -> #${match[1]} (missing id)`)
}

for (const match of html.matchAll(/\bhref="(\.\/[^"]+)"/g)) {
  await checkLocal(htmlPath, match[1], "site/index.html link", { requireRelative: true })
}

// CSS: every url() must resolve locally, with no remote imports.
for (const match of css.matchAll(/url\(["']?([^"')]+)["']?\)/g)) {
  const value = match[1].trim()
  if (/^https?:\/\//.test(value) || value.startsWith("//")) {
    errors.push(`site/styles.css url -> ${value} (external assets are not allowed)`)
  } else {
    await checkLocal(cssPath, value, "site/styles.css url")
  }
}
if (/@import\s+(?:url\()?["']?(?:https?:)?\/\//.test(css)) {
  errors.push("site/styles.css (external @import is not allowed)")
}

if (!/property="og:image" content="https:\/\/media-manager52\.github\.io\/Media-manager\/assets\/social-preview\.png"/.test(html)) {
  errors.push("site/index.html (og:image must point at the Pages social preview)")
}

if (errors.length > 0) {
  console.error(`site:check failed with ${errors.length} problem(s):`)
  for (const error of errors.sort()) console.error(`  - ${error}`)
  process.exit(1)
}

console.log("site:check passed: all local assets, anchors and social preview are valid.")
