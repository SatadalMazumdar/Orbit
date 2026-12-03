// Captures the dashboard stills used by scenes-60.js from a running demo agent:
//   /tmp/orbit-demo/orbit --headless --demo --dry-run --port 17899 > /tmp/orbit-demo/log.txt
// Usage: bun capture-60.mjs [only,names]  → demo/trailer/shots60/<name>.png (2×) + boxes.json (target boxes, CSS px).
import { chromium } from '../rec/node_modules/playwright/index.mjs';
import fs from 'fs';
import path from 'path';

const DIR = path.join(import.meta.dirname, 'shots60');
const VW = 1040, VH = 760;
const url = fs.readFileSync('/tmp/orbit-demo/log.txt', 'utf8').match(/http\S+/)[0];
const base = url.replace(/\/#.*$/, '');
const only = (process.argv[2] || '').split(',').filter(Boolean);
fs.mkdirSync(DIR, { recursive: true });
const boxFile = path.join(DIR, 'boxes.json');
const boxes = fs.existsSync(boxFile) ? JSON.parse(fs.readFileSync(boxFile, 'utf8')) : {};

const browser = await chromium.launch();
const ctx = await browser.newContext({ viewport: { width: VW, height: VH }, deviceScaleFactor: 2, colorScheme: 'dark' });
await ctx.grantPermissions(['clipboard-read', 'clipboard-write'], { origin: new URL(url).origin });
const p = await ctx.newPage();
// Demo masks one-time codes the way a phone does by default; show the "allowed" case so Copy code appears.
await p.route('**/api/notifications*', async route => {
  const r = await route.fetch().catch(() => null);
  if (!r) return route.abort().catch(() => {});
  route.fulfill({ response: r, body: (await r.text()).replace('•••••• is the OTP', '482913 is the OTP') });
});
p.on('pageerror', e => console.error('pageerror', String(e)));
await p.goto(url);
await p.waitForSelector('#list .card');
await p.waitForTimeout(2500);
// stop live clocks/progress from mattering: nothing to do, stills are taken once.
const vis = l => l.filter({ visible: true }).first();
const card = name => p.locator('.card').filter({ has: p.locator('.name', { hasText: new RegExp(`^${name}$`) }) }).first();
const inCard = (name, label) => vis(card(name).locator(`button:has-text("${label}")`));
const scrollTo = async (sel, offset = 0) => {
  await p.evaluate(([s, o]) => { const e = document.querySelector(s); const y = e.getBoundingClientRect().top + scrollY - o; scrollTo(0, y); }, [sel, offset]);
  await p.waitForTimeout(400);
};
const top = async () => { await p.evaluate(() => scrollTo(0, 0)); await p.waitForTimeout(300); };
const box = async (key, loc) => {
  const b = await loc.boundingBox();
  if (!b) throw new Error('no box ' + key);
  boxes[key] = { x: Math.round(b.x), y: Math.round(b.y), w: Math.round(b.width), h: Math.round(b.height) };
};
const snap = async name => { await p.screenshot({ path: path.join(DIR, name + '.png') }); console.log('snap', name); };
const click = async loc => { await loc.click(); };
const fresh = async () => { await p.goto('about:blank'); await p.goto(url); await p.waitForSelector('#list .card'); await p.waitForTimeout(1800); };

const steps = {
  async home() { await top(); await snap('home'); },
  async devices() {
    // Full-page stills for a scroll pan (the window overlays the sticky header from a viewport still).
    await top();
    const other = p.locator('.group-toggle');
    if ((await other.getAttribute('aria-expanded')) !== 'true') { await other.click(); await p.waitForTimeout(700); }
    await top();
    boxes.headerH = await p.evaluate(() => Math.round(document.querySelector('.top').getBoundingClientRect().height));
    boxes.pageH = await p.evaluate(() => document.scrollingElement.scrollHeight);
    const pageBox = async (k, loc) => { await box(k, loc); const y = await p.evaluate(() => scrollY); boxes[k].y += y; };
    boxes.devicesY = await p.evaluate(() => Math.round(document.querySelector('.g-charging').getBoundingClientRect().top + scrollY));
    boxes.otherY = await p.evaluate(() => Math.round(document.querySelector('.group-toggle').getBoundingClientRect().top + scrollY));
    await pageBox('chgLaptop', card('Laptop').locator('.rt').first());
    await pageBox('netLaptop', card('Laptop').locator('.meta').first());
    await pageBox('wake', inCard('Old PC', 'Wake'));
    await top();
    await p.screenshot({ path: path.join(DIR, 'devfull-0.png'), fullPage: true });
    await inCard('Old PC', 'Wake').click(); await p.waitForTimeout(250);
    await top();
    await p.screenshot({ path: path.join(DIR, 'devfull-1.png'), fullPage: true });
    console.log('snap devfull');
    await other.click(); await p.waitForTimeout(400); // leave it collapsed for later stills
  },
  async quick() {
    await top();
    const qb = t => p.locator('.qb', { hasText: t }).first();
    for (const [k, t] of [['qLock', 'Lock all PCs'], ['qFind', 'Find my phone'], ['qNight', 'Goodnight']]) await box(k, qb(t));
    await snap('quick-0');
    await qb('Lock all PCs').click(); await p.waitForTimeout(350); await snap('quick-lock');
    await p.waitForTimeout(2500);
    await qb('Find my phone').click(); await p.waitForTimeout(300); await snap('quick-find'); await p.waitForTimeout(2200); await snap('quick-find2');
    for (let i = 0; i < 3; i++) { const st = vis(p.locator('button:has-text("Stop ringing"), button:has-text("Stop")')); if (!(await st.count())) break; await st.click().catch(() => {}); await p.waitForTimeout(500); }
  },
  async undo() {
    await scrollTo('.g-charging', 64);
    await box('shut', inCard('Laptop', 'Shut down'));
    await snap('undo-0');
    await inCard('Laptop', 'Shut down').click(); await p.waitForTimeout(700);
    await box('undoBtn', p.locator('#toast-undo'));
    await snap('undo-1');
    await p.locator('#toast-undo').click(); await p.waitForTimeout(500); await snap('undo-2');
  },
  async media() {
    await top();
    const out = vis(p.locator('[data-x="np-out"]'));
    await box('npOut', out);
    await snap('media-0');
    await out.click(); await p.waitForTimeout(1200);
    await snap('media-1');
    const items = p.locator('[role="menu"] [role="menuitem"], .menu button').filter({ visible: true });
    console.log('menu items', await items.allTextContents());
    if (await items.count() > 1) { await box('npPick', items.nth(1)); await items.nth(1).click(); await p.waitForTimeout(900); await snap('media-2'); }
  },
  async notif() {
    await top();
    await box('bell', p.locator('#btn-bell'));
    await p.locator('#btn-bell').click(); await p.waitForTimeout(1200);
    await snap('notif-0');
    const code = vis(p.locator('[data-x="nc-code"]'));
    if (await code.count()) { await box('code', code); await code.click(); await p.waitForTimeout(500); await snap('notif-1'); }
  },
  async sms() {
    await p.keyboard.press('m'); await p.waitForTimeout(1500); await snap('sms-0');
    const th = vis(p.locator('[data-x="sms-thread"]'));
    if (await th.count()) { await th.click(); await p.waitForTimeout(1200); await snap('sms-1');
      const ta = vis(p.locator('#sheet-body textarea')); await ta.click(); await p.keyboard.type('Yes! See you at 8', { delay: 20 }); await snap('sms-2');
      await p.keyboard.press('Enter'); await p.waitForTimeout(1200); await snap('sms-3'); }
  },
  async calls() { await p.keyboard.press('c'); await p.waitForTimeout(1500); await snap('calls-0'); },
  async screen() {
    await p.keyboard.press('s'); await p.waitForTimeout(4000); await snap('screen-0');
    await p.mouse.move(500, 380); await p.waitForTimeout(800); await snap('screen-1');
    await p.mouse.move(520, 8, { steps: 5 }); await p.waitForTimeout(900); await snap('screen-2');
    const mic = vis(p.locator('button[aria-label*="ic" i]').filter({ has: p.locator('svg') }).filter({ hasText: '' }));
    const labels = await p.locator('button[aria-label]').filter({ visible: true }).evaluateAll(bs => bs.map(b => b.getAttribute('aria-label')));
    console.log('toolbar labels', labels.join(' | '));
    const micBtn = vis(p.locator('button[aria-label*="mic" i], button[aria-label*="Mic"]'));
    if (await micBtn.count()) { await box('mic', micBtn); await micBtn.click(); await p.waitForTimeout(1200); await snap('screen-mic'); }
  },
  async drop() {
    await scrollTo('.g-online', 64);
    const target = card('Pixel 8');
    await box('dropPixel', target);
    await snap('drop-pre');
    const dt = await p.evaluateHandle(() => { const d = new DataTransfer(); d.items.add(new File(['x'], 'slides.pdf', { type: 'application/pdf' })); return d; });
    await target.dispatchEvent('dragover', { dataTransfer: dt }); await p.waitForTimeout(300);
    await snap('drop-0');
  },
  async settings() {
    await p.locator('#btn-settings').click(); await p.waitForTimeout(1200);
    await scrollTo('#s-conn', 120).catch(() => {});
    await p.evaluate(() => { const e = document.querySelector('#s-conn'); e?.scrollIntoView({ block: 'center' }); }); await p.waitForTimeout(600);
    await snap('settings-conn');
    await p.evaluate(() => { const e = document.querySelector('#s-about'); e?.scrollIntoView({ block: 'center' }); }); await p.waitForTimeout(600);
    await snap('settings-about');
  },
  async call() {
    await top();
    await fetch(base + '/api/demo/ring?in=1&name=Mom').catch(e => console.error('ring', e.message));
    const ans = vis(p.locator('button:has-text("Answer on phone")'));
    await ans.waitFor({ timeout: 9000 }); await p.waitForTimeout(700);
    await box('answer', ans);
    await snap('call-0');
    await ans.click(); await p.waitForTimeout(2500); await snap('call-1');
    const hang = vis(p.locator('button:has-text("Hang up")')); if (await hang.count()) await hang.click();
  },
};
for (const [k, fn] of Object.entries(steps)) {
  if (only.length && !only.includes(k)) continue;
  await fresh();
  await fn();
}
fs.writeFileSync(boxFile, JSON.stringify(boxes, null, 1));
await browser.close();
