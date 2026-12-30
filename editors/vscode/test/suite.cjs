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
  await step('a project that cannot be read says why, and draws once it can', async () => {
    const dir = file('newer'), yaml = vscode.Uri.joinPath(dir, 'cuttle.yaml'), put = t => vscode.workspace.fs.writeFile(yaml, Buffer.from(t));
    await vscode.workspace.fs.createDirectory(dir);
    await vscode.workspace.fs.writeFile(vscode.Uri.joinPath(dir, 'a.fb'), Buffer.from('APPLICATION Newer\nFBS\n  boot : E_RESTART;\nEND_FBS\nEND_APPLICATION\n'));
    await put('name: n\nfuture: 1\ndevices: [{ name: D }]\n');
    await vscode.window.showTextDocument(await vscode.workspace.openTextDocument(vscode.Uri.joinPath(dir, 'a.fb')), vscode.ViewColumn.One);
    await vscode.commands.executeCommand('cuttle.showDiagram');
    await until('the reason', () => /unknown setting future/.test(diagram.said));
    await put('name: n\ndevices: [{ name: D }]\n');
    await until('the drawing', () => diagram.model?.name === 'Newer');
    await vscode.window.showTextDocument(app, vscode.ViewColumn.One);
    await vscode.workspace.fs.delete(dir, { recursive: true }); // it would be read as part of the tank
    diagram.drawn = undefined;
  });
  await step('a newly installed cuttle is taken up', async () => {
    const pid = () => { try { return cp.execFileSync('pgrep', ['-f', process.env.CUTTLE_CLI + ' lsp']).toString().trim(); } catch { return ''; } };
    const old = pid();
    assert.ok(old);
    require('node:fs').utimesSync(process.env.CUTTLE_CLI, new Date(), new Date());
    await until('a new server', () => pid() && pid() !== old);
    await until('it answers', async () => (await vscode.commands.executeCommand('vscode.executeDefinitionProvider', app.uri, at('TankSim(PERIOD')))?.length);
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
  await step('visual edits change the text, and undo, redo and save', async () => {
    await vscode.commands.executeCommand('cuttle.showDiagram');
    await until('network', () => diagram.model.name === 'TankApp');
    const yaml = await vscode.workspace.openTextDocument(file('cuttle.yaml')), before = [app.getText(), yaml.getText()];
    await diagram.receive({ type: 'edit', ops: [{ do: 'addBlock', name: 'é1', type: 'E_SPLIT' }] });
    assert.deepEqual([app.getText(), yaml.getText()], before, 'a refused edit changed something');
    await diagram.receive({ type: 'edit', ops: [{ do: 'addBlock', name: 'fan', type: 'E_SPLIT' }, { do: 'layout', layout: { fan: [40, 50] } }] });
    assert.match(app.getText(), /fan : E_SPLIT;[^]*fan 40,50/); assert.match(yaml.getText(), /fan: CTRL/);
    assert.ok(diagram.model.blocks.some(b => b.name === 'fan'));
    await diagram.receive({ type: 'edit', ops: [{ do: 'renameBlock', name: 'fan', to: 'fan2' }] });
    const after = [app.getText(), yaml.getText()];
    await diagram.receive({ type: 'undo' }); await diagram.receive({ type: 'undo' });
    assert.deepEqual([app.getText(), yaml.getText()], before);
    await diagram.receive({ type: 'redo' }); await diagram.receive({ type: 'redo' });
    assert.deepEqual([app.getText(), yaml.getText()], after);
    await diagram.receive({ type: 'undo' }); await diagram.receive({ type: 'undo' });
    await diagram.receive({ type: 'save' });
    assert.ok(!app.isDirty && !yaml.isDirty);
  });
  await step('live values', async () => {
    const p = cp.spawn(process.env.CUTTLE_CLI, ['run', ws]);
    try {
      await until('values', () => live.shown.includes('OFF') && live.shown.some(s => /^×\d+/.test(s)) && live.shown.includes('FALSE'));
    } finally { p.kill(); }
    await until('values clear', () => live.shown.length === 0);
  });
};
