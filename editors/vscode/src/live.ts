import * as vscode from 'vscode';
import type { LanguageClient } from 'vscode-languageclient/node';

export interface Instance { path: string; state?: string; vars: Record<string, unknown>; events: Record<string, number> }
interface Anchor { line: number; kind: 'state' | 'count' | 'value'; inst: string; pin?: string }
interface Info { name?: string; servers?: string[]; anchors: Anchor[] }

const get = <T>(m: Record<string, T>, k = ''): T | undefined => {
  const f = Object.keys(m).find(x => x.toLowerCase() === k.toLowerCase());
  return f === undefined ? undefined : m[f];
};
export const show = (v: unknown): string => typeof v === 'number' && !Number.isInteger(v) ? v.toFixed(2)
  : typeof v === 'boolean' ? String(v).toUpperCase() : typeof v === 'object' ? JSON.stringify(v) : String(v);

/** Polls a running controller and puts its values beside the application. */
export class Live implements vscode.Disposable {
  private readonly deco = vscode.window.createTextEditorDecorationType({
    after: { margin: '0 0 0 2em', color: new vscode.ThemeColor('editorInlayHint.foreground') },
    rangeBehavior: vscode.DecorationRangeBehavior.ClosedOpen,
  });
  private readonly status = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 0);
  private readonly changed = new vscode.EventEmitter<Instance[]>();
  /** Fires with the merged state of the devices found, or [] when none is. */
  readonly onData = this.changed.event;
  private timer?: NodeJS.Timeout;
  private closed = false;
  private known = new Map<string, string>(); // server -> project name
  private painted = new Set<vscode.TextEditor>();
  /** What was last shown, for tests. */
  shown: string[] = [];

  constructor(private readonly client: () => LanguageClient | undefined) {
    this.status.command = 'cuttle.openDashboard';
    this.status.tooltip = 'cuttle: live values are on. Click for the dashboard.';
    this.tick();
  }

  private async tick(): Promise<void> {
    let up = false;
    try { up = await this.poll(); } catch { /* the server is restarting */ }
    if (!this.closed) this.timer = setTimeout(() => this.tick(), up ? 400 : 2000);
  }

  private async poll(): Promise<boolean> {
    const on = vscode.workspace.getConfiguration('cuttle').get('liveValues', true);
    const eds = vscode.window.visibleTextEditors.filter(e => e.document.languageId === 'cuttle' && e.document.uri.scheme === 'file');
    const uri = eds[0]?.document.uri ?? this.watch;
    const c = this.client();
    if (!on || !uri || !c) return this.clear();
    const info = await c.sendRequest<Info | null>('cuttle/live', { textDocument: { uri: uri.toString() } });
    if (!info?.servers) return this.clear();
    const all: Instance[] = [];
    const seen = await Promise.all(info.servers.map(s => this.fetchState(s, info.name ?? '')));
    for (const s of seen) if (s) all.push(...s);
    if (!seen.some(Boolean)) return this.clear();
    this.status.text = `$(pulse) ${info.name || 'cuttle'}`;
    this.status.show();
    this.changed.fire(all);
    this.shown = [];
    for (const e of eds) {
      const mine = e === eds[0] ? info : await c.sendRequest<Info | null>('cuttle/live', { textDocument: { uri: e.document.uri.toString() } });
      // Another project's file: its values are not these.
      const anchors = mine?.name === info.name ? mine?.anchors ?? [] : [];
      this.paint(e, anchors, all);
    }
    return true;
  }

  /** A document to follow when no .fb editor is visible (a diagram is open). */
  watch?: vscode.Uri;

  private async fetchState(addr: string, name: string): Promise<Instance[] | undefined> {
    const base = 'http://' + addr.replace(/^(0\.0\.0\.0|\[::\])?:/, 'localhost:');
    const read = async (p: string): Promise<any> => {
      const r = await fetch(base + p, { signal: AbortSignal.timeout(1000) });
      if (!r.ok) throw new Error(String(r.status));
      return r.json();
    };
    try {
      if (!this.known.has(base)) this.known.set(base, String((await read('/api/network')).name ?? ''));
      if (this.known.get(base) !== name) { this.known.delete(base); return undefined; } // some other project
      return (await read('/api/state')).instances;
    } catch {
      this.known.delete(base);
      return undefined;
    }
  }

  private paint(e: vscode.TextEditor, anchors: Anchor[], all: Instance[]): void {
    const text = new Map<number, string>();
    for (const a of anchors) {
      const i = all.find(x => x.path.toLowerCase() === a.inst.toLowerCase());
      if (!i) continue;
      const v = a.kind === 'state' ? i.state : a.kind === 'count' ? get(i.events, a.pin) : get(i.vars, a.pin);
      if (v === undefined || a.line >= e.document.lineCount) continue;
      const s = a.kind === 'count' ? `×${v}` : show(v);
      text.set(a.line, text.has(a.line) ? `${text.get(a.line)}  ${s}` : s);
    }
    this.shown.push(...text.values());
    e.setDecorations(this.deco, [...text].map(([line, s]) => {
      const end = e.document.lineAt(line).range.end;
      return { range: new vscode.Range(end, end), renderOptions: { after: { contentText: s } } };
    }));
    this.painted.add(e);
  }

  private clear(): boolean {
    if (this.status.text) this.changed.fire([]);
    this.status.text = '';
    this.status.hide();
    for (const e of this.painted) if (vscode.window.visibleTextEditors.includes(e)) e.setDecorations(this.deco, []);
    this.painted.clear();
    this.shown = [];
    return false;
  }

  dispose(): void {
    this.closed = true;
    clearTimeout(this.timer);
    this.deco.dispose();
    this.status.dispose();
    this.changed.dispose();
  }
}
