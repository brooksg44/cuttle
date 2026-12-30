import { randomBytes } from 'node:crypto';
import * as vscode from 'vscode';
import type { LanguageClient } from 'vscode-languageclient/node';
import type { Instance, Live } from './live';

interface Model { kind: string; name: string; uri: string; instances: string[] }

/** One panel, following the cursor until a type is opened from inside it. */
export class Diagram implements vscode.Disposable {
  private panel?: vscode.WebviewPanel;
  private doc?: vscode.Uri;
  private name = '';     // a type opened by double-click; '' follows the cursor
  private line = 0;
  private last = '';
  private subs: vscode.Disposable[];
  /** The last model drawn and message received, for tests. */
  model?: Model;
  drawn?: { shapes: number; error?: string };

  constructor(private readonly ext: vscode.Uri, private readonly client: () => LanguageClient | undefined, private readonly live: Live) {
    let t: NodeJS.Timeout | undefined;
    const soon = () => { clearTimeout(t); t = setTimeout(() => this.refresh(), 200); };
    this.subs = [
      vscode.workspace.onDidChangeTextDocument(e => { if (e.document.languageId === 'cuttle') soon(); }),
      vscode.window.onDidChangeTextEditorSelection(e => {
        if (!this.panel || e.textEditor.document.languageId !== 'cuttle' || e.textEditor.document.uri.scheme !== 'file') return;
        // Only the user's own moves; revealing source from the diagram isn't one.
        if (e.kind === undefined) return;
        this.doc = e.textEditor.document.uri;
        this.line = e.selections[0].active.line;
        this.name = '';
        soon();
      }),
      live.onData(d => this.send(d)),
    ];
  }

  async show(ed: vscode.TextEditor): Promise<void> {
    this.doc = ed.document.uri;
    this.line = ed.selection.active.line;
    this.name = this.last = '';
    if (!this.panel) {
      const p = this.panel = vscode.window.createWebviewPanel('cuttle.diagram', 'cuttle diagram', { viewColumn: vscode.ViewColumn.Beside, preserveFocus: true },
        { enableScripts: true, retainContextWhenHidden: true, localResourceRoots: [vscode.Uri.joinPath(this.ext, 'out')] });
      p.onDidDispose(() => { this.panel = undefined; this.live.watch = undefined; });
      p.webview.onDidReceiveMessage(m => this.receive(m));
      p.webview.html = this.html(p.webview);
    } else {
      this.panel.reveal(undefined, true);
      await this.refresh();
    }
  }

  private async receive(m: { type: string; line?: number; name?: string; shapes?: number; error?: string }): Promise<void> {
    if (m.type === 'ready') { this.last = ''; await this.refresh(); }
    if (m.type === 'drawn') this.drawn = { shapes: m.shapes ?? 0, error: m.error };
    if (m.type === 'open' && m.name) { this.name = m.name; await this.refresh(); }
    if (m.type === 'back') { this.name = ''; await this.refresh(); }
    if (m.type === 'reveal' && m.line && this.model) {
      const uri = vscode.Uri.parse(this.model.uri);
      const col = vscode.window.visibleTextEditors.find(e => e.document.uri.toString() === uri.toString())?.viewColumn ?? vscode.ViewColumn.One;
      const at = new vscode.Position(m.line - 1, 0);
      await vscode.window.showTextDocument(uri, { viewColumn: col, preserveFocus: true, selection: new vscode.Range(at, at) });
    }
  }

  private async refresh(): Promise<void> {
    const c = this.client();
    if (!this.panel || !this.doc || !c) return;
    let m: Model | null = null;
    try {
      m = await c.sendRequest<Model | null>('cuttle/diagram', { textDocument: { uri: this.doc.toString() }, name: this.name, position: { line: this.line, character: 0 } });
    } catch { return; }
    if (!m || !this.panel) return;
    this.live.watch = this.doc;
    const s = JSON.stringify([m, this.name]);
    if (s === this.last) return;
    this.last = s;
    this.model = m;
    this.panel.title = m.name;
    this.panel.webview.postMessage({ type: 'model', model: m, opened: !!this.name });
  }

  private send(instances: Instance[]): void {
    this.panel?.webview.postMessage({ type: 'live', instances });
  }

  private html(w: vscode.Webview): string {
    const nonce = randomBytes(16).toString('hex');
    const js = w.asWebviewUri(vscode.Uri.joinPath(this.ext, 'out', 'diagram.js'));
    return `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; script-src 'nonce-${nonce}'">
<style>
:root{--panel:var(--vscode-editor-background);--ink:var(--vscode-editor-foreground);--dim:var(--vscode-descriptionForeground);--line:var(--vscode-panel-border,#8884);--ev:var(--vscode-charts-orange,#d18616);--data:var(--vscode-charts-blue,#3794ff);--ok:var(--vscode-charts-green,#89d185)}
body{padding:0;color:var(--ink)}header{position:sticky;left:0;top:0;display:flex;gap:12px;align-items:center;padding:8px 12px}
h1{font-size:13px;margin:0}button,select{font:inherit;color:var(--vscode-button-secondaryForeground);background:var(--vscode-button-secondaryBackground);border:0;padding:3px 10px;border-radius:2px}
[hidden]{display:none}
svg text{fill:var(--ink);font:11px var(--vscode-editor-font-family,monospace)}svg .n{font:600 12px var(--vscode-font-family)}svg .d{fill:var(--dim)}svg .st{fill:var(--ok);font-weight:600}svg .v{fill:var(--data)}
svg .b{fill:var(--panel);stroke:var(--dim)}svg .b.hot{stroke:var(--ev);stroke-width:2.5}svg .dev{fill:none;stroke:var(--line);stroke-dasharray:5 4}
svg path{fill:none;stroke-width:1.4}svg .e{stroke:var(--ev)}svg .dt{stroke:var(--data);opacity:.7}svg g{cursor:pointer}
</style></head><body>
<header><button id="back" hidden>Back</button><h1 id="name"></h1><select id="inst" aria-label="Instance to watch" hidden></select><span id="note" class="d"></span></header>
<div id="host"></div>
<script nonce="${nonce}" src="${js}"></script>
<script nonce="${nonce}">
const api=acquireVsCodeApi(),$=i=>document.getElementById(i);let model,data=[];
$('back').onclick=()=>api.postMessage({type:'back'});$('inst').onchange=()=>paint();
function paint(){
  const at=$('inst').value;
  if(model.kind==='ecc')CuttleDiagram.setState(data.find(i=>i.path===at)?.state);
  // Inside a composite, its blocks are at instance.block.
  if(model.kind==='network')CuttleDiagram.update(model.app?data:at?data.filter(i=>i.path.startsWith(at+'.')&&!i.path.slice(at.length+1).includes('.')).map(i=>({...i,path:i.path.slice(at.length+1)})):[]);
}
function draw(m,opened){
  model=m;$('name').textContent=m.name;$('back').hidden=!opened;$('note').textContent='';
  const keep=$('inst').value;$('inst').replaceChildren(...m.instances.map(p=>new Option(p,p)));if(m.instances.includes(keep))$('inst').value=keep;
  $('inst').hidden=m.app||!m.instances.length;$('host').replaceChildren();
  let t;const one=line=>{clearTimeout(t);t=setTimeout(()=>api.postMessage({type:'reveal',line}),220)};
  if(m.kind==='network'&&m.blocks?.length)CuttleDiagram.network($('host'),m,(b,e)=>{if(e.detail>1&&b.kind!=='boundary'){clearTimeout(t);api.postMessage({type:'open',name:b.type})}else one(b.line)});
  else if(m.kind==='ecc')CuttleDiagram.ecc($('host'),m,x=>one(x.line));
  else $('note').textContent=m.kind==='service'?'A service block, implemented in Go: nothing inside to draw.':'Nothing to draw yet.';
  paint();
}
addEventListener('message',e=>{
  if(e.data.type==='model'){let error;try{draw(e.data.model,e.data.opened)}catch(x){error=String(x.stack||x);$('note').textContent=error}
    api.postMessage({type:'drawn',shapes:document.querySelectorAll('svg rect,svg path').length,error})}
  if(e.data.type==='live'){data=e.data.instances;if(model)paint()}});
api.postMessage({type:'ready'});
</script></body></html>`;
  }

  dispose(): void { this.subs.forEach(s => s.dispose()); this.panel?.dispose(); }
}
