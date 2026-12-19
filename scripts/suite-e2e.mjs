// @file suite-e2e.mjs
// @description End-to-end test of the suite accounts contract (docs/api/suite-accounts.md): a real Yard on the fake host and a
// real Drift binary, through a real Chromium. Run it with scripts/suite-e2e.sh, which starts both and passes the environment.
import { createRequire } from 'node:module';
import { spawn } from 'node:child_process';
import { createHmac } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { freshCode } from './suite-e2e-totp.mjs';

const { chromium } = createRequire(process.env.PLAYWRIGHT_FROM + '/')('playwright');
const need = (k) => process.env[k] || (() => { throw new Error(`${k} is not set`); })();
const YARD = need('E2E_YARD'); // http://127.0.0.1:<port>
const DRIFT_PORT = Number(need('E2E_DRIFT_PORT'));
const DRIFT_BIN = need('E2E_DRIFT_BIN');
const DRIFT_DIST = need('E2E_DRIFT_DIST');
const WORK = need('E2E_WORK');
const SETUP_CODE = need('E2E_SETUP_CODE');
const SHOTS = process.env.E2E_SHOTS || path.join(WORK, 'shots');
const DRIFT = `http://127.0.0.1:${DRIFT_PORT}`;
const YARD_ORIGIN = 'https://orchard.local'; // what Yard writes into the app: the box's name
const DRIFT_ORIGIN = 'https://drift.local'; // the app's route origin
const PW = 'correct-horse-battery-1';
if (DRIFT_PORT === 8090) throw new Error('8090 is the real Drift on this machine');
fs.mkdirSync(SHOTS, { recursive: true });

const results = [];
const step = (name, ok, note = '') => { results.push({ name, ok }); console.log(`${ok ? 'PASS' : 'FAIL'} ${name}${note ? ' (' + note + ')' : ''}`); };
const check = (cond, msg) => { if (!cond) throw new Error(msg); };
// Drift allows 5 sign-in attempts a minute per address (password sign-in, setup claim and Sign in with Yard share the budget).
const attempts = [];
async function room() {
  for (;;) {
    const now = Date.now();
    while (attempts.length && now - attempts[0] > 62000) attempts.shift();
    if (attempts.length < 4) { attempts.push(now); return; }
    await new Promise((r) => setTimeout(r, 1000));
  }
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function until(fn, what, ms = 20000) {
  const end = Date.now() + ms;
  for (;;) { const v = await fn().catch(() => null); if (v) return v; if (Date.now() > end) throw new Error('timed out: ' + what); await sleep(250); }
}

const api = async (base, method, p, body, headers = {}) => {
  const r = await fetch(base + p, { method, headers: { 'content-type': 'application/json', ...headers }, body: body ? JSON.stringify(body) : undefined });
  const text = await r.text();
  let json = null; try { json = JSON.parse(text); } catch { /* not json */ }
  return { status: r.status, json };
};

let driftProc;
const seen = [];
let diagnose = async () => {};
const stopAll = async (browser) => { try { await browser?.close(); } catch { /* ignore */ } if (driftProc) driftProc.kill('SIGTERM'); };

async function main() {
  // 1. First-run setup as the owner.
  let r = await api(YARD, 'POST', '/api/yard/setup/start', { code: SETUP_CODE });
  check(r.status === 200, 'setup/start ' + r.status);
  const secret = r.json.totpSecret;
  r = await api(YARD, 'POST', '/api/yard/setup/finish', { setupToken: r.json.setupToken, name: 'jelle', email: 'jelle@example.com', password: PW, totpCode: await freshCode(secret) });
  check(r.status === 200, 'setup/finish ' + r.status);
  const ownerLogin = async () => {
    const x = await api(YARD, 'POST', '/api/yard/auth/login', { name: 'jelle', password: PW, code: await freshCode(secret) });
    check(x.status === 200, 'owner login ' + x.status);
    return x.json.token;
  };
  let tok = await ownerLogin();
  diagnose = async () => console.log('DIAG yard access', JSON.stringify((await api(YARD, 'GET', '/api/yard/access', null, { authorization: tok })).json));
  const A = () => ({ authorization: tok });
  r = await api(YARD, 'PATCH', '/api/yard/wizard', { finished: true }, A()); // the owner's first-run wizard is not under test
  check(r.status === 200, 'wizard ' + r.status);
  step('1 owner first-run setup', true);

  // 2. Install Drift (the example box ships one: take it away first), run the real binary, let the claim land.
  r = await api(YARD, 'GET', '/api/yard/suite', null, A());
  if (r.json.apps.find((a) => a.id === 'drift')?.installed) {
    await api(YARD, 'DELETE', '/api/yard/apps/drift', { deleteData: true, confirm: 'drift' }, A());
    await until(async () => !(await api(YARD, 'GET', '/api/yard/suite', null, A())).json.apps.find((a) => a.id === 'drift').installed, 'seed Drift removed');
  }
  r = await api(YARD, 'POST', '/api/yard/suite/drift/install', { household: { name: 'Home', timeZone: 'Europe/Amsterdam' }, admin: { name: 'Jelle', email: 'jelle@example.com' } }, A());
  check(r.status === 202, 'install ' + r.status);
  const envFile = path.join(WORK, 'yard/fakehost-root/srv/yard/apps/drift/.env');
  const env = Object.fromEntries(fs.readFileSync(envFile, 'utf8').split('\n').filter((l) => l.includes('=')).map((l) => [l.slice(0, l.indexOf('=')), l.slice(l.indexOf('=') + 1)]));
  const compose = fs.readFileSync(path.join(path.dirname(envFile), 'compose.yml'), 'utf8');
  console.log('INFO compose publishes', (compose.match(/127\.0\.0\.1:\d+:\d+/) || ['?'])[0], '; this test runs Drift on', DRIFT_PORT, 'and YARD_SUITE_PORTS makes Yard dial it');
  driftProc = spawn(DRIFT_BIN, ['serve', `--http=127.0.0.1:${DRIFT_PORT}`, `--dir=${path.join(WORK, 'drift-data')}`], {
    env: { ...process.env, DRIFT_SETUP_TOKEN: env.DRIFT_SETUP_TOKEN, DRIFT_SUITE_SECRET: env.DRIFT_SUITE_SECRET, DRIFT_YARD_URL: env.DRIFT_YARD_URL, DRIFT_PUBLIC_URL: env.DRIFT_PUBLIC_URL, DRIFT_SUITE_APPS: env.DRIFT_SUITE_APPS, DRIFT_FRONTEND_DIR: DRIFT_DIST },
    stdio: ['ignore', fs.openSync(path.join(WORK, 'drift.log'), 'a'), fs.openSync(path.join(WORK, 'drift.log'), 'a')],
  });
  await until(async () => (await fetch(DRIFT + '/api/health')).ok, 'Drift healthy');
  const claim = await until(async () => { const x = await api(YARD, 'GET', '/api/yard/suite/drift/claim', null, A()); return x.json?.url ? x.json.url : null; }, 'the claim link');
  const claimPath = new URL(claim).pathname;
  check(claim.startsWith(DRIFT_ORIGIN), 'claim link points at ' + DRIFT_ORIGIN + ': ' + claim.split('/claim/')[0]);

  const browser = await chromium.launch();
  const mkctx = async () => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true, viewport: { width: 1280, height: 800 } });
    const fwd = (origin, target) => ctx.route(origin + '/**', async (route) => {
      const u = new URL(route.request().url());
      try { await route.fulfill({ response: await route.fetch({ url: target + u.pathname + u.search }) }); } catch { await route.abort(); }
    });
    ctx.on('page', (pg) => seen.push(pg));
    await fwd(DRIFT_ORIGIN, DRIFT);
    await fwd(YARD_ORIGIN, YARD);
    return ctx;
  };
  try {
    const owner = await mkctx();
    const op = await owner.newPage();
    await op.goto(DRIFT_ORIGIN + claimPath);
    await op.getByRole('button', { name: /open drift/i }).waitFor({ timeout: 15000 });
    check((await op.getByLabel(/password/i).count()) === 0, 'the managed claim page has no password field');
    await room();
    await op.getByRole('button', { name: /open drift/i }).click();
    await op.waitForURL((u) => !u.pathname.startsWith('/claim'), { timeout: 15000 });
    step('2 install Drift, claim, owner opens Drift', true);

    // 3. A member in Yard with Drift = Member through the matrix.
    const person = async (linuxName, email) => {
      const x = await api(YARD, 'POST', '/api/yard/people', { linuxName, email, role: 'member', password: PW }, A());
      check(x.status === 201, `create ${linuxName}: ${x.status} ${JSON.stringify(x.json)}`);
      return x.json;
    };
    await person('mira', 'mira@example.com');
    await person('tess', 'tess@example.com');
    const yp = await owner.newPage();
    await yp.goto(YARD_ORIGIN + '/');
    await yp.getByLabel('Name or e-mail').fill('jelle');
    await yp.getByLabel('Password').fill(PW);
    await yp.getByLabel(/code from your authenticator/i).fill(await freshCode(secret));
    await yp.getByRole('button', { name: 'Sign in' }).click();
    await yp.getByLabel('Name or e-mail').waitFor({ state: 'hidden', timeout: 15000 });
    const openAccess = async () => { await yp.goto(YARD_ORIGIN + '/people'); await yp.getByText('Access', { exact: true }).click(); };
    await openAccess();
    await yp.getByRole('button', { name: /^Drift for mira: No access/i }).click();
    await yp.getByRole('radio', { name: /Member/ }).click();
    await yp.getByRole('button', { name: /^Drift for mira: Member/i }).waitFor();
    const pushKey = createHmac('sha256', Buffer.from(env.DRIFT_SUITE_SECRET, 'hex')).update('yard-suite-push-v1').digest('hex');
    const people = async () => (await api(DRIFT, 'GET', '/api/suite/people', null, { authorization: 'Suite ' + pushKey })).json?.people || [];
    const mira = await until(async () => (await people()).find((x) => x.email === 'mira@example.com' && x.role === 'member' && x.enabled), 'Drift lists mira as member');
    await until(async () => (await yp.getByText('Not sent yet').count()) === 0, 'no "Not sent yet"');
    await yp.screenshot({ path: path.join(SHOTS, '1-yard-access-matrix.png') });
    step('3 member added, Drift=Member pushed, no "Not sent yet"', true, 'sub ' + mira.sub);

    // 4. The member signs in to Drift with Yard.
    const mctx = await mkctx();
    const mp = await mctx.newPage();
    await mp.goto(DRIFT_ORIGIN + '/');
    await room();
    await mp.getByRole('button', { name: 'Continue with Yard' }).click();
    await mp.waitForURL((u) => u.origin === YARD_ORIGIN && u.pathname === '/authorize', { timeout: 15000 });
    await mp.getByLabel('Name or e-mail').fill('mira');
    await mp.getByLabel('Password').fill(PW);
    await mp.getByRole('button', { name: 'Sign in' }).click();
    await mp.waitForURL((u) => u.origin === DRIFT_ORIGIN && !u.pathname.startsWith('/suite'), { timeout: 20000 });
    const body = async (p) => (await p.locator('body').innerText());
    await until(async () => /Personal/.test(await body(mp)), 'Drift shows the member with Personal').catch(async (e) => {
      await mp.screenshot({ path: path.join(SHOTS, 'fail-member.png') });
      console.log('DIAG member page', (await body(mp)).slice(0, 400).replace(/\n+/g, ' | '));
      throw e;
    });
    const text = await body(mp);
    check(/Personal/.test(text), 'Personal workspace is visible');
    check(/Home/.test(text), 'household workspace "Home" is visible');
    await mp.screenshot({ path: path.join(SHOTS, '2-drift-member-signed-in.png') });
    step('4a member: Continue with Yard -> Yard sign-in -> /suite/callback -> Drift with Personal and Home', true);
    const authKey = await mp.evaluate(() => Object.keys(localStorage).find((k) => /auth/i.test(k)));
    const mtoken = async () => JSON.parse(await mp.evaluate((k) => localStorage.getItem(k), authKey)).token;
    const mt = await mtoken();
    let me = await api(DRIFT, 'GET', '/api/collections/users/records?perPage=1', null, { authorization: mt });
    check(me.status === 200, 'member token works before: ' + me.status);
    const roles = async (t) => ((await api(DRIFT, 'GET', '/api/collections/workspace_members/records?perPage=50', null, { authorization: t })).json?.items || []).map((i) => i.role).sort().join(',');
    check((await roles(mt)).includes('member') && !(await roles(mt)).includes('admin'), 'household role is member: ' + (await roles(mt)));

    // 6. Timing: signed in to Yard already, signed out of Drift.
    const timings = [];
    for (let i = 0; i < 3; i++) {
      await mp.evaluate(() => { localStorage.clear(); sessionStorage.clear(); });
      await mp.goto(DRIFT_ORIGIN + '/');
      const btn = mp.getByRole('button', { name: 'Continue with Yard' });
      await btn.waitFor();
      await room();
      const t0 = Date.now();
      await btn.click();
      await mp.waitForURL((u) => u.origin === DRIFT_ORIGIN && !u.pathname.startsWith('/suite'), { timeout: 20000 });
      await mp.getByText(/Personal/).first().waitFor({ timeout: 20000 });
      timings.push(Date.now() - t0);
    }
    console.log('TIMING Continue with Yard click -> Drift ready (ms):', timings.join(', '));
    step('6 timing', Math.min(...timings) <= 1000, 'ms ' + timings.join('/'));
    const mt2 = await mtoken();

    // 4b. The owner sets Drift to No access: the session ends.
    await openAccess();
    await yp.getByRole('button', { name: /^Drift for mira: Member/i }).click();
    await yp.getByRole('radio', { name: /No access/ }).click();
    await until(async () => (await people()).find((x) => x.email === 'mira@example.com' && x.enabled === false), 'Drift disables mira');
    await until(async () => (await api(DRIFT, 'GET', '/api/collections/users/records?perPage=1', null, { authorization: mt2 })).status === 401, 'mira token rejected (401)');
    await mp.goto(DRIFT_ORIGIN + '/');
    await mp.getByRole('button', { name: 'Continue with Yard' }).waitFor({ timeout: 15000 });
    await mp.screenshot({ path: path.join(SHOTS, '3-drift-session-ended.png') });
    step('4b No access in Yard ends the member Drift session (401, sign-in page)', true);

    // 4c. Admin: the role in Drift follows.
    await openAccess();
    await yp.getByRole('button', { name: /^Drift for mira: No access/i }).click();
    await yp.getByRole('radio', { name: /Admin/ }).click();
    const adm = await until(async () => (await people()).find((x) => x.email === 'mira@example.com' && x.role === 'admin' && x.enabled), 'Drift lists mira as admin');
    await room();
    await mp.getByRole('button', { name: 'Continue with Yard' }).click();
    await mp.waitForURL((u) => u.origin === DRIFT_ORIGIN && !u.pathname.startsWith('/suite'), { timeout: 20000 });
    await mp.getByText(/Personal/).first().waitFor({ timeout: 20000 });
    const after = await roles(await mtoken());
    check(after.includes('admin') && !after.includes('member'), 'household membership role is admin: ' + after);
    step('4c Admin in Yard: pushed role admin, household membership role follows', true, adm.role);

    // 5. No access at all, and the owner's password.
    const nctx = await mkctx();
    const np = await nctx.newPage();
    await np.goto(DRIFT_ORIGIN + '/');
    await np.getByRole('button', { name: 'Continue with Yard' }).click();
    await np.waitForURL((u) => u.origin === YARD_ORIGIN && u.pathname === '/authorize', { timeout: 15000 });
    await np.getByLabel('Name or e-mail').fill('tess');
    await np.getByLabel('Password').fill(PW);
    await np.getByRole('button', { name: 'Sign in' }).click();
    await np.getByText(/You don.t have Drift yet/).waitFor({ timeout: 15000 });
    check(new URL(np.url()).origin === YARD_ORIGIN, 'stays on Yard');
    await np.screenshot({ path: path.join(SHOTS, '4-yard-no-access.png') });
    step('5a member without Drift sees Yard no-access page', true);

    const octx = await mkctx();
    const opw = await octx.newPage();
    await opw.goto(DRIFT_ORIGIN + '/');
    await opw.getByRole('button', { name: 'Continue with Yard' }).waitFor({ timeout: 15000 });
    check((await opw.getByLabel(/^password$/i).count()) === 0, 'Drift shows no password form under Yard');
    check((await opw.getByRole('button', { name: /owner sign-in/i }).count()) === 0, 'Drift has no owner sign-in link');
    const refused = await opw.evaluate(async () => (await fetch('/api/collections/users/auth-with-password', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ identity: 'jelle@example.com', password: 'x' }) })).status);
    check(refused === 403, 'the owner password sign-in answers 403 (' + refused + ')');
    step('5b no password sign-in on Drift, even for the owner', true);
  } catch (e) {
    for (const [i, pg] of seen.entries()) { console.log('PAGE', i, pg.url()); await pg.screenshot({ path: path.join(SHOTS, `failed-${i}.png`) }).catch(() => {}); }
    await diagnose().catch(() => {});
    throw e;
  } finally {
    await stopAll(browser);
  }
}

main().then(
  () => { const bad = results.filter((x) => !x.ok).length; console.log(bad ? `${bad} step(s) FAILED` : 'ALL PASS'); process.exit(bad ? 1 : 0); },
  async (e) => {
    console.log('FAIL', e.message); await stopAll(); process.exit(1); },
);
