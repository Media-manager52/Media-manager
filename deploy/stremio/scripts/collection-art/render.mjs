// Renders the Nuvio collection tiles (1280x720 JPEG) and title logos
// (880x400 transparent PNG, Nuvio shows logos at most 220x100 dp) from the
// JSON written by prepare.py, plus art.json with each tile's hero backdrop.
// Usage: node render.mjs <input.json> <out dir>   (needs the playwright package)
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const require = createRequire(import.meta.url);
const { chromium } = require('playwright');
const here = path.dirname(fileURLToPath(import.meta.url));
const [input, outDir] = process.argv.slice(2);
const tiles = JSON.parse(fs.readFileSync(input, 'utf8'));
fs.mkdirSync(outDir, { recursive: true });

const esc = s => s.replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const css = `
@font-face{font-family:IT;src:url(file://${here}/fonts/InterTight.ttf);font-weight:100 900}
@font-face{font-family:FR;src:url(file://${here}/fonts/Fredoka.ttf);font-weight:300 700}
*{box-sizing:border-box;margin:0;padding:0}
body{background:transparent}
.tile{position:relative;width:1280px;height:720px;overflow:hidden;font-family:IT;color:#fff;
 background:radial-gradient(130% 150% at 0% 100%,#0e3a25 0%,#06150e 42%,#020604 100%)}
.amb{position:absolute;right:-120px;top:-120px;width:900px;height:960px;background-size:cover;background-position:center;filter:blur(70px) saturate(1.3);opacity:.45}
.stage{position:absolute;left:520px;top:0;width:810px;height:720px;perspective:1600px}
.p{position:absolute;top:112px;width:330px;height:495px;border-radius:18px;background-size:cover;background-position:center;
 box-shadow:0 30px 60px rgba(0,0,0,.6),0 0 0 1px rgba(255,255,255,.08)}
.p.l{left:40px;transform:translateZ(-180px) rotateY(24deg);filter:brightness(.62)}
.p.r{left:440px;transform:translateZ(-180px) rotateY(-24deg);filter:brightness(.62)}
.p.c{left:240px;top:96px;width:352px;height:528px;z-index:2;box-shadow:0 40px 80px rgba(0,0,0,.75),0 0 0 1px rgba(255,255,255,.12)}
.txt{position:absolute;left:84px;top:0;bottom:0;width:520px;display:flex;flex-direction:column;justify-content:center}
.tile h1{font-weight:780;font-size:112px;line-height:.98;letter-spacing:-.035em;white-space:nowrap;width:max-content}
.ln{width:84px;height:6px;border-radius:3px;background:#43d98f;box-shadow:0 0 22px #43d98f;margin-top:30px}
.logo{width:880px;height:400px;display:flex;flex-direction:column;justify-content:center;color:#fff;font-family:IT}
.logo .k{font-weight:700;font-size:30px;letter-spacing:.34em;color:#6fe3a5;margin-bottom:14px;text-transform:uppercase}
.logo h1{font-weight:790;font-size:150px;line-height:.9;letter-spacing:-.04em;white-space:nowrap;width:max-content;text-shadow:0 6px 30px rgba(0,0,0,.55)}
.logo .ln{width:110px;height:8px;border-radius:4px;margin-top:26px}
/* Kids style: a bright colour per folder (--c), sticker posters, round letters. */
.tile.kids{font-family:FR;background:radial-gradient(120% 140% at 0% 0%,color-mix(in srgb,var(--c) 70%,#fff) 0%,var(--c) 38%,color-mix(in srgb,var(--c) 45%,#000) 100%)}
.kids .dot{position:absolute;border-radius:50%;background:rgba(255,255,255,.16)}
.kids .star{position:absolute;color:#ffe066;font-size:46px;text-shadow:0 4px 12px rgba(0,0,0,.25)}
.kids .sp{position:absolute;top:120px;width:300px;height:450px;border-radius:26px;background-size:cover;background-position:center;
 border:10px solid #fff;box-shadow:0 26px 50px rgba(0,0,0,.42)}
.kids .sp.l{left:600px;top:150px;transform:rotate(-9deg)}
.kids .sp.r{left:930px;top:150px;transform:rotate(8deg)}
.kids .sp.c{left:760px;top:105px;width:330px;height:495px;z-index:2;transform:rotate(-1.5deg)}
.kids .txt{left:80px;width:520px}
.tile.kids h1{font-family:FR;font-weight:650;font-size:108px;line-height:1;letter-spacing:-.01em;
 text-shadow:0 6px 0 color-mix(in srgb,var(--c) 55%,#000),0 14px 30px rgba(0,0,0,.35)}
.kids .wave{margin-top:26px;width:150px;height:22px}
.logo.kids{font-family:FR}
.logo.kids .k{font-family:FR;font-weight:600;letter-spacing:.2em;color:#fff;background:var(--c);border-radius:999px;padding:8px 22px;width:max-content;font-size:28px}
.logo.kids h1{font-family:FR;font-weight:650;letter-spacing:0;text-shadow:0 6px 0 color-mix(in srgb,var(--c) 60%,#000),0 10px 30px rgba(0,0,0,.6)}`;
// Long names wrap to two lines on the tile; anything still too wide shrinks.
const fit = `<script>Promise.all([...document.fonts].map(f=>f.load().catch(()=>{}))).then(()=>document.fonts.ready).then(()=>{
for(const h of document.querySelectorAll('.tile.kids h1')){let fs=108;h.style.whiteSpace='normal';h.style.width='480px';
 const words=()=>Math.max(...[...h.textContent.split(' ')].map(w=>{const r=document.createRange();const s=document.createElement('span');s.textContent=w;s.style.whiteSpace='nowrap';h.appendChild(s);const x=s.offsetWidth;s.remove();return x}));
 while((words()>480||h.scrollHeight>240)&&fs>40){fs-=2;h.style.fontSize=fs+'px'}}
for(const h of document.querySelectorAll('.tile:not(.kids) h1')){let fs=112;
 if(h.scrollWidth>440&&/[ \u00ad]/.test(h.textContent)){h.style.whiteSpace='normal';h.style.width='460px';fs=104;h.style.fontSize=fs+'px'}
 while(h.scrollHeight>230&&fs>40){fs-=2;h.style.fontSize=fs+'px'}
 if(h.style.whiteSpace!=='normal')while(h.scrollWidth>440&&fs>40){fs-=2;h.style.fontSize=fs+'px'}}
for(const h of document.querySelectorAll('.logo h1')){let fs=150;while(h.scrollWidth>870&&fs>40){fs-=2;h.style.fontSize=fs+'px'}}
document.body.dataset.ready=1})</script>`;
const wave = c => `<svg class="wave" viewBox="0 0 150 22"><path d="M4 11 Q 22 -2 40 11 T 76 11 T 112 11 T 146 11" fill="none" stroke="#ffe066" stroke-width="7" stroke-linecap="round"/></svg>`;
const kidsTile = t => {
  const [c, l, r] = t.posters.map(u => `background-image:url('${esc(u)}')`);
  const deco = [[60, 70, 140], [430, 560, 90], [1180, 40, 120], [520, 40, 60], [1120, 620, 80]]
    .map(([x, y, d]) => `<div class="dot" style="left:${x}px;top:${y}px;width:${d}px;height:${d}px"></div>`).join('')
    + [[470, 120], [1200, 540], [90, 600]].map(([x, y]) => `<div class="star" style="left:${x}px;top:${y}px">★</div>`).join('');
  return `<div class="tile kids" style="--c:${esc(t.color || '#2f8cff')}" data-file="${t.id}.jpg">${deco}
<div class="sp l" style="${l}"></div><div class="sp r" style="${r}"></div><div class="sp c" style="${c}"></div>
<div class="txt"><h1 lang="da">${esc(t.tile_title || t.title)}</h1>${wave()}</div></div>
<div class="logo kids" style="--c:${esc(t.color || '#2f8cff')}" data-file="${t.id}-logo.png"><div class="k">${esc(t.kicker)}</div><h1>${esc(t.title)}</h1></div>`;
};
const body = tiles.map(t => {
  if (t.style === 'kids') return kidsTile(t);
  const [c, l, r] = t.posters.map(u => `background-image:url('${esc(u)}')`);
  return `<div class="tile" data-file="${t.id}.jpg"><div class="amb" style="${c}"></div>
<div class="stage"><div class="p l" style="${l}"></div><div class="p r" style="${r}"></div><div class="p c" style="${c}"></div></div>
<div class="txt"><h1 lang="da">${esc(t.tile_title || t.title)}</h1><div class="ln"></div></div></div>
<div class="logo" data-file="${t.id}-logo.png"><div class="k">${esc(t.kicker)}</div><h1>${esc(t.title)}</h1><div class="ln"></div></div>`;
}).join('');
const page = path.join(outDir, '.render.html');
fs.writeFileSync(page, `<!doctype html><html><head><meta charset="utf-8"><style>${css}</style></head><body>${body}${fit}</body></html>`);

const browser = await chromium.launch();
try {
  const tab = await browser.newPage({ viewport: { width: 1280, height: 720 } });
  await tab.goto('file://' + page, { waitUntil: 'networkidle', timeout: 180000 });
  await tab.waitForSelector('body[data-ready]');
  for (const el of await tab.$$('[data-file]')) {
    const file = await el.getAttribute('data-file');
    const jpeg = file.endsWith('.jpg');
    await el.screenshot({ path: path.join(outDir, file), type: jpeg ? 'jpeg' : 'png', quality: jpeg ? 88 : undefined, omitBackground: !jpeg });
  }
} finally {
  await browser.close();
  fs.rmSync(page, { force: true });
}
const art = Object.fromEntries(tiles.filter(t => t.hero).map(t => [t.id, { hero: t.hero }]));
fs.writeFileSync(path.join(outDir, 'art.json'), JSON.stringify(art, null, 1) + '\n');
console.log(`rendered ${tiles.length} tiles into ${outDir}`);
