// Runs test/suite.cjs inside the installed VS Code, with a throwaway profile
// and a copy of the tank example, against a freshly built CLI.
import { execFileSync, spawn } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
await import('./grammar.mjs');
const code = [process.env.VSCODE_EXE, '/Applications/Visual Studio Code.app/Contents/MacOS/Code', '/Applications/Visual Studio Code.app/Contents/MacOS/Electron', '/usr/share/code/code'].find(f => f && existsSync(f));
if (!code) throw new Error('VS Code was not found; set VSCODE_EXE');
const tmp = mkdtempSync(path.join(process.platform === 'darwin' ? '/tmp' : tmpdir(), 'cuttle-vsc-')); // short: VS Code puts a socket here
const cli = path.join(tmp, 'cuttle'), ws = path.join(tmp, 'tank'), user = path.join(tmp, 'u');
execFileSync('go', ['build', '-o', cli, './cmd/cuttle'], { cwd: path.resolve('../..'), stdio: 'inherit' });
cpSync('../../examples/tank', ws, { recursive: true });
// Ports of its own, so a project the developer is running is left alone.
const y = path.join(ws, 'cuttle.yaml');
writeFileSync(y, readFileSync(y, 'utf8').replace('addr: localhost:8499', 'addr: localhost:18499').replace('localhost:8500 ', 'localhost:18500 ').replace('localhost:8501', 'localhost:18501').replace('name: tank\n', 'name: tank-vsc-test\n'));
mkdirSync(path.join(user, 'User'), { recursive: true });
writeFileSync(path.join(user, 'User', 'settings.json'), JSON.stringify({ 'cuttle.cliPath': cli, 'telemetry.telemetryLevel': 'off', 'update.mode': 'none', 'workbench.startupEditor': 'none', 'chat.disableAIFeatures': true }));
const env = { ...process.env, CUTTLE_CLI: cli, CUTTLE_WS: ws };
for (const k of Object.keys(env)) if (k.startsWith('VSCODE_') || k === 'ELECTRON_RUN_AS_NODE') delete env[k];
const p = spawn(code, [ws, `--extensionDevelopmentPath=${path.resolve('.')}`, `--extensionTestsPath=${path.resolve('test/suite.cjs')}`,
  `--user-data-dir=${user}`, `--extensions-dir=${path.join(tmp, 'x')}`, '--disable-extensions', '--disable-workspace-trust', '--skip-welcome', '--skip-release-notes', '--no-sandbox', '--disable-gpu'], { env, stdio: ['ignore', 'pipe', 'pipe'] });
const noise = d => process.stdout.write(String(d).split('\n').filter(l => /^\s*(ok|FAIL|Error|AssertionError|at .*suite|\+|-)/.test(l)).map(l => l + '\n').join(''));
p.stdout.on('data', noise); p.stderr.on('data', noise);
const late = setTimeout(() => { console.log('FAIL timed out'); p.kill(); }, 75_000);
p.on('close', c => { clearTimeout(late); console.log(`vscode exit ${c}`); process.exit(c ?? 1); });
