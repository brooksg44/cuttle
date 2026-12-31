#!/usr/bin/env node
// Runs the line closed loop: the scene's own sorter part (tools/oip_server.js) against the real controller (cuttle run),
// over Modbus TCP, and checks that every board reaches the rack for its length.
//   node tools/test_line.mjs [--seconds 60] [--speed 4] [--seed 1] [--estop S] [--pause S] [--port 15220]
// --estop strikes the e-stop that many seconds in, then recovers; --pause pauses for 8 s. CUTTLE names the
// program, VERBOSE=1 shows its log. The controller expects the scanner's Normal mode.
// It runs on a copy, on its own ports, so it doesn't disturb a controller or OIP that is running.
import { spawn } from 'node:child_process';
import { cpSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const arg = (n, d) => { const i = process.argv.indexOf('--' + n); return i > 0 ? process.argv[i + 1] : d; };
const root = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
const seconds = Number(arg('seconds', 60)), speed = arg('speed', '4'), port = Number(arg('port', 15220));
const tmp = mkdtempSync(path.join(tmpdir(), 'sawmill-')), kids = [];
const sleep = ms => new Promise(r => setTimeout(r, ms));
const sim = async q => (await fetch(`http://127.0.0.1:${port + 1}/${q}`)).json();
const plc = async () => { const s = await (await fetch(`http://127.0.0.1:${port + 2}/api/state`)).json(); return n => s.points.find(p => p.name === n)?.value; };
const press = async id => { await sim('press?id=' + id); await sleep(300); };
const until = async (what, f) => { for (let i = 0; i < 100; i++) { try { if (await f()) return; } catch {} await sleep(100); } throw new Error('timed out: ' + what); };
const start = (cmd, args) => { const k = spawn(cmd, args, { stdio: ['ignore', 'ignore', process.env.VERBOSE ? 'inherit' : 'ignore'] }); k.on('error', e => { console.error(cmd + ': ' + e.message); process.exitCode = 1; }); kids.push(k); };
let ok = false;
try {
  cpSync(path.join(root, 'cuttle'), path.join(tmp, 'cuttle'), { recursive: true });
  const map = path.join(tmp, 'cuttle', 'modbus_manifest.yaml');
  writeFileSync(map, readFileSync(map, 'utf8').replace(/host: [^,]+, port: 5020/, `host: 127.0.0.1, port: ${port}`));
  start('node', [path.join(root, 'tools/oip_server.js'), '--port', port, '--http', port + 1, '--speed', speed]);
  await until('the simulator', () => sim('state'));
  await sim('param?key=seed&value=' + arg('seed', 1));
  start(process.env.CUTTLE ?? 'cuttle', ['run', '-addr', `127.0.0.1:${port + 2}`, path.join(tmp, 'cuttle')]);
  await until('the controller', async () => (await plc())('oip__Online'));
  const go = async () => {
    await press('s1'); await until('CONTROL lamp', async () => (await sim('state')).panel.p0);
    await press('s3'); await until('RUNNING lamp', async () => (await sim('state')).panel.p1);
  };
  await go();
  const t0 = Date.now(), at = async s => { const w = t0 + s * 1000 - Date.now(); if (w > 0) await sleep(w); };
  if (arg('estop')) {
    await at(Number(arg('estop')));
    await press('s0');
    await until('everything off', async () => { const g = await sim('state'); return g.panel.p2 && !g.panel.p0 && !['3', '4', '5', '6', '7'].some(b => g.tags['%QX0.' + b]) && !g.tags['%QX1.0']; });
    await press('s0'); await press('s5');
    await until('E-STOP lamp off', async () => !(await sim('state')).panel.p2);
    await go();
  }
  if (arg('pause')) { await at(Number(arg('pause'))); await press('s4'); await sleep(8000); await press('s3'); }
  await at(seconds);
  const r = (await sim('state')).report;
  const stored = r['stored 8/10/12/16'].split(' / ').map(Number).reduce((a, b) => a + b, 0);
  ok = r.missorted === 0 && r.overruns === 0 && stored >= Math.floor(seconds * speed / 60 * (arg('estop') ? 1.5 : 3));
  console.log(`${ok ? 'PASS' : 'FAIL'} seed ${arg('seed', 1)}${['estop', 'pause'].map(k => arg(k) ? ` ${k} ${arg(k)}` : '').join('')}: made ${r['boards made']}, stored 8/10/12/16 ${r['stored 8/10/12/16']}, missorted ${r.missorted}, overruns ${r.overruns}`);
} catch (e) { console.error('FAIL', e.message); } finally {
  for (const k of kids.reverse()) { k.kill(); await sleep(300); }   // the controller first, so its outputs go off
  rmSync(tmp, { recursive: true, force: true });
}
process.exit(ok ? 0 : 1);
