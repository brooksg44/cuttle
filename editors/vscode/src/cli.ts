import * as cp from 'node:child_process';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import * as vscode from 'vscode';

/** The cuttle command: the setting, else PATH, else Go's bin directory. */
export function findCli(): string | undefined {
  const set = vscode.workspace.getConfiguration('cuttle').get<string>('cliPath', '').trim();
  if (set) return set.replace(/^~(?=\/|\\)/, os.homedir());
  const exe = process.platform === 'win32' ? 'cuttle.exe' : 'cuttle';
  const dirs = [...(process.env.PATH ?? '').split(path.delimiter), process.env.GOBIN ?? '',
    path.join(process.env.GOPATH?.split(path.delimiter)[0] || path.join(os.homedir(), 'go'), 'bin'), '/usr/local/bin', '/opt/homebrew/bin'];
  for (const d of dirs) {
    if (!path.isAbsolute(d)) continue; // never run a binary out of the workspace
    const f = path.join(d, exe);
    try {
      fs.accessSync(f, fs.constants.X_OK);
      if (fs.statSync(f).isFile()) return f;
    } catch { /* not here */ }
  }
  return undefined;
}

export interface Output { code: number | null; stdout: string; stderr: string }

export function exec(args: string[], cwd?: string, token?: vscode.CancellationToken): Promise<Output> {
  return new Promise((resolve, reject) => {
    const cli = findCli();
    if (!cli) return reject(new Error('The cuttle command was not found. Set cuttle.cliPath.'));
    const p = cp.spawn(cli, args, { cwd });
    let stdout = '', stderr = '';
    p.stdout.setEncoding('utf8').on('data', d => stdout += d);
    p.stderr.setEncoding('utf8').on('data', d => stderr += d);
    const sub = token?.onCancellationRequested(() => p.kill());
    p.on('error', e => { sub?.dispose(); reject(e); });
    p.on('close', code => { sub?.dispose(); resolve({ code, stdout, stderr }); });
  });
}

/** The nearest directory at or above file that holds a manifest. */
export function projectRoot(file: string): string | undefined {
  for (let d = path.dirname(file); ; d = path.dirname(d)) {
    if (fs.existsSync(path.join(d, 'cuttle.yaml'))) return d;
    if (d === path.dirname(d)) return undefined;
  }
}

export async function pickRoot(): Promise<string | undefined> {
  const doc = vscode.window.activeTextEditor?.document;
  const here = doc?.uri.scheme === 'file' ? projectRoot(doc.uri.fsPath) : undefined;
  if (here) return here;
  const found = (await vscode.workspace.findFiles('**/cuttle.yaml', '**/node_modules/**')).map(u => path.dirname(u.fsPath)).sort();
  if (found.length > 1) return vscode.window.showQuickPick(found, { placeHolder: 'Which cuttle project?' });
  if (!found.length) vscode.window.showErrorMessage('No cuttle.yaml in this workspace.');
  return found[0];
}
