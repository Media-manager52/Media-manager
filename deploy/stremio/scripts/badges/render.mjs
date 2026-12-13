// Renders the stream-card cinema badges (transparent PNG, 64 px high) that the
// owner's Nuvio badge rules show on each stream card and in the player HUD
// (assets/badges.json). Nuvio draws them 16-20 dp high and 34-92 dp wide, so
// each badge stays between 136 and 368 px wide here.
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

const star = '<svg viewBox="0 0 24 24" width="28" height="28"><path d="M12 2.4l2.9 6.1 6.7.9-4.9 4.7 1.2 6.7L12 17.6l-5.9 3.2 1.2-6.7-4.9-4.7 6.7-.9z" fill="#fde047"/></svg>';
const bolt = '<svg viewBox="0 0 24 24" width="26" height="26"><path d="M13.5 2L4 14h7l-1.5 8L20 10h-7z" fill="currentColor"/></svg>';
const flagDK = '<svg viewBox="0 0 28 20" width="32" height="23" style="border-radius:4px;box-shadow:0 0 0 1px rgba(255,255,255,.28)"><rect width="28" height="20" fill="#c8102e"/><rect x="8.5" width="3.6" height="20" fill="#ffffff"/><rect y="8.2" width="28" height="3.6" fill="#ffffff"/></svg>';
const flagUK = '<svg viewBox="0 0 28 20" width="32" height="23" style="border-radius:4px;box-shadow:0 0 0 1px rgba(255,255,255,.25)"><clipPath id="c"><rect width="28" height="20" rx="3"/></clipPath><g clip-path="url(#c)"><rect width="28" height="20" fill="#012169"/><path d="M0 0L28 20M28 0L0 20" stroke="#fff" stroke-width="4"/><path d="M0 0L28 20M28 0L0 20" stroke="#c8102e" stroke-width="2"/><path d="M14 0V20M0 10H28" stroke="#fff" stroke-width="6"/><path d="M14 0V20M0 10H28" stroke="#c8102e" stroke-width="3.6"/></g></svg>';

const badges = {
  'anbefalet':          { text: `${star}ANBEFALET`, bg: 'linear-gradient(135deg,#047857 0%,#065f46 55%,#3f6212 100%)', fg: '#ecfdf5', border: '#34d399' },
  'ready':              { text: `${bolt}KLAR`, bg: 'linear-gradient(135deg,#fbbf24 0%,#f59e0b 100%)', fg: '#111827', border: '#fde68a' },
  'bibliotek':          { text: 'BIBLIOTEK', bg: 'linear-gradient(135deg,#0284c7 0%,#0369a1 100%)', fg: '#f0f9ff', border: '#38bdf8' },
  '4k':                 { text: '4K UHD', bg: 'linear-gradient(180deg,#ffffff 0%,#cbd5e1 100%)', fg: '#09090b', border: '#ffffff' },
  '1080p':              { text: '1080p', bg: 'linear-gradient(180deg,#1e293b 0%,#0f172a 100%)', fg: '#f1f5f9', border: '#64748b' },
  '720p':               { text: '720p', bg: 'linear-gradient(180deg,#27272a 0%,#18181b 100%)', fg: '#d4d4d8', border: '#52525b' },
  'dolby-vision':       { text: 'DOLBY VISION', bg: 'linear-gradient(135deg,#312e81 0%,#1e1b4b 100%)', fg: '#e0e7ff', border: '#818cf8' },
  'hdr10plus':          { text: 'HDR10+', bg: 'linear-gradient(135deg,#27272a 0%,#18181b 100%)', fg: '#fde68a', border: '#f59e0b' },
  'hdr':                { text: 'HDR', bg: 'linear-gradient(135deg,#27272a 0%,#18181b 100%)', fg: '#f8fafc', border: '#a1a1aa' },
  'atmos':              { text: 'ATMOS', bg: 'linear-gradient(135deg,#0c4a6e 0%,#0f172a 100%)', fg: '#bae6fd', border: '#38bdf8' },
  'truehd':             { text: 'TRUEHD', bg: 'linear-gradient(135deg,#1e3a8a 0%,#0f172a 100%)', fg: '#bfdbfe', border: '#60a5fa' },
  'ddplus':             { text: 'DD+', bg: 'linear-gradient(135deg,#0e3a5c 0%,#0c233a 100%)', fg: '#bae6fd', border: '#38bdf8' },
  'dts':                { text: 'DTS-HD', bg: 'linear-gradient(135deg,#134e4a 0%,#0b2927 100%)', fg: '#99f6e4', border: '#2dd4bf' },
  'remux':              { text: 'REMUX', bg: 'linear-gradient(135deg,#431407 0%,#1c1917 100%)', fg: '#fed7aa', border: '#f97316' },
  'bluray':             { text: 'BLU-RAY', bg: 'linear-gradient(135deg,#172554 0%,#0f172a 100%)', fg: '#dbeafe', border: '#3b82f6' },
  'webdl':              { text: 'WEB-DL', bg: 'linear-gradient(180deg,#1f2937 0%,#111827 100%)', fg: '#e5e7eb', border: '#4b5563' },
  'webrip':             { text: 'WEBRIP', bg: 'linear-gradient(180deg,#262626 0%,#171717 100%)', fg: '#d4d4d4', border: '#525252' },
  'dansk-tale':         { text: `${flagDK}DANSK TALE`, bg: 'linear-gradient(135deg,#be123c 0%,#881337 100%)', fg: '#ffffff', border: '#fb7185' },
  'dansk-tekst':        { text: `${flagDK}DANSK TEKST`, bg: 'linear-gradient(135deg,#059669 0%,#065f46 100%)', fg: '#ffffff', border: '#34d399' },
  'dansk-tekst-maaske': { text: 'DANSK TEKST?', bg: 'linear-gradient(180deg,#27272a 0%,#18181b 100%)', fg: '#d4d4d8', border: '#71717a' },
  'engelsk-tale':       { text: `${flagUK}ENG`, bg: 'linear-gradient(180deg,#1e293b 0%,#0f172a 100%)', fg: '#e2e8f0', border: '#64748b' },
  'saesonpakke':        { text: 'SÆSONPAKKE', bg: 'linear-gradient(135deg,#5b21b6 0%,#3b0764 100%)', fg: '#ede9fe', border: '#a78bfa' },
  'mindre-fil':         { text: 'MINDRE FIL', bg: 'linear-gradient(135deg,#1e3a5f 0%,#0f172a 100%)', fg: '#cbd5e1', border: '#64748b' },
};

// setContent pages cannot load file:// fonts; inline the font instead.
const font = fs.readFileSync(path.join(fonts, 'InterTight.ttf')).toString('base64');
const css = `
@font-face{font-family:IT;src:url(data:font/ttf;base64,${font});font-weight:100 900}
*{box-sizing:border-box;margin:0;padding:0}
body{background:transparent}
.b{position:relative;overflow:hidden;display:inline-flex;align-items:center;justify-content:center;gap:8px;
   height:64px;min-width:136px;max-width:368px;padding:0 20px;border-radius:18px;
   font:800 31px/1 IT;letter-spacing:.7px;white-space:nowrap;
   box-shadow:inset 0 2px 0 rgba(255,255,255,.18)}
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
