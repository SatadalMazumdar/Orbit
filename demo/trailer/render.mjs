// Renders the Orbit trailer: scenes.js + style.css in headless Chromium, stepped frame by frame, piped to ffmpeg,
// then muxed with music.wav (music.py). Usage: bun render.mjs [lite|60]            → demo/Orbit-trailer.mp4 (lite: Orbit-one-place.mp4,
//                                                                                   60: Orbit-in-60s.mp4, stills from capture-60.mjs)
//                                             bun render.mjs [lite|60] --still 3,20 → demo/trailer/still-3.png, still-20.png
import { chromium } from '../rec/node_modules/playwright/index.mjs';
import { spawn, execFileSync } from 'child_process';
import fs from 'fs';
import path from 'path';

const DIR = import.meta.dirname, ROOT = path.resolve(DIR, '../..');
const FPS = 30;
const argv = process.argv.slice(2), VARIANT = ['lite', '60'].includes(argv[0]) ? argv.shift() : '', LITE = VARIANT === 'lite';
const sfx = VARIANT ? '-' + VARIANT : '';
const b64 = f => fs.readFileSync(f).toString('base64');

// Lucide icons from the dashboard, plus a few it doesn't ship.
const iconsSrc = fs.readFileSync(path.join(ROOT, 'agent/web/static/icons.js'), 'utf8').replace(/^\s*export\s+const\s+I\s*=/m, 'const I =');
const extra = `Object.assign(I, {
  wifi: '<path d="M12 20h.01"/><path d="M2 8.82a15 15 0 0 1 20 0"/><path d="M5 12.859a10 10 0 0 1 14 0"/><path d="M8.5 16.429a5 5 0 0 1 7 0"/>',
  file: '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>',
  ring: I.bell,
});`;
const IMG = { home: `data:image/png;base64,${b64(path.join(ROOT, 'demo/clips/phone-still-home.png'))}` };
let BOX = {};
if (VARIANT === '60') { // dashboard stills + target boxes from capture-60.mjs
  const shots = path.join(DIR, 'shots60');
  for (const f of fs.readdirSync(shots)) if (f.endsWith('.png')) IMG[f.slice(0, -4)] = `data:image/png;base64,${b64(path.join(shots, f))}`;
  BOX = JSON.parse(fs.readFileSync(path.join(shots, 'boxes.json'), 'utf8'));
}

const html = `<!doctype html><html><head><meta charset="utf-8"><style>
@font-face{font-family:Geist;src:url(data:font/woff2;base64,${b64(path.join(ROOT, 'agent/web/static/fonts/geist.woff2'))}) format("woff2");font-weight:100 900}
${fs.readFileSync(path.join(DIR, `style${sfx}.css`), 'utf8')}</style></head>
<body><div id="bg"><div id="glow"></div></div><div id="stage"></div>
<script>${iconsSrc}\n${extra}\nconst IMG = ${JSON.stringify(IMG)};\nconst BOX = ${JSON.stringify(BOX)};\n${fs.readFileSync(path.join(DIR, `scenes${sfx}.js`), 'utf8')}</script></body></html>`;

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1920, height: 1080 } });
const errors = [];
page.on('pageerror', e => errors.push(String(e)));
await page.setContent(html, { waitUntil: 'load' });
await page.evaluate(() => document.fonts.ready);
await page.evaluate(() => Promise.all([...document.images].map(i => i.decode().catch(() => {}))));
if (errors.length) { console.error(errors.join('\n')); process.exit(1); }
const duration = await page.evaluate(() => window.DURATION);
if (VARIANT === '60') fs.writeFileSync(path.join(DIR, 'sfx-60.json'), JSON.stringify(await page.evaluate(() => window.SFX), null, 1)); // read by music-60.py

const args = argv;
if (args[0] === '--still') {
  for (const t of args[1].split(',').map(Number)) {
    await page.evaluate(t => window.render(t), t);
    await page.screenshot({ path: path.join(DIR, `still-${t}.png`) });
  }
  if (errors.length) console.error(errors.join('\n'));
  await browser.close();
  process.exit(0);
}

const silent = path.join(DIR, 'video.mp4');
const ff = spawn('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'image2pipe', '-framerate', String(FPS), '-c:v', 'mjpeg', '-i', '-',
  '-c:v', 'libx264', '-preset', 'slow', '-crf', LITE ? '21' : '18', '-pix_fmt', 'yuv420p', '-movflags', '+faststart', silent], { stdio: ['pipe', 'inherit', 'inherit'] });
const frames = Math.round(duration * FPS);
for (let i = 0; i < frames; i++) {
  await page.evaluate(t => window.render(t), i / FPS);
  const buf = await page.screenshot({ type: 'jpeg', quality: 94 });
  if (!ff.stdin.write(buf)) await new Promise(r => ff.stdin.once('drain', r));
  if (i % 150 === 0) console.log(`frame ${i}/${frames}`);
}
ff.stdin.end();
await new Promise(r => ff.on('close', r));
await browser.close();
if (errors.length) console.error(errors.join('\n'));

const out = path.join(ROOT, VARIANT === '60' ? 'demo/Orbit-in-60s.mp4' : LITE ? 'demo/Orbit-one-place.mp4' : 'demo/Orbit-trailer.mp4');
const music = path.join(DIR, `music${sfx}.wav`);
if (VARIANT === '60') execFileSync('python3', [path.join(DIR, 'music-60.py')], { stdio: 'inherit' });
if (fs.existsSync(music)) {
  execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-i', silent, '-i', music, '-c:v', 'copy', '-c:a', 'aac', '-b:a', '192k', '-shortest', '-movflags', '+faststart', out]);
} else fs.copyFileSync(silent, out);
console.log('wrote', out);
