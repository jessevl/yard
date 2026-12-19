/**
 * @file phone-overflow-check.mjs
 * @description Visits every route in frontend/src/routes at 390x844, light and dark, scrolls the stage to the bottom with the wheel and reports horizontal overflow (document or stage wider than 390, any visible element whose right edge passes 390 and is not inside a scroll container of its own) and a last row hidden behind the tab bar. Exits 1 on any hit.
 * Usage: PW_DIR=<dir whose node_modules has playwright> YARD_URL=http://127.0.0.1:7283 YARD_STATE=<signed-in storageState.json> [YARD_SLUG=<an app slug>] node scripts/phone-overflow-check.mjs
 */
import { createRequire } from 'node:module';
import { readdirSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
const pw = createRequire(`${process.env.PW_DIR}/node_modules/`)('playwright');
const base = process.env.YARD_URL ?? 'http://127.0.0.1:7283';
const dir = path.join(path.dirname(fileURLToPath(import.meta.url)), '../frontend/src/routes');
const files = readdirSync(dir).filter((f) => f.endsWith('.tsx') && !f.startsWith('__root')).map((f) => f.replace(/\.tsx$/, ''));
const browser = await pw.chromium.launch();
const contexts = {};
for (const scheme of ['light', 'dark']) contexts[scheme] = await browser.newContext({ ...pw.devices['Pixel 7'], viewport: { width: 390, height: 844 }, colorScheme: scheme, storageState: process.env.YARD_STATE });
let slug = process.env.YARD_SLUG;
if (!slug) {
  const p = await contexts.light.newPage();
  await p.goto(`${base}/apps`);
  await p.waitForTimeout(1500);
  slug = (await p.locator('a[href^="/apps/"]').evaluateAll((as) => as.map((a) => a.getAttribute('href')).find((h) => /^\/apps\/[\w-]+$/.test(h)) ?? '')).split('/')[2] ?? 'app';
  await p.close();
}
const routes = files.map((f) => {
  const p = '/' + f.replace(/_(?=\.)/g, '').replace(/\./g, '/').replace('$slug', slug).replace(/^index$/, '');
  return p === '/' ? '/' : p.replace(/\/$/, '');
});
let failed = false;
for (const scheme of ['light', 'dark']) {
  const page = await contexts[scheme].newPage();
  for (const route of routes) {
    await page.goto(base + route);
    await page.waitForTimeout(1400);
    const scroller = () => [...document.querySelectorAll('main div')].find((e) => getComputedStyle(e).overflowY === 'auto' && e.scrollHeight > e.clientHeight);
    await page.mouse.move(200, 400);
    for (let i = 0; i < 12; i++) {
      await page.mouse.wheel(0, 700);
      await page.waitForTimeout(120);
    }
    await page.evaluate(() => { const st = [...document.querySelectorAll('main div')].filter((e) => getComputedStyle(e).overflowY === 'auto' && e.scrollHeight > e.clientHeight).sort((a, b) => b.clientHeight - a.clientHeight)[0]; if (st) st.scrollTop = st.scrollHeight; });
    await page.waitForTimeout(300);
    const hits = await page.evaluate(() => {
      const out = [];
      const de = document.scrollingElement;
      if (de.scrollWidth > 390) out.push(`document scrollWidth ${de.scrollWidth}`);
      for (const el of document.querySelectorAll('body *')) {
        const o = getComputedStyle(el).overflowX;
        if ((o === 'auto' || o === 'scroll') && el.scrollWidth > el.clientWidth + 1 && el.getBoundingClientRect().width > 0 && el.querySelector('[role="table"], table')) out.push(`sideways scroll ${el.scrollWidth} > ${el.clientWidth} in ${el.getAttribute('data-testid') ?? el.getAttribute('aria-label') ?? el.firstElementChild?.getAttribute('aria-label') ?? el.className.slice(0, 40)}`);
      }
      const inScroller = (el) => { for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) { const o = getComputedStyle(p).overflowX; if ((o === 'auto' || o === 'scroll' || o === 'hidden') && p.scrollWidth <= p.clientWidth + 1) return true; if (o === 'auto' || o === 'scroll') return true; } return false; };
      for (const el of document.querySelectorAll('body *')) {
        const r = el.getBoundingClientRect();
        if (r.width === 0 || r.height === 0 || getComputedStyle(el).visibility === 'hidden') continue;
        if (r.right > 391 && !inScroller(el) && !el.closest('[aria-hidden="true"], .sr-only, [role="dialog"]')) out.push(`${el.tagName.toLowerCase()}${el.getAttribute('data-testid') ? '[' + el.getAttribute('data-testid') + ']' : ''} "${(el.textContent ?? '').trim().slice(0, 30)}" right ${Math.round(r.right)}`);
      }
      const scrollers = [...document.querySelectorAll('main div')].filter((e) => getComputedStyle(e).overflowY === 'auto' && e.scrollHeight > e.clientHeight);
      const st = scrollers.sort((x, y) => y.clientHeight - x.clientHeight)[0];
      const tabs = [...document.querySelectorAll('nav')].find((n) => n.getBoundingClientRect().bottom > 800 && n.getBoundingClientRect().height > 30);
      if (st) {
        if (st.scrollTop + st.clientHeight < st.scrollHeight - 2) out.push('stage did not scroll to its end');
        else if (tabs) {
          const top = tabs.getBoundingClientRect().top;
          const sr = st.getBoundingClientRect();
          const last = [...st.querySelectorAll('*')]
            .filter((e) => e.children.length === 0 && (e.textContent ?? '').trim() && !e.closest('.sr-only, [aria-hidden="true"]') && !(e.closest('[role="row"]')?.getBoundingClientRect().width <= 2) && getComputedStyle(e).position !== 'fixed' && getComputedStyle(e).opacity !== '0')
            .map((e) => e.getBoundingClientRect())
            .filter((r) => r.height > 0 && r.top < sr.bottom)
            .map((r) => r.bottom)
            .sort((x, y) => y - x)[0];
          if (last > top + 1) out.push(`last text bottom ${Math.round(last)} under tab bar top ${Math.round(top)}`);
        }
      }
      return [...new Set(out)].slice(0, 6);
    });
    if (hits.length) failed = true;
    console.log(hits.length ? 'FAIL' : 'ok  ', scheme, route, hits.join(' | '));
  }
  await page.close();
}
await browser.close();
process.exit(failed ? 1 : 0);
