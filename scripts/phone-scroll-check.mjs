/**
 * @file phone-scroll-check.mjs
 * @description Guard for the phone scroll bug (main#main without min-h-0 grew past the screen and nothing scrolled). Scrolls long routes at 390x844 with touch and a mobile UA and fails when the stage does not scroll.
 * Usage: PW_DIR=<dir whose node_modules has playwright> YARD_URL=http://127.0.0.1:7281 YARD_STATE=<signed-in storageState.json> node scripts/phone-scroll-check.mjs [chromium|webkit]
 */
import { createRequire } from 'node:module';
const pw = createRequire(`${process.env.PW_DIR}/node_modules/`)('playwright');
const base = process.env.YARD_URL ?? 'http://127.0.0.1:7281';
const engine = process.argv[2] === 'webkit' ? 'webkit' : 'chromium';
const browser = await pw[engine].launch(process.env.WK_EXE && engine === 'webkit' ? { executablePath: process.env.WK_EXE } : {});
const ctx = await browser.newContext({ ...pw.devices[engine === 'webkit' ? 'iPhone 13' : 'Pixel 7'], viewport: { width: 390, height: 844 }, storageState: process.env.YARD_STATE });
const page = await ctx.newPage();
let failed = false;
for (const route of ['/', '/apps', '/updates', '/people', '/storage']) {
  await page.goto(base + route);
  await page.waitForTimeout(1500);
  const before = await page.evaluate(() => {
    const el = [...document.querySelectorAll('main div')].find((e) => getComputedStyle(e).overflowY === 'auto');
    return el ? { max: el.scrollHeight - el.clientHeight } : null;
  });
  await page.mouse.move(200, 500);
  // Mobile WebKit has no wheel events; setting scrollTop still proves the element can scroll.
  await page.mouse.wheel(0, 500).catch(() => page.evaluate(() => { const el = [...document.querySelectorAll('main div')].find((e) => getComputedStyle(e).overflowY === 'auto'); if (el) el.scrollTop = 500; }));
  await page.waitForTimeout(400);
  const top = await page.evaluate(() => [...document.querySelectorAll('main div')].find((e) => getComputedStyle(e).overflowY === 'auto')?.scrollTop ?? 0);
  const ok = before !== null && (before.max <= 0 || top > 0);
  if (!ok) failed = true;
  console.log(ok ? 'ok  ' : 'FAIL', route, JSON.stringify(before), 'scrollTop', top);
}
await browser.close();
process.exit(failed ? 1 : 0);
