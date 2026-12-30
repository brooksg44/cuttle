// Drives the operator screen in headless Chrome with real clicks and keys, against cuttle and tools/oip_server.js on
// ports of their own, so it doesn't disturb a running machine. About 25 s; with --full it also
// waits for a unit to load, which takes 80 s.
//
//   node tools/test_hmi.mjs [--full]   CUTTLE and CHROME name the programs, SHOTS a folder for screenshots
import { spawn } from 'node:child_process';
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import assert from 'node:assert/strict';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.join(path.dirname(fileURLToPath(import.meta.url)), '..'), tmp = mkdtempSync(path.join(os.tmpdir(), 'cs410-hmi-'));
const WEB = 18081, PLANT = 15120, chrome = process.env.CHROME ?? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const sleep = ms => new Promise(r => setTimeout(r, ms)), running = new Set();
const start = (cmd, args, stdio = 'ignore') => { const p = spawn(cmd, args, { stdio }); running.add(p); p.on('error', e => { console.log('FAIL', e.message); quit(1); }); return p; };
const quit = code => { for (const p of running) p.kill(); setTimeout(() => { try { rmSync(tmp, { recursive: true, force: true }); } catch {} process.exit(code); }, 500); };
setTimeout(() => { console.log('FAIL timed out'); quit(1); }, 170_000).unref();

cpSync(path.join(root, 'cuttle'), path.join(tmp, 'cuttle'), { recursive: true });
const map = path.join(tmp, 'cuttle', 'modbus_manifest.yaml'), text = readFileSync(map, 'utf8');
assert.match(text, /port: 5020/); writeFileSync(map, text.replace(/host: [^,]+, port: 5020/, `host: 127.0.0.1, port: ${PLANT}`));
const plant = () => start(process.execPath, [path.join(root, 'tools', 'oip_server.js'), '--port', PLANT, '--http', PLANT + 1]);
const control = () => start(process.env.CUTTLE ?? 'cuttle', ['run', '-addr', `127.0.0.1:${WEB}`, path.join(tmp, 'cuttle')]);
let machine = plant(), controller = control();

const ch = start(chrome, ['--headless=new', '--no-first-run', '--disable-gpu', `--user-data-dir=${path.join(tmp, 'c')}`, '--window-size=1500,1250', '--remote-debugging-port=0', 'about:blank'], ['ignore', 'ignore', 'pipe']);
const port = await new Promise(r => { let s = ''; ch.stderr.on('data', d => { s += d; const m = /ws:\/\/127\.0\.0\.1:(\d+)/.exec(s); if (m) r(m[1]); }); });
const target = (await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()).find(t => t.type === 'page');
const sock = new WebSocket(target.webSocketDebuggerUrl); await new Promise(r => sock.onopen = r);
let n = 0; const calls = new Map(), errors = [];
sock.onmessage = e => { const m = JSON.parse(e.data); calls.get(m.id)?.(m); calls.delete(m.id); if (m.method === 'Runtime.exceptionThrown') errors.push(m.params.exceptionDetails.exception?.description); };
const cdp = (method, params = {}) => new Promise(r => { calls.set(++n, m => r(m.result)); sock.send(JSON.stringify({ id: n, method, params })); });
const js = async x => { const r = await cdp('Runtime.evaluate', { expression: x, returnByValue: true, awaitPromise: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description); return r.result.value; };
const until = async (what, f, ms = 8000) => { for (const end = Date.now() + ms; Date.now() < end; await sleep(50)) if (await f()) return; assert.fail(`timed out: ${what} | ${await js('$("state").textContent+" | "+$("banner").textContent')}`); };
const click = async find => {
  const p = await js(`(()=>{const e=${find};e.scrollIntoView({block:'nearest'});const r=e.getBoundingClientRect();return e.disabled?null:[r.x+r.width/2,r.y+r.height/2]})()`);
  assert.ok(p, 'disabled: ' + find);
  for (const type of ['mousePressed', 'mouseReleased']) await cdp('Input.dispatchMouseEvent', { type, x: p[0], y: p[1], button: 'left', clickCount: 1 });
};
const button = t => `[...document.querySelectorAll('button')].find(b=>b.textContent==='${t}')`, named = t => `document.querySelector('[aria-label="${t}"]')`;
const key = async (k, code) => { for (const type of ['keyDown', 'keyUp']) await cdp('Input.dispatchKeyEvent', { type, key: k, windowsVirtualKeyCode: code }); };
const enter = async (label, v) => { await js(`${named(label)}.focus(),${named(label)}.select()`); await cdp('Input.insertText', { text: String(v) }); };
const state = async () => { const s = await (await fetch(`http://127.0.0.1:${WEB}/api/state`)).json(); return k => s.points.find(p => p.name === k)?.value ?? s.instances.find(i => i.path === k.slice(0, k.lastIndexOf('.')))?.vars[k.slice(k.lastIndexOf('.') + 1)]; };
const is = (k, v) => until(`${k} = ${v}`, async () => (await state())(k) === v);
const shot = async f => { if (process.env.SHOTS) writeFileSync(path.join(process.env.SHOTS, f), Buffer.from((await cdp('Page.captureScreenshot')).data, 'base64')); };
const shows = (id, t) => until(`${id} shows ${t}`, () => js(`$('${id}').textContent.includes(${JSON.stringify(t)})`));
const plantDo = async q => assert.ok((await fetch(`http://127.0.0.1:${PLANT + 1}/${q}`)).ok, q);
const valve = (id, s) => until(`${id} ${s}`, () => js(`$('${id}').dataset.is==='${s}'`), 15000);
const step = async (name, f) => { await f(); assert.deepEqual(errors, []); console.log('ok', name); };

try {
  await cdp('Runtime.enable');
  for (let i = 0; ; i++) { try { if ((await fetch(`http://127.0.0.1:${WEB}/healthz`)).ok) break; } catch { if (i > 50) throw new Error('cuttle did not start'); } await sleep(100); }
  await cdp('Page.navigate', { url: `http://127.0.0.1:${WEB}/` }); await sleep(700);
  await step('the block view is still the first page, and links to the screen', async () => {
    assert.ok(await js(`document.querySelectorAll('#net svg').length>0&&!document.getElementById('hmi').hidden`));
    await click(`document.getElementById('hmi')`); await sleep(500);
    assert.equal(await js('location.pathname'), '/hmi/');
  });
  await step('starts down, with only the commands that make sense', async () => {
    await shows('state', 'Down'); await shows('mode', 'AUTO, unit 1 leads');
    assert.deepEqual(await js(`['Start station','Stop station','Reset','Start unit 1','Stop unit 1'].map(t=>document.querySelector('[aria-label="'+t+'"]').disabled)`), [false, true, false, true, true]);
    await valve('SV101', 'closed'); await valve('BV103', 'open');
  });
  await step('the station starts in manual, and no unit does', async () => {
    await plantDo('press?id=ss_auto'); await shows('mode', 'MAN'); await shows('sequencing', 'In MAN');
    await click(named('Start station')); await valve('SV101', 'moving'); await shows('state', 'Ready'); await valve('SV101', 'open');
    assert.equal((await state())('unit1.Step'), 0);
  });
  await step('a unit starts and stops from its own buttons', async () => {
    await click(named('Start unit 2')); await is('unit2.Step', 1); await shows('unit2', 'Prelube');
    assert.equal((await state())('unit1.Step'), 0);
    await click(named('Stop unit 2')); await is('unit2.Step', 13); await shows('unit2', 'Postlube');
  });
  await step('setpoints, and an entry out of range is not sent', async () => {
    await enter('Discharge setpoint (psig)', 860); await key('Enter', 13); await is('DischargeSP', 860);
    await enter('Discharge setpoint (psig)', 990); await key('Enter', 13); await sleep(300);
    assert.equal((await state())('DischargeSP'), 860); await key('Escape', 27);
    await click(`document.querySelector('summary')`); await enter('PIC-102 gain (%/psi)', 0.9); await key('Enter', 13); await is('PIC_Kp', 0.9);
  });
  await step('anti-surge in manual offers the valve', async () => {
    assert.ok(await js(`${named('Set Unit 1 recycle valve')}.offsetParent===null`));
    await click(named('Unit 1 anti-surge automatic')); await is('U1_ASC_Auto', false);
    await until('entry', () => js(`${named('Set Unit 1 recycle valve')}.offsetParent!==null`));
    await enter('Unit 1 recycle valve (%)', 30); await key('Enter', 13); await is('U1_ASC_ManualPos', 30);
    await click(named('Unit 1 anti-surge automatic')); await is('U1_ASC_Auto', true);
  });
  await step('a gas detection warns at once and shuts the station down', async () => {
    await plantDo('press?id=gd201'); await shows('alarms', 'Gas detected'); await shows('state', 'Emergency shutdown');
    await shows('alarms', 'Station ESD (gas detected)'); await shows('alarms', 'Unit 1 shut down (station ESD)'); await shows('unit1', 'Shut down'); await valve('BDV104', 'open');
    await shot('station-esd.png');
    await click(named('Reset')); await sleep(300); assert.equal((await state())('esd.ESD'), true); // the gas is still there
    await plantDo('press?id=gd201'); await is('GD201_Gas', false); await click(named('Reset')); await shows('state', 'Down'); await shows('alarms', 'No alarms');
  });
  await step('nothing is wider than the window, wide or narrow', async () => {
    assert.ok(await js('document.documentElement.scrollWidth<=innerWidth'));
    await cdp('Emulation.setDeviceMetricsOverride', { width: 420, height: 1400, deviceScaleFactor: 1, mobile: false }); await sleep(400);
    assert.ok(await js('document.documentElement.scrollWidth<=innerWidth')); await shot('station-narrow.png'); await cdp('Emulation.clearDeviceMetricsOverride');
  });
  await step('the machine lost, and back', async () => { machine.kill(); await shows('state', 'No machine'); await shows('banner', 'no connection to the machine'); machine = plant(); await until('back', () => js(`$('banner').hidden`)); });
  await step('the controller lost, and back', async () => {
    controller.kill('SIGKILL'); await shows('state', 'Controller offline'); assert.ok(await js(`${named('Reset')}.disabled`));
    controller = control(); await until('back', () => js(`$('banner').hidden`), 15000);
  });
  if (process.argv.includes('--full')) await step('in AUTO the lead unit loads by itself, and the station goes online', async () => {
    await shows('mode', 'AUTO'); await click(named('Start station'));
    await until('online', () => js(`$('state').textContent==='Online'`), 100_000); await shows('unit1', 'Loaded'); await shows('controller', 'PIC-102');
    await valve('BV103', 'closed'); await valve('C1', 'loaded'); await sleep(3000);
    assert.ok(await js(`[...document.querySelectorAll('#tMargin path')][0].getAttribute('d').includes('L')`));
    await shot('station-online.png'); await click(button('Light')); await sleep(300); await shot('station-light.png');
    await plantDo('param?key=u1Fault&value=flameout'); await shows('alarms', 'Unit 1 shut down (flame failure): clear the cause'); await shows('unit1', 'Shut down'); await valve('C1', 'tripped');
    await shot('station-trip.png');
  });
  quit(0);
} catch (e) { console.log('FAIL', e.message, errors.join('\n')); await shot('fail.png'); quit(1); }
