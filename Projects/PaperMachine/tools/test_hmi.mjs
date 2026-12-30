// Drives the operator screen in headless Chrome with real clicks and keys, against cuttle and tools/oip_server.js on
// ports of their own, so it doesn't disturb a running machine. About 20 s.
//
//   node tools/test_hmi.mjs          CUTTLE and CHROME name the programs, SHOTS a folder for screenshots
import { spawn } from 'node:child_process';
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import assert from 'node:assert/strict';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.join(path.dirname(fileURLToPath(import.meta.url)), '..'), tmp = mkdtempSync(path.join(os.tmpdir(), 'pm1-hmi-'));
const WEB = 18082, PLANT = 15020, chrome = process.env.CHROME ?? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome';
const sleep = ms => new Promise(r => setTimeout(r, ms)), running = new Set();
const start = (cmd, args, stdio = 'ignore') => { const p = spawn(cmd, args, { stdio }); running.add(p); p.on('error', e => { console.log('FAIL', e.message); quit(1); }); return p; };
const quit = code => { for (const p of running) p.kill(); setTimeout(() => { try { rmSync(tmp, { recursive: true, force: true }); } catch {} process.exit(code); }, 500); };
setTimeout(() => { console.log('FAIL timed out'); quit(1); }, 90_000).unref();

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
const until = async (what, f, ms = 8000) => { for (const end = Date.now() + ms; Date.now() < end; await sleep(50)) if (await f()) return; assert.fail(`timed out: ${what} | ${await js('$("step").textContent+" | "+$("banner").textContent')}`); };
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
const step = async (name, f) => { await f(); assert.deepEqual(errors, []); console.log('ok', name); };

try {
  await cdp('Runtime.enable');
  for (let i = 0; ; i++) { try { if ((await fetch(`http://127.0.0.1:${WEB}/healthz`)).ok) break; } catch { if (i > 50) throw new Error('cuttle did not start'); } await sleep(100); }
  await cdp('Page.navigate', { url: `http://127.0.0.1:${WEB}/` }); await sleep(700);
  await step('the block view is still the first page, and links to the screen', async () => {
    assert.ok(await js(`document.querySelectorAll('#net svg').length>0&&!document.getElementById('hmi').hidden`));
    await shot('blocks.png');
    await click(`document.getElementById('hmi')`); await sleep(500);
    assert.equal(await js('location.pathname'), '/hmi/');
  });
  await step('starts stopped, with only the commands that make sense', async () => {
    await shows('step', 'Stopped');
    assert.deepEqual(await js(`['Start','Stop','Thread','Reset','Break the web'].map(t=>[...document.querySelectorAll('button')].find(b=>b.textContent===t).disabled)`), [false, true, true, false, true]);
  });
  await step('Start and Stop', async () => { await click(button('Start')); await is('seq.Step', 1); await shows('step', 'Starting'); await click(button('Stop')); await is('seq.Step', 0); });
  await step('jump to the line-up, and make paper', async () => { await click(button('Jump to line-up')); await shows('step', 'Making paper'); });
  await step('a setpoint, with Enter and with Set', async () => {
    await enter('Basis weight (g/m²)', 84); await sleep(500);
    assert.equal(await js(`${named('Basis weight (g/m²)')}.value`), '84'); // live updates leave an entry alone
    assert.equal((await state())('WeightSP'), 80);
    await key('Enter', 13); await is('WeightSP', 84);
    await enter('WIC-401 gain', 0.25); await click(named('Set WIC-401 gain')); await is('WIC_Kc', 0.25);
  });
  await step('Escape gives it up, and an entry out of range is not sent', async () => {
    await enter('Moisture (%)', 7); await key('Escape', 27);
    assert.equal(await js(`${named('Moisture (%)')}.value`), '5.5');
    await enter('Moisture (%)', 55); await key('Enter', 13); await sleep(300);
    assert.equal((await state())('MoistSP'), 5.5);
    await key('Escape', 27);
  });
  await step('a loop in manual hands over its output, and the station moves the valve', async () => {
    await until('the loop to take the valve', () => js(`${named('Set Stock valve')}.offsetParent===null`), 15000);
    await click(named('WIC-401 automatic')); await is('WIC_Auto', false);
    await until('station', () => js(`${named('Set Stock valve')}.offsetParent!==null`));
    await enter('Stock valve (%)', 52); await key('Enter', 13); await is('StockManual', 52);
    await until('valve', async () => Math.abs((await state())('NCV101_Cmd') - 52) < 0.01);
    await click(named('WIC-401 automatic')); await is('WIC_Auto', true);
    await click(named('Decoupler')); await is('Decouple', true);
  });
  await step('upsets go in, and clear together', async () => {
    await enter('Steam header (kPa)', -60); await key('Enter', 13); await is('Dist_Header', -60);
    await click(button('Clear upsets')); await is('Dist_Header', 0);
  });
  await step('trends draw every line', async () => {
    await sleep(2500);
    assert.deepEqual(await js(`['tWeight','tMoist','tValves','tPress'].map(t=>[...document.querySelectorAll('#'+t+' path')].filter(p=>p.getAttribute('d').includes('L')).length)`), [3, 3, 2, 2]);
    assert.equal(await js('document.documentElement.scrollWidth<=innerWidth'), true);
    await shot('hmi-dark.png');
  });
  await step('a sheet break raises its alarm, and Thread is offered', async () => {
    await click(button('Break the web')); await shows('step', 'Sheet break'); await shows('alarms', 'Sheet break: press Thread');
    await click(button('Thread')); await is('seq.Step', 2);
  });
  await step('a refused write says why', async () => { await js(`hmi.set('PT301_Dryer',1)`); await shows('banner', 'only setpoints are writable'); await js(`hmi.set('WeightSP',84)`); await until('cleared', () => js(`$('banner').hidden`)); });
  await step('light theme', async () => { await click(button('Light')); await sleep(300); await shot('hmi-light.png'); await click(button('Dark')); });
  await step('a narrow window', async () => {
    await cdp('Emulation.setDeviceMetricsOverride', { width: 420, height: 900, deviceScaleFactor: 1, mobile: false }); await sleep(400);
    assert.equal(await js('document.documentElement.scrollWidth<=innerWidth'), true); await shot('hmi-narrow.png'); await cdp('Emulation.clearDeviceMetricsOverride');
  });
  await step('the machine lost, and back', async () => {
    machine.kill(); await shows('step', 'No machine'); await shows('banner', 'no connection to the machine');
    machine = plant(); await until('back', () => js(`$('banner').hidden`));
  });
  await step('the controller lost, and back', async () => {
    controller.kill('SIGKILL'); await shows('step', 'Controller offline');
    assert.ok(await js(`${button('Reset')}.disabled`));
    controller = control(); await until('back', () => js(`$('banner').hidden`), 15000);
  });
  quit(0);
} catch (e) { console.log('FAIL', e.message, errors.join('\n')); await shot('fail.png'); quit(1); }
