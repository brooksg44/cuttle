import { randomBytes } from 'node:crypto';
import * as vscode from 'vscode';
import type { LanguageClient } from 'vscode-languageclient/node';
import type { Instance, Live } from './live';

interface Model { kind: string; name: string; uri: string; instances: string[]; blocks?: { name: string; at?: [number, number] }[]; transitions?: unknown[] }
interface Range { start: vscode.Position; end: vscode.Position }
interface Reply { edits: { uri: string; range: Range; newText: string }[]; error?: string }
interface Msg { type: string; line?: number; name?: string; shapes?: number; error?: string; ops?: { do: string }[]; open?: string }
/** One change made here, as whole texts, so it can be taken back. */
type Step = { uri: string; before: string; after: string }[];

/** The visual editor: one panel, following the cursor until a type is opened from inside it. */
export class Diagram implements vscode.Disposable {
  private panel?: vscode.WebviewPanel;
  private doc?: vscode.Uri;
  private stack: string[] = []; // types opened by double-click, the last one shown
  private current = '';         // the type at the cursor when it last moved
  private line = 0;
  private last = '';
  private done: Step[] = [];
  private undone: Step[] = [];
  private queue: Promise<unknown> = Promise.resolve();
  private subs: vscode.Disposable[];
  /** The last model drawn and message received, for tests. */
  model?: Model;
  drawn?: { shapes: number; error?: string };
  said?: string;

  constructor(private readonly ext: vscode.Uri, private readonly client: () => LanguageClient | undefined, private readonly live: Live) {
    let t: NodeJS.Timeout | undefined;
    const soon = () => { clearTimeout(t); t = setTimeout(() => this.refresh(), 200); };
    this.subs = [
      vscode.workspace.onDidChangeTextDocument(e => { if (e.document.languageId === 'cuttle' || e.document.fileName.endsWith('cuttle.yaml')) soon(); this.title(); }),
      vscode.workspace.onDidSaveTextDocument(() => this.title()),
      vscode.window.onDidChangeTextEditorSelection(e => {
        if (!this.panel || e.textEditor.document.languageId !== 'cuttle' || e.textEditor.document.uri.scheme !== 'file') return;
        // Only the user's own moves; revealing source from the diagram isn't one.
        if (e.kind === undefined) return;
        this.doc = e.textEditor.document.uri;
        this.line = e.selections[0].active.line;
        this.stack = [];
        this.current = '';
        soon();
      }),
      // What kept the project from being drawn may have been put right.
      vscode.languages.onDidChangeDiagnostics(() => { if (this.panel && !this.model) soon(); }),
      live.onData(d => this.panel?.webview.postMessage({ type: 'live', instances: d as Instance[] })),
    ];
  }

  async show(ed: vscode.TextEditor): Promise<void> {
    this.doc = ed.document.uri;
    this.line = ed.selection.active.line;
    this.stack = [];
    this.current = this.last = '';
    if (!this.panel) {
      const p = this.panel = vscode.window.createWebviewPanel('cuttle.diagram', 'cuttle', { viewColumn: vscode.ViewColumn.Beside, preserveFocus: true },
        { enableScripts: true, retainContextWhenHidden: true, localResourceRoots: [vscode.Uri.joinPath(this.ext, 'out')] });
      p.onDidDispose(() => { this.panel = undefined; this.model = undefined; this.live.watch = undefined; });
      p.webview.onDidReceiveMessage(m => this.receive(m));
      p.webview.html = this.html(p.webview);
    } else {
      this.panel.reveal(undefined, true);
      await this.refresh();
    }
  }

  /** Handles one message from the panel. Changes run one at a time. */
  async receive(m: Msg): Promise<void> {
    switch (m.type) {
      case 'ready': this.last = ''; return this.refresh();
      case 'drawn': this.drawn = { shapes: m.shapes ?? 0, error: m.error }; return;
      case 'open': if (m.name) { this.stack.push(m.name); await this.refresh(); } return;
      case 'back': this.stack.pop(); return this.refresh();
      case 'reveal': case 'goto': return this.reveal(m.line ?? 1, m.type === 'goto');
      case 'edit': case 'undo': case 'redo': case 'save':
        this.queue = this.queue.then(() => this.change(m)).catch(e => this.panel?.webview.postMessage({ type: 'edited', error: String(e instanceof Error ? e.message : e) }));
        await this.queue;
    }
  }

  private async change(m: Msg): Promise<void> {
    if (m.type === 'save') {
      for (const u of this.touched()) await (await vscode.workspace.openTextDocument(vscode.Uri.parse(u))).save();
      return this.title();
    }
    if (m.type === 'edit') {
      const error = await this.edit(m.ops ?? []);
      if (!error && m.open) this.stack.push(m.open);
      // The new drawing goes first, so the panel is never editable while stale.
      if (!error) await this.refresh();
      this.panel?.webview.postMessage({ type: 'edited', error });
      return;
    }
    const from = m.type === 'undo' ? this.done : this.undone, to = m.type === 'undo' ? this.undone : this.done;
    const step = from.pop();
    if (!step) return;
    const flip = step.map(s => ({ uri: s.uri, before: s.after, after: s.before }));
    for (const s of flip) {
      const d = await vscode.workspace.openTextDocument(vscode.Uri.parse(s.uri));
      if (d.getText() !== s.before) {
        from.length = to.length = 0;
        this.panel?.webview.postMessage({ type: 'say', text: `The text was changed since. Use ${m.type} in the text editor.` });
        return;
      }
    }
    if (await this.write(flip)) to.push(flip);
    await this.refresh();
  }

  private async edit(ops: { do: string }[]): Promise<string | undefined> {
    const c = this.client(), name = this.model?.name;
    if (!c || !this.model) return 'The language server is not running.';
    const r = await c.sendRequest<Reply>('cuttle/edit', { textDocument: { uri: this.model.uri }, name, ops });
    if (r.error) return r.error;
    const step: Step = [];
    for (const e of r.edits) {
      const d = await vscode.workspace.openTextDocument(vscode.Uri.parse(e.uri)), before = d.getText();
      const at = (p: vscode.Position) => d.offsetAt(new vscode.Position(p.line, p.character));
      step.push({ uri: e.uri, before, after: before.slice(0, at(e.range.start)) + e.newText + before.slice(at(e.range.end)) });
    }
    if (!step.length) return undefined;
    if (!await this.write(step)) return 'VS Code did not accept the change.';
    this.done.push(step);
    if (this.done.length > 200) this.done.shift();
    this.undone = [];
    return undefined;
  }

  /** Replaces only what differs, so cursors and folds elsewhere stay put. */
  private async write(step: Step): Promise<boolean> {
    const w = new vscode.WorkspaceEdit();
    for (const { uri, before, after } of step) {
      const d = await vscode.workspace.openTextDocument(vscode.Uri.parse(uri));
      let a = 0, b = 0;
      const n = Math.min(before.length, after.length);
      while (a < n && before[a] === after[a]) a++;
      while (b < n - a && before[before.length - 1 - b] === after[after.length - 1 - b]) b++;
      w.replace(d.uri, new vscode.Range(d.positionAt(a), d.positionAt(before.length - b)), after.slice(a, after.length - b));
    }
    return vscode.workspace.applyEdit(w);
  }

  private touched(): Set<string> {
    const s = new Set<string>(this.model ? [this.model.uri] : []);
    for (const x of [...this.done, ...this.undone]) for (const f of x) s.add(f.uri);
    return s;
  }

  private title(): void {
    if (!this.panel || !this.model) return;
    const open = new Set([...this.touched()].map(u => vscode.Uri.parse(u).toString()));
    const dirty = vscode.workspace.textDocuments.some(d => d.isDirty && open.has(d.uri.toString()));
    this.panel.title = (dirty ? '● ' : '') + this.model.name;
  }

  private async reveal(line: number, focus: boolean): Promise<void> {
    if (!this.model) return;
    const uri = vscode.Uri.parse(this.model.uri);
    const seen = vscode.window.visibleTextEditors.find(e => e.document.uri.toString() === uri.toString());
    if (!focus && !seen) return; // a click selects; it doesn't open files
    const at = new vscode.Position(line - 1, 0);
    await vscode.window.showTextDocument(uri, { viewColumn: seen?.viewColumn ?? vscode.ViewColumn.One, preserveFocus: !focus, selection: new vscode.Range(at, at) });
  }

  /** Says why there is no picture, unless an earlier one is still up. */
  private none(text: string): void {
    if (this.model) return;
    this.said = text;
    this.panel?.webview.postMessage({ type: 'none', text });
  }

  private why(): string {
    const doc = this.doc?.path ?? '';
    for (const [uri, ds] of vscode.languages.getDiagnostics()) {
      const e = ds.find(d => d.severity === vscode.DiagnosticSeverity.Error);
      if (e && uri.path.endsWith('/cuttle.yaml') && doc.startsWith(uri.path.slice(0, -'cuttle.yaml'.length))) return `Nothing to draw until this is fixed: ${e.message}`;
    }
    return 'Nothing to draw: there is no block or application in this file yet.';
  }

  async refresh(): Promise<void> {
    const c = this.client();
    if (!this.panel || !this.doc) return;
    if (!c) return this.none('The cuttle language server is not running.');
    const ask = (name: string) => c.sendRequest<Model | null>('cuttle/diagram', { textDocument: { uri: this.doc!.toString() }, name, position: { line: this.line, character: 0 } });
    let m: Model | null = null;
    try {
      while (this.stack.length && !(m = await ask(this.stack[this.stack.length - 1]))) this.stack.pop(); // renamed or deleted
      // Edits move lines about, so stay with the type, not the line.
      m ??= (this.current ? await ask(this.current) : null) ?? await ask('');
    } catch (e) { return this.none(e instanceof Error ? e.message : String(e)); }
    if (!this.panel) return;
    if (!m) return this.none(this.why());
    if (!this.stack.length) this.current = m.name;
    this.live.watch = this.doc;
    const opened = this.stack.length > 0, s = JSON.stringify([m, opened]);
    this.model = m;
    this.title();
    if (s === this.last) return;
    this.last = s;
    this.panel.webview.postMessage({ type: 'model', model: m, opened });
  }

  private html(w: vscode.Webview): string {
    const nonce = randomBytes(16).toString('hex');
    const at = (f: string) => w.asWebviewUri(vscode.Uri.joinPath(this.ext, 'out', f));
    return `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src ${w.cspSource} 'unsafe-inline'; script-src 'nonce-${nonce}'">
<link rel="stylesheet" href="${at('editor.css')}"></head>${BODY}
<script nonce="${nonce}" src="${at('diagram.js')}"></script>
<script nonce="${nonce}" src="${at('editor.js')}"></script></body></html>`;
  }

  dispose(): void { this.subs.forEach(s => s.dispose()); this.panel?.dispose(); }
}

export const BODY = `<body>
<header><button id="back" hidden>Back</button><h1 id="name"></h1><select id="inst" aria-label="Instance to watch" hidden></select>
<button id="add" class="edit">Add block</button><button id="new" class="edit">New type</button><button id="tidy" class="edit" title="Forget the positions and lay it out again">Arrange</button>
<button id="out" aria-label="Zoom out">−</button><button id="zoom" title="Actual size">100%</button><button id="in" aria-label="Zoom in">+</button><button id="fit">Fit</button>
<span id="note"></span></header>
<div id="msg" role="alert" hidden></div>
<main><div id="host" tabindex="0" aria-label="Diagram"></div><aside id="side" aria-label="Properties"></aside><div id="pal" hidden></div></main>`;
