import { unwatchFile, watchFile } from 'node:fs';
import * as path from 'node:path';
import * as vscode from 'vscode';
import { LanguageClient } from 'vscode-languageclient/node';
import { exec, findCli, pickRoot } from './cli';
import { Diagram } from './diagram';
import { Live } from './live';
import { testing } from './tests';

let client: LanguageClient | undefined;
let watched: string | undefined;
let diagram: Diagram | undefined;

async function startServer(ctx: vscode.ExtensionContext): Promise<void> {
  const old = client;
  client = undefined;
  await old?.dispose().catch(() => undefined);
  const command = findCli();
  if (!command) {
    const set = 'Set Path';
    if (await vscode.window.showWarningMessage('The cuttle command was not found, so errors, navigation and diagrams are off. Install cuttle, or say where it is.', set) === set) {
      vscode.commands.executeCommand('workbench.action.openSettings', 'cuttle.cliPath');
    }
    return;
  }
  // A newly installed cuttle should be the one in use: the old one may not know what the project now says.
  if (watched) unwatchFile(watched);
  watched = command;
  watchFile(command, { interval: 2000, persistent: false }, (now, before) => {
    if (now.mtimeMs && now.mtimeMs !== before.mtimeMs) startServer(ctx);
  });
  const c = new LanguageClient('cuttle', 'cuttle', { command, args: ['lsp'] }, {
    documentSelector: [
      { scheme: 'file', language: 'cuttle' },
      { scheme: 'file', pattern: '**/cuttle.yaml' },
      { scheme: 'file', pattern: '**/*.st' },
    ],
    synchronize: { fileEvents: watcher },
  });
  try {
    await c.start();
    client = c;
    await diagram?.refresh();
  } catch (e) {
    vscode.window.showErrorMessage(`${command} lsp did not start: ${e instanceof Error ? e.message : e}. It may be too old a version.`);
  }
}

let watcher: vscode.FileSystemWatcher;

export async function activate(ctx: vscode.ExtensionContext) {
  watcher = vscode.workspace.createFileSystemWatcher('**/{cuttle.yaml,*.yaml,*.fb,*.st}');
  const live = new Live(() => client);
  const view = diagram = new Diagram(ctx.extensionUri, () => client, live);
  const command = (id: string, f: () => unknown) => vscode.commands.registerCommand('cuttle.' + id, f);
  ctx.subscriptions.push(watcher, live, view, testing(),
    vscode.workspace.registerTextDocumentContentProvider('cuttle-stdlib', {
      provideTextDocumentContent: uri => client?.sendRequest<string>('cuttle/stdlib', { textDocument: { uri: uri.toString() } }),
    }),
    command('restartServer', () => startServer(ctx)),
    command('showDiagram', () => {
      const e = vscode.window.activeTextEditor;
      if (e?.document.languageId === 'cuttle') return view.show(e);
      vscode.window.showInformationMessage('Open a .fb file first.');
    }),
    command('toggleLive', () => {
      const cfg = vscode.workspace.getConfiguration('cuttle');
      return cfg.update('liveValues', !cfg.get('liveValues', true), vscode.ConfigurationTarget.Global);
    }),
    command('run', async () => {
      const root = await pickRoot(), cli = findCli();
      if (!root || !cli) return;
      await vscode.workspace.saveAll(false);
      const name = `cuttle: ${path.basename(root)}`;
      vscode.window.terminals.find(t => t.name === name)?.dispose();
      // The CLI is the terminal's process, so closing the terminal stops it
      // and no shell has to quote the path.
      vscode.window.createTerminal({ name, shellPath: cli, shellArgs: ['run', root], cwd: root }).show(true);
    }),
    command('openDashboard', async () => {
      const root = await pickRoot();
      if (!root || !client) return;
      const info = await client.sendRequest<{ servers?: string[] } | null>('cuttle/live', { textDocument: { uri: vscode.Uri.file(path.join(root, 'cuttle.yaml')).toString() } });
      const addr = info?.servers?.[0];
      if (addr) vscode.env.openExternal(vscode.Uri.parse('http://' + addr.replace(/^:/, 'localhost:')));
    }),
    command('newProject', async () => {
      const template = await vscode.window.showQuickPick([
        { label: 'tank', description: 'pump control, alarm and simulated plant on two devices' },
        { label: 'minimal', description: 'one device, one blinking lamp' },
        { label: 'modbus', description: 'a pump on a Modbus TCP device' }], { placeHolder: 'Template' });
      if (!template) return;
      const at = await vscode.window.showOpenDialog({ canSelectFolders: true, canSelectFiles: false, openLabel: 'Create Project Here' });
      if (!at) return;
      const name = await vscode.window.showInputBox({ prompt: 'Project name', validateInput: v => /^[A-Za-z0-9][\w-]*$/.test(v) ? undefined : 'Letters, digits, - and _' });
      if (!name) return;
      try {
        const o = await exec(['new', name, '-template', template.label], at[0].fsPath);
        if (o.code !== 0) throw new Error(o.stderr.trim());
        await vscode.commands.executeCommand('vscode.openFolder', vscode.Uri.joinPath(at[0], name), { forceNewWindow: !!vscode.workspace.workspaceFolders });
      } catch (e) { vscode.window.showErrorMessage(e instanceof Error ? e.message : String(e)); }
    }),
    vscode.workspace.onDidChangeConfiguration(e => { if (e.affectsConfiguration('cuttle.cliPath')) startServer(ctx); }),
  );
  await startServer(ctx);
  return { live, diagram }; // for the integration test
}

export function deactivate() {
  if (watched) unwatchFile(watched);
  return client?.dispose();
}
