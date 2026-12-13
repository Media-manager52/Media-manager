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

const check = '<svg viewBox="0 0 24 24" width="28" height="28"><path d="M4 12.5l5 5L20 6.5" fill="none" stroke="currentColor" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const bolt = '<svg viewBox="0 0 24 24" width="28" height="28"><path d="M13.5 2L4 14h7l-1.5 8L20 10h-7z" fill="currentColor"/></svg>';
const badges = {
  'ready':              { text: `${bolt}KLAR`, bg: 'linear-gradient(135deg,#fbbf24,#f59e0b)', fg: '#121212' },
  'bibliotek':          { text: 'BIBLIOTEK', bg: 'linear-gradient(135deg,#38bdf8,#0284c7)', fg: '#ffffff' },
  '4k':                 { text: '4K', bg: 'linear-gradient(180deg,#ffffff,#e2e8f0)', fg: '#0a0c10' },
  '1080p':              { text: '1080p', bg: 'rgba(30,41,59,0.92)', fg: '#e2e8f0', border: '#64748b' },
  'dolby-vision':       { text: 'DOLBY VISION', bg: 'linear-gradient(135deg,#1e1b4b,#312e81)', fg: '#e0e7ff', border: '#818cf8' },
  'hdr10plus':          { text: 'HDR10+', bg: 'linear-gradient(135deg,#27272a,#18181b)', fg: '#fde68a', border: '#d97706' },
  'hdr':                { text: 'HDR', bg: 'linear-gradient(135deg,#27272a,#18181b)', fg: '#f8fafc', border: '#71717a' },
  'atmos':              { text: 'ATMOS', bg: 'linear-gradient(135deg,#0f172a,#1e293b)', fg: '#bae6fd', border: '#38bdf8' },
  'remux':              { text: 'REMUX', bg: 'linear-gradient(135deg,#1c1917,#292524)', fg: '#fed7aa', border: '#ea580c' },
  'dansk-tale':         { text: 'DANSK TALE', bg: 'linear-gradient(135deg,#e11d48,#9f1239)', fg: '#ffffff', border: '#fb7185' },
  'dansk-tekst':        { text: `${check}DANSK TEKST`, bg: 'linear-gradient(135deg,#059669,#047857)', fg: '#ffffff', border: '#34d399' },
  'dansk-tekst-maaske': { text: 'DANSK TEKST?', bg: 'rgba(39,39,42,0.92)', fg: '#d4d4d8', border: '#71717a' },
  'saesonpakke':        { text: 'SÆSONPAKKE', bg: 'linear-gradient(135deg,#4c1d95,#6d28d9)', fg: '#ede9fe', border: '#a78bfa' },
  'mindre-fil':         { text: 'MINDRE FIL', bg: 'rgba(30,41,59,0.92)', fg: '#cbd5e1', border: '#475569' },
};

// setContent pages cannot load file:// fonts; inline the font instead.
const font = fs.readFileSync(path.join(fonts, 'InterTight.ttf')).toString('base64');
const css = `
@font-face{font-family:IT;src:url(data:font/ttf;base64,${font});font-weight:100 900}
*{box-sizing:border-box;margin:0;padding:0}
body{background:transparent}
.b{display:inline-flex;align-items:center;justify-content:center;gap:6px;height:64px;min-width:136px;max-width:368px;
   padding:0 20px;border-radius:18px;font:800 33px/1 IT;letter-spacing:.7px;white-space:nowrap}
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
