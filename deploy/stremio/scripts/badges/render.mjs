// Renders the stream-card badges (transparent PNG, 64 px high) that the
// owner's Nuvio badge rules show under each stream (assets/badges.json).
// Nuvio draws them 16 dp high and 34-92 dp wide, so each one stays between
// 136 and 368 px wide here.
// Usage: NODE_PATH=~/tools/pw/node_modules node render.mjs <out dir>
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { chromium } = require('playwright');
const here = path.dirname(fileURLToPath(import.meta.url));
const fonts = path.join(here, '..', 'collection-art', 'fonts');
const outDir = process.argv[2];
fs.mkdirSync(outDir, { recursive: true });

const check = '<svg viewBox="0 0 24 24" width="30" height="30"><path d="M4 12.5l5 5L20 6.5" fill="none" stroke="currentColor" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const bolt = '<svg viewBox="0 0 24 24" width="30" height="30"><path d="M13.5 2L4 14h7l-1.5 8L20 10h-7z" fill="currentColor"/></svg>';
const badges = {
  'ready':        { text: `${bolt}KLAR`, bg: '#f2b632', fg: '#141414' },
  '4k':           { text: '4K', bg: '#ececec', fg: '#0b0b0b' },
  '1080p':        { text: '1080p', bg: '#cfd8cf', fg: '#0b0b0b' },
  'dolby-vision': { text: 'DOLBY VISION', bg: 'linear-gradient(90deg,#161616,#303030)', fg: '#ffffff', border: '#7a7a7a' },
  'hdr10plus':    { text: 'HDR10+', bg: '#262c26', fg: '#e8eee8', border: '#46524a' },
  'hdr':          { text: 'HDR', bg: '#262c26', fg: '#e8eee8', border: '#46524a' },
  'atmos':        { text: 'ATMOS', bg: '#262c26', fg: '#e8eee8', border: '#46524a' },
  'remux':        { text: 'REMUX', bg: '#262c26', fg: '#e8eee8', border: '#46524a' },
  'dansk-tale':   { text: 'DANSK TALE', bg: '#c8102e', fg: '#ffffff' },
  'dansk-tekst':  { text: `DANSK TEKST${check}`, bg: '#1f8a4c', fg: '#ffffff' },
  'dansk-tekst-maaske': { text: 'DANSK TEKST?', bg: '#3a423a', fg: '#d8e0d8', border: '#56625a' },
};

// setContent pages cannot load file:// fonts; inline the font instead.
const font = fs.readFileSync(path.join(fonts, 'InterTight.ttf')).toString('base64');
const css = `
@font-face{font-family:IT;src:url(data:font/ttf;base64,${font});font-weight:100 900}
*{box-sizing:border-box;margin:0;padding:0}
body{background:transparent}
.b{display:inline-flex;align-items:center;justify-content:center;gap:4px;height:64px;min-width:136px;max-width:368px;
   padding:0 18px;border-radius:22px;font:800 35px/1 IT;letter-spacing:.6px;white-space:nowrap}
.b svg{flex:none}`;
const browser = await chromium.launch();
const page = await browser.newPage({ deviceScaleFactor: 1 });
for (const [name, b] of Object.entries(badges)) {
  const border = b.border ? `border:3px solid ${b.border};` : '';
  await page.setContent(`<style>${css}</style><div class="b" style="background:${b.bg};color:${b.fg};${border}">${b.text}</div>`);
  await page.evaluate(() => document.fonts.ready);
  const el = await page.$('.b');
  const box = await el.boundingBox();
  if (box.width > 368) throw new Error(`${name} is ${box.width}px wide`);
  await el.screenshot({ path: path.join(outDir, `${name}.png`), omitBackground: true });
  console.log(name, Math.round(box.width));
}
await browser.close();
