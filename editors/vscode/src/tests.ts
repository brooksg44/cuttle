import * as path from 'node:path';
import * as vscode from 'vscode';
import { exec, projectRoot } from './cli';

interface Result { file: string; name: string; failures: string[] }

/** *_test.yaml beside a cuttle.yaml, in the Testing view. */
export function testing(): vscode.Disposable {
  const ctl = vscode.tests.createTestController('cuttle', 'cuttle');
  const load = async (uri: vscode.Uri) => {
    // The runner reads only the project's own directory, not below it.
    if (projectRoot(uri.fsPath) !== path.dirname(uri.fsPath)) return;
    let text: string;
    try { text = new TextDecoder().decode(await vscode.workspace.fs.readFile(uri)); } catch { ctl.items.delete(uri.toString()); return; }
    const file = ctl.createTestItem(uri.toString(), vscode.workspace.asRelativePath(uri), uri);
    text.split('\n').forEach((l, n) => {
      const m = /^\s*-\s+name:\s*(.+?)\s*$/.exec(l);
      if (!m) return;
      const name = m[1].replace(/\s+#.*$/, '').replace(/^(['"])(.*)\1$/, '$2');
      const t = ctl.createTestItem(`${uri}#${n}`, name, uri);
      t.range = new vscode.Range(n, 0, n, l.length);
      file.children.add(t);
    });
    ctl.items.add(file);
  };
  const scan = async () => { await Promise.all((await vscode.workspace.findFiles('**/*_test.yaml', '**/node_modules/**')).map(load)); };
  ctl.resolveHandler = item => item ? undefined : scan();
  ctl.refreshHandler = async () => { ctl.items.replace([]); await scan(); };
  const w = vscode.workspace.createFileSystemWatcher('**/*_test.yaml');
  w.onDidChange(load); w.onDidCreate(load); w.onDidDelete(u => ctl.items.delete(u.toString()));

  ctl.createRunProfile('Run', vscode.TestRunProfileKind.Run, async (req, token) => {
    await vscode.workspace.saveAll(false); // the CLI reads from disk
    const run = ctl.createTestRun(req);
    const want: vscode.TestItem[] = [], skip = new Set(req.exclude);
    const gather = (t: vscode.TestItem) => { if (skip.has(t)) return; if (t.children.size) t.children.forEach(gather); else want.push(t); };
    if (req.include) req.include.forEach(gather); else ctl.items.forEach(gather);
    const dirs = new Map<string, vscode.TestItem[]>();
    for (const t of want) {
      const d = path.dirname(t.uri!.fsPath);
      dirs.set(d, [...dirs.get(d) ?? [], t]);
      run.started(t);
    }
    for (const [dir, items] of dirs) {
      try {
        const o = await exec(['test', '-json'], dir, token);
        const got = o.stdout.split('\n').filter(l => l.startsWith('{')).map(l => JSON.parse(l) as Result);
        for (const t of items) {
          const r = got.find(g => g.name === t.label && g.file === path.basename(t.uri!.fsPath));
          if (!r) run.errored(t, new vscode.TestMessage(o.stderr.trim() || 'The test did not run.'));
          else if (r.failures.length) run.failed(t, r.failures.map(f => { const m = new vscode.TestMessage(f); m.location = new vscode.Location(t.uri!, t.range!); return m; }));
          else run.passed(t);
        }
      } catch (e) { items.forEach(t => run.errored(t, new vscode.TestMessage(String(e)))); }
    }
    run.end();
  }, true);
  scan();
  return vscode.Disposable.from(ctl, w);
}
