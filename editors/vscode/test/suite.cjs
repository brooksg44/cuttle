const assert = require('node:assert/strict'), cp = require('node:child_process'), path = require('node:path'), vscode = require('vscode');
const ws = process.env.CUTTLE_WS, file = n => vscode.Uri.file(path.join(ws, n));
const until = async (what, f, ms = 10000) => {
  for (const end = Date.now() + ms; Date.now() < end; await new Promise(r => setTimeout(r, 50))) { const v = await f(); if (v) return v; }
  assert.fail('timed out: ' + what);
};
exports.run = async () => {
  const step = async (name, f) => { try { await f(); console.log('ok ' + name); } catch (e) { console.log('FAIL ' + name + '\n' + e.stack); throw e; } };
  const ext = vscode.extensions.getExtension('brooksg44.cuttle-iec61499');
  const { live, diagram } = await ext.activate();
  const app = await vscode.workspace.openTextDocument(file('app.fb'));
  const ed = await vscode.window.showTextDocument(app);
  const at = s => app.positionAt(app.getText().indexOf(s) + 1);
  await step('language', () => assert.equal(app.languageId, 'cuttle'));
  await step('definition', async () => {
    const [d] = await vscode.commands.executeCommand('vscode.executeDefinitionProvider', app.uri, at('TankSim(PERIOD'));
    assert.match((d.uri ?? d.targetUri).path, /blocks\.fb$/);
  });
  await step('built-in source opens', async () => {
    const [d] = await vscode.commands.executeCommand('vscode.executeDefinitionProvider', app.uri, at('E_CYCLE'));
    const doc = await vscode.workspace.openTextDocument(d.uri ?? d.targetUri);
    assert.match(doc.getText(), /FUNCTION_BLOCK E_CYCLE/);
  });
  await step('diagnostics appear and clear', async () => {
    const n = () => vscode.languages.getDiagnostics(app.uri).length;
    assert.equal(n(), 0);
    const pos = at('tank.CHG    TO ctl.REQ');
    await ed.edit(b => b.insert(pos, 'zz'));
    await until('an error', () => n() > 0);
    await ed.edit(b => b.delete(new vscode.Range(pos, pos.translate(0, 2))));
    await until('no error', () => n() === 0);
  });
  await step('diagram draws the network', async () => {
    await vscode.commands.executeCommand('cuttle.showDiagram');
    await until('drawing', () => diagram.drawn);
    assert.equal(diagram.drawn.error, undefined);
    assert.ok(diagram.drawn.shapes >= 12 + 21, `${diagram.drawn.shapes} shapes`);
  });
  await step('diagram follows the cursor to a chart', async () => {
    const doc = await vscode.workspace.openTextDocument(file('blocks.fb'));
    const e = await vscode.window.showTextDocument(doc, vscode.ViewColumn.One);
    diagram.drawn = undefined;
    e.selection = new vscode.Selection(20, 0, 20, 0);
    await vscode.commands.executeCommand('cursorDown');
    await until('chart', () => diagram.drawn && diagram.model.name === 'PumpCtl');
    assert.equal(diagram.drawn.error, undefined);
    await vscode.window.showTextDocument(app, vscode.ViewColumn.One);
  });
  await step('live values', async () => {
    const p = cp.spawn(process.env.CUTTLE_CLI, ['run', ws]);
    try {
      await until('values', () => live.shown.includes('OFF') && live.shown.some(s => /^×\d+/.test(s)) && live.shown.includes('FALSE'));
    } finally { p.kill(); }
    await until('values clear', () => live.shown.length === 0);
  });
};
