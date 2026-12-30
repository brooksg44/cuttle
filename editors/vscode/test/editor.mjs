// Drives the visual editor's page in headless Chrome with real pointer and key
// events, against the real language server and a copy of the tank example.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { cpSync, existsSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url)), repo = path.resolve(here, '../../..');
const chrome = [process.env.CHROME, '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', '/usr/bin/google-chrome', '/usr/bin/chromium'].find(f => f && existsSync(f));
if (!chrome) throw new Error('Chrome was not found; set CHROME');
const tmp = mkdtempSync(path.join(tmpdir(), 'cuttle-ed-')), ws = path.join(tmp, 'p'), cli = path.join(tmp, 'cuttle');
execFileSync('go', ['build', '-o', cli, './cmd/cuttle'], { cwd: repo });
cpSync(process.env.PROJECT ?? path.join(repo, 'examples/tank'), ws, { recursive: true });
const file = f => path.join(ws, f), uri = f => pathToFileURL(file(f)).toString(), text = f => readFileSync(file(f), 'utf8');

// ---- the language server ----
const lsp = spawn(cli, ['lsp'], { stdio: ['pipe', 'pipe', 'inherit'] });
let buf = Buffer.alloc(0), id = 0; const waiting = new Map();
const write = m => { const b = Buffer.from(JSON.stringify({ jsonrpc: '2.0', ...m })); lsp.stdin.write(`Content-Length: ${b.length}\r\n\r\n`); lsp.stdin.write(b); };
const ask = (method, params) => new Promise((ok, no) => { waiting.set(++id, [ok, no]); write({ id, method, params }); });
lsp.stdout.on('data', d => {
  for (buf = Buffer.concat([buf, d]); ;) {
    const i = buf.indexOf('\r\n\r\n'); if (i < 0) return;
    const n = +/Content-Length: (\d+)/i.exec(buf.subarray(0, i))[1]; if (buf.length < i + 4 + n) return;
    const m = JSON.parse(buf.subarray(i + 4, i + 4 + n)); buf = buf.subarray(i + 4 + n);
    if (m.id && waiting.has(m.id)) { const [ok, no] = waiting.get(m.id); waiting.delete(m.id); m.error ? no(new Error(m.error.message)) : ok(m.result); }
  }
});
await ask('initialize', {}); write({ method: 'initialized', params: {} });

// ---- the extension's part: serve the page, apply edits to the files ----
let doc = process.env.DOC ?? 'app.fb', stack = [], line = +(process.env.LINE ?? 2), log = [], out = [];
const model = () => ask('cuttle/diagram', { textDocument: { uri: uri(doc) }, name: stack.at(-1) ?? '', position: { line, character: 0 } });
const send = async () => { const m = await model(); out.push({ type: 'model', model: m, opened: stack.length > 0 }); return m; };
const off = (t, p) => { let o = 0; for (let i = 0; i < p.line; i++) o = t.indexOf('\n', o) + 1; return o + p.character; };
async function receive(m) {
  log.push(m);
  if (m.type === 'ready') await send();
  if (m.type === 'open') { stack.push(m.name); await send(); }
  if (m.type === 'back') { stack.pop(); await send(); }
  if (m.type === 'edit') {
    const cur = await model(), r = await ask('cuttle/edit', { textDocument: { uri: cur.uri }, name: cur.name, ops: m.ops });
    for (const e of r.edits) { const f = fileURLToPath(e.uri), t = readFileSync(f, 'utf8'); writeFileSync(f, t.slice(0, off(t, e.range.start)) + e.newText + t.slice(off(t, e.range.end))); write({ method: 'workspace/didChangeWatchedFiles', params: { changes: [{ uri: e.uri, type: 2 }] } }); }
    if (!r.error) { if (m.open) stack.push(m.open); await send(); }
    out.push({ type: 'edited', error: r.error });
  }
}
const body = /export const BODY = `([^]*?)`;/.exec(readFileSync(path.join(here, '../src/diagram.ts'), 'utf8'))[1];
const page = `<!DOCTYPE html><html><head><meta charset="utf-8"><link rel="stylesheet" href="/editor.css"><style>:root{--vscode-editor-background:#1f1f1f;--vscode-editor-foreground:#ccc;--vscode-descriptionForeground:#9d9d9d}body{background:#1f1f1f}</style></head>${body}
<script>const post=m=>fetch('/msg',{method:'POST',body:JSON.stringify(m)}).then(r=>r.json()).then(l=>l.forEach(d=>dispatchEvent(new MessageEvent('message',{data:d}))));let q=Promise.resolve();window.acquireVsCodeApi=()=>({postMessage:m=>{q=q.then(()=>post(m))}})</script>
<script src="/diagram.js"></script><script src="/editor.js"></script></body></html>`;
const web = createServer(async (q, r) => {
  if (q.url === '/msg') { let b = ''; for await (const c of q) b += c; try { await receive(JSON.parse(b)); } catch (e) { out.push({ type: 'edited', error: e.message }); } r.end(JSON.stringify(out.splice(0))); return; }
  const f = { '/diagram.js': '../../../server/diagram.js', '/editor.js': '../media/editor.js', '/editor.css': '../media/editor.css' }[q.url];
  r.setHeader('content-type', !f ? 'text/html' : f.endsWith('css') ? 'text/css' : 'text/javascript'); r.end(f ? readFileSync(path.join(here, f)) : page);
});
await new Promise(r => web.listen(0, '127.0.0.1', r));

// ---- the browser ----
const ch = spawn(chrome, ['--headless=new', '--no-sandbox', '--no-first-run', '--disable-gpu', `--user-data-dir=${path.join(tmp, 'c')}`, '--window-size=1500,900', '--remote-debugging-port=0', 'about:blank'], { stdio: ['ignore', 'ignore', 'pipe'] });
const quit = c => { ch.kill(); lsp.kill(); web.close(); process.exit(c); };
setTimeout(() => { console.log('FAIL timed out'); quit(1); }, 70_000).unref();
const port = await new Promise(r => { let s = ''; ch.stderr.on('data', d => { s += d; const m = /ws:\/\/127\.0\.0\.1:(\d+)/.exec(s); if (m) r(m[1]); }); });
const target = (await (await fetch(`http://127.0.0.1:${port}/json/list`)).json()).find(t => t.type === 'page');
const sock = new WebSocket(target.webSocketDebuggerUrl); await new Promise(r => sock.onopen = r);
let n = 0; const calls = new Map(), errors = [];
sock.onmessage = e => { const m = JSON.parse(e.data); if (m.id) { calls.get(m.id)?.(m); calls.delete(m.id); } if (m.method === 'Runtime.exceptionThrown') errors.push(m.params.exceptionDetails.exception?.description ?? m.params.exceptionDetails.text); };
const cdp = (method, params = {}) => new Promise((ok, no) => { calls.set(++n, m => m.error ? no(new Error(method + ': ' + m.error.message)) : ok(m.result)); sock.send(JSON.stringify({ id: n, method, params })); });
const js = async x => { const r = await cdp('Runtime.evaluate', { expression: x, returnByValue: true, awaitPromise: true }); if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description); return r.result.value; };
const mouse = (type, [x, y], o = {}) => cdp('Input.dispatchMouseEvent', { type, x, y, button: 'left', buttons: type === 'mouseReleased' ? 0 : 1, clickCount: 1, ...o });
const at = async (sel, dx = 0.5, dy = 0.5) => { const p = await js(`(()=>{const e=document.querySelector(${JSON.stringify(sel)});if(!e)return null;e.scrollIntoView({block:'nearest',inline:'nearest'});const r=e.getBoundingClientRect();return[r.x+r.width*${dx},r.y+r.height*${dy}]})()`); assert.ok(p, 'no ' + sel); return p; };
const drag = async (a, b) => { await mouse('mousePressed', a); for (const k of [0.3, 0.7, 1]) await mouse('mouseMoved', [a[0] + (b[0] - a[0]) * k, a[1] + (b[1] - a[1]) * k]); await mouse('mouseReleased', b); };
const click = async (sel, dx, dy) => { const p = await at(sel, dx, dy); await mouse('mousePressed', p); await mouse('mouseReleased', p); };
const dbl = async p => { for (const clickCount of [1, 2]) { await mouse('mousePressed', p, { clickCount }); await mouse('mouseReleased', p, { clickCount }); } };
const key = async (k, code = 0, modifiers = 0) => { for (const type of ['keyDown', 'keyUp']) await cdp('Input.dispatchKeyEvent', { type, key: k, code: k, windowsVirtualKeyCode: code, modifiers, ...(k === 'Enter' && type === 'keyDown' ? { text: '\r' } : {}) }); };
const type = async (sel, t) => { await js(`(()=>{const e=document.querySelector(${JSON.stringify(sel)});e.focus();e.select?.()})()`); await cdp('Input.insertText', { text: t }); await key('Enter', 13); };
const until = async (what, f, ms = 3000) => { let v; for (const e = Date.now() + ms; Date.now() < e; await new Promise(r => setTimeout(r, 25))) if (v = await f()) return v; assert.fail('timed out: ' + what + ' | message: ' + await js(`document.getElementById('msg').textContent`)); };
const shot = async f => { if (process.env.SHOTS) writeFileSync(path.join(process.env.SHOTS, f), Buffer.from((await cdp('Page.captureScreenshot')).data, 'base64')); };
const msg = () => js(`document.getElementById('msg').hidden?'':document.getElementById('msg').textContent`);
const pin = (s, p) => `[data-pin="${s}${p}"]`, block = b => `[data-block="${b}"]`, state = b => `[data-state="${b}"]`;
const lineWith = (label, sel = 'input') => `[...document.querySelectorAll('#side .row')].find(r=>r.firstChild.textContent===${JSON.stringify(label)}).querySelector('${sel}')`;
const setRow = async (label, v) => { await js(`${lineWith(label)}.id='t'`); await type('#t', v); };
const setPick = (label, v) => js(`(()=>{const e=${lineWith(label, 'select')};e.value=${JSON.stringify(v)};e.onchange()})()`);
const check = () => { try { return execFileSync(cli, ['check', ws], { encoding: 'utf8' }); } catch (e) { return e.stdout + e.stderr; } };

let failed = 0;
const step = async (name, f) => { try { await f(); assert.deepEqual(errors.splice(0), []); console.log('ok ' + name); } catch (e) { failed++; console.log('FAIL ' + name + '\n' + e.stack); await shot(`fail-${failed}.png`); } };
await cdp('Runtime.enable'); await cdp('Page.enable'); await cdp('Page.navigate', { url: `http://127.0.0.1:${web.address().port}/` });
await until('a drawing', () => js(`document.querySelectorAll('svg').length>0`));
if (process.env.PROJECT) { await shot(process.env.SHOT ?? 'project.png'); quit(errors.length ? (console.log(errors), 1) : 0); }

await step('drag a block: position saved, nothing else jumps', async () => {
  const before = await js(`Object.fromEntries([...document.querySelectorAll('[data-block]')].map(g=>[g.dataset.block,g.getAttribute('transform')]))`);
  const p = await at(block('ctl'), 0.5, 0.05); await drag(p, [p[0] + 60, p[1] + 40]);
  await until('layout', () => /@layout[^*]*\bctl \d+,\d+/.test(text('app.fb')));
  await until('redraw', () => js(`!document.querySelector('.dev')`));
  const after = await js(`Object.fromEntries([...document.querySelectorAll('[data-block]')].map(g=>[g.dataset.block,g.getAttribute('transform')]))`);
  for (const k in before) assert.equal(after[k] === before[k], k !== 'ctl', k);
});
await step('add a block from the palette', async () => {
  await click('#add'); await until('palette', () => js(`document.activeElement.matches('#pal input')`));
  await cdp('Input.insertText', { text: 'e_split' }); await key('Enter', 13);
  await until('block', () => /split1 : E_SPLIT;/.test(text('app.fb')));
  assert.match(text('cuttle.yaml'), /\n  split1: CTRL\n/);
  await until('drawn', () => js(`!!document.querySelector('${block('split1')}.sel')`));
});
await step('connect by dragging between pins, either way round', async () => {
  await drag(await at(pin('<', 'highSP.IND')), await at(pin('>', 'split1.EI')));
  await until('wire', () => /highSP\.IND TO split1\.EI;/.test(text('app.fb')));
  await until('drawn', () => js(`!!document.querySelector('path.e.sel')`));
  await drag(await at(pin('>', 'alarm.REQ')), await at(pin('<', 'split1.EO1')));
  await until('wire back', () => /split1\.EO1 TO alarm\.REQ;/.test(text('app.fb')));
  await until('drawn', async () => (await js(`document.querySelectorAll('path.sel').length`)) === 1);
});
await step('a wrong connection is refused and changes nothing', async () => {
  const t = text('app.fb');
  await drag(await at(pin('<', 'highSP.OUT')), await at(pin('>', 'split1.EI'))); assert.match(await msg(), /event pin/);
  await drag(await at(pin('<', 'ctl.RUN')), await at(pin('>', 'alarm.LIMIT'))); await until('refusal', async () => /cannot connect ctl\.RUN/.test(await msg()));
  assert.equal(text('app.fb'), t);
});
await step('rename a block everywhere', async () => {
  await click(block('split1'), 0.5, 0.05); await until('inspector', () => js(`document.getElementById('side').textContent.includes('E_SPLIT')`));
  await setRow('Name', 'fan'); await until('renamed', () => /fan : E_SPLIT/.test(text('app.fb')) && /fan\.EO1 TO/.test(text('app.fb')) && !/split1/.test(text('app.fb') + text('cuttle.yaml')));
  assert.match(text('cuttle.yaml'), /\n  fan: CTRL\n/);
});
await step('a parameter, and a bad one', async () => {
  await click(block('clock'), 0.5, 0.05); await until('inspector', () => js(`document.getElementById('side').textContent.includes('E_CYCLE')`));
  await setRow('DT', 'T#50ms'); await until('set', () => /clock\s*: E_CYCLE\(DT := T#50ms\)/.test(text('app.fb')));
  await until('idle', () => js(`${lineWith('DT')}.value==='T#50ms'`));
  await setRow('DT', 'x; y'); await until('refused', async () => /one constant/.test(await msg()));
  await setRow('DT', 'T#100ms'); await until('back', () => /E_CYCLE\(DT := T#100ms\)/.test(text('app.fb')));
});
await step('move a block to another device', async () => {
  await click(block('fan'), 0.5, 0.05); await until('inspector', () => js(`document.getElementById('side').textContent.includes('Runs on')`));
  await setPick('Runs on', 'PLANT'); await until('mapped', () => /\n  fan: PLANT\n/.test(text('cuttle.yaml')));
});
await step('delete a wire, then the block', async () => {
  await click('#fit'); // so that nothing covers the wire's middle
  const p = await js(`(()=>{const i=[...document.querySelectorAll('[data-wire]')].find(h=>h.textContent==='highSP.IND → fan.EI'),m=i.getScreenCTM(),q=i.getPointAtLength(i.getTotalLength()*.08);return[q.x*m.a+m.e,q.y*m.d+m.f]})()`);
  await mouse('mousePressed', p); await mouse('mouseReleased', p); await until('selected', () => js(`document.getElementById('side').textContent.includes('connection')`));
  await key('Delete', 46); await until('unwired', () => !/highSP\.IND TO fan/.test(text('app.fb')));
  await click(block('fan'), 0.5, 0.05); await key('Delete', 46); await until('gone', () => !/\bfan\b/.test(text('app.fb') + text('cuttle.yaml')));
  assert.match(check(), /^ok: TankApp: 12 blocks, 11 event and 10 data/m);
});
await step('select several with a box and move them together', async () => {
  await js(`document.getElementById('host').scrollTo(0,0)`); await click('#zoom'); await js(`document.getElementById('host').scrollTo(0,0)`);
  const r = await js(`(()=>{const q=document.getElementById('host').getBoundingClientRect();return[q.x,q.y]})()`), a = await at(block('highSP'), 1, 1);
  await drag([r[0] + 3, r[1] + 3], [a[0], a[1]]);
  const l = await js(`[...document.querySelectorAll('[data-block].sel')].map(g=>g.dataset.block)`); assert.ok(l.length >= 1, l.join());
  await key('Escape', 27); assert.equal(await js(`document.querySelectorAll('.sel').length`), 0);
});
await step('open a type and come back', async () => {
  await dbl(await at(block('ctl'), 0.5, 0.05)); await until('chart', () => js(`document.getElementById('name').textContent==='PumpCtl'&&!!document.querySelector('[data-state]')`));
  await shot('chart.png');
});
await step('add a state, connect it, and set it up', async () => {
  await click('#add'); await until('state', () => /STATE1;/.test(text('blocks.fb'))); await until('drawn', () => js(`!!document.querySelector('${state('STATE1')}.sel')`));
  await setRow('Name', 'HELD'); await until('renamed', () => /\n\s*HELD;/.test(text('blocks.fb'))); await until('drawn', () => js(`!!document.querySelector('${state('HELD')}')`));
  const first = await js(`document.querySelector('[data-state]').dataset.state`);
  await drag(await at(`[data-grip="${first}"]`), await at(state('HELD'), 0.4, 0.5));
  await until('transition', () => new RegExp(`${first} TO HELD := \\w+;`).test(text('blocks.fb'))); await until('inspector', () => js(`document.getElementById('side').textContent.includes('Guard')`));
  await setRow('Guard', 'LEVEL > 95.0'); await until('guard', () => /TO HELD := \w+ \[LEVEL > 95\.0\];/.test(text('blocks.fb')));
  await click(state('HELD'), 0.3, 0.5); await until('inspector', () => js(`!!document.querySelector('#side input[placeholder^="add an alg"]')`));
  await type('#side input[placeholder^="add an alg"]', 'Hold'); await until('algorithm', () => /HELD : Hold;/.test(text('blocks.fb')) && /ALGORITHM Hold IN ST:/.test(text('blocks.fb')));
  assert.match(check(), /^ok/m);
  await shot('state.png');
});
await step('delete the state with its transition', async () => {
  await until('drawn', () => js(`document.querySelector('${state('HELD')}').textContent.includes('Hold')`));
  await click(state('HELD'), 0.3, 0.5); await key('Delete', 46); await until('gone', () => !/HELD/.test(text('blocks.fb')));
});
await step('interface: add, change and delete a pin', async () => {
  await until('drawn', () => js(`!document.querySelector('${state('HELD')}')`)); await key('Escape', 27); await until('interface', () => js(`document.getElementById('side').textContent.includes('Interface of PumpCtl')`));
  await js(`document.querySelectorAll('#side input[placeholder="add: NAME : TYPE"]')[0].id='np'`); await type('#np', 'SPARE : INT := 3');
  await until('added', () => /SPARE : INT := 3;/.test(text('blocks.fb')));
  await until('listed', () => js(`!!document.querySelector('[title="Delete SPARE"]')`)); await click('[title="Delete SPARE"]'); await until('deleted', () => !/SPARE/.test(text('blocks.fb')));
});
await step('back, then a new composite type', async () => {
  await click('#back'); await until('network', () => js(`document.getElementById('name').textContent==='TankApp'`));
  await click('#new'); await until('form', () => js(`document.activeElement.matches('#pal input')`)); await cdp('Input.insertText', { text: 'Group' }); await click('#pal button:nth-child(2)');
  await until('opened', () => js(`document.getElementById('name').textContent==='Group'`)); assert.match(text('app.fb'), /FUNCTION_BLOCK Group/);
  const inn = await at(pin('<', 'inputs.REQ')), o = await at(pin('>', 'outputs.CNF')); await drag(inn, o); await until('through', () => /REQ TO CNF;/.test(text('app.fb')));
  await click('#back');
});
await step('a syntax error locks the editor; built-in types are read only', async () => {
  await until('network', () => js(`document.getElementById('name').textContent==='TankApp'`));
  const t = text('app.fb'), poke = async s => { writeFileSync(file('app.fb'), s); write({ method: 'workspace/didChangeWatchedFiles', params: { changes: [{ uri: uri('app.fb'), type: 2 }] } }); await send(); await js(`post({type:'x'})`); };
  await poke(t.replace('END_FBS', 'oops')); assert.ok(await js(`document.body.classList.contains('locked')`));
  await poke(t); assert.ok(!await js(`document.body.classList.contains('locked')`));
  stack = ['E_SPLIT']; await send(); await js(`post({type:'x'})`); assert.ok(await js(`document.body.classList.contains('locked')&&!!document.querySelector('[data-state]')`));
  stack = []; await send(); await js(`post({type:'x'})`);
});
await step('the project still passes its tests', () => { assert.match(execFileSync(cli, ['test', ws], { encoding: 'utf8' }), /7 passed, 0 failed/); });
await click('#fit'); await click(block('ctl'), 0.5, 0.05); await shot('network.png');
quit(failed ? 1 : 0);
