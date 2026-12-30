// Tokenises real sources with VS Code's own engine and checks key scopes.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
const require = createRequire(import.meta.url);
const onig = require('vscode-oniguruma'), tm = require('vscode-textmate');
await onig.loadWASM(readFileSync(require.resolve('vscode-oniguruma/release/onig.wasm')).buffer);
const reg = new tm.Registry({
  onigLib: Promise.resolve({ createOnigScanner: p => new onig.OnigScanner(p), createOnigString: s => new onig.OnigString(s) }),
  loadGrammar: async () => tm.parseRawGrammar(readFileSync('syntaxes/cuttle.tmLanguage.json', 'utf8'), 'x.json'),
});
const g = await reg.loadGrammar('source.cuttle');
const lines = [];
let st = tm.INITIAL;
for (const f of ['blocks.fb', 'app.fb']) for (const l of readFileSync(`../../examples/tank/${f}`, 'utf8').split('\n')) {
  const r = g.tokenizeLine(l, st);
  st = r.ruleStack;
  lines.push([l, r.tokens]);
}
assert.equal(st.depth, 1, 'every region closes by the end of the examples');
const scope = (line, word) => {
  const [l, ts] = lines.find(([l]) => l.includes(line)), i = l.indexOf(word);
  return ts.find(t => t.startIndex <= i && i < t.endIndex).scopes.join(' ');
};
for (const [line, word, want] of [
  ['FUNCTION_BLOCK PumpCtl', 'PumpCtl', 'entity.name.type'], ['ALGORITHM Go IN ST', 'Go', 'entity.name.function'],
  ['RUN := TRUE', 'TRUE', 'constant.language'], ['E_CYCLE(DT', 'T#100ms', 'constant.numeric.time'], ["'PumpRun'", 'PumpRun', 'string.quoted'],
  ['tank.CHG    TO ctl.REQ', 'CHG', 'variable.other.property'], ['tank.CHG    TO ctl.REQ', 'TO', 'keyword.operator'],
  ['Pumps down from', 'Pumps', 'comment.block'], ['pump capacity', 'pump', 'comment.line'], ['START WITH LEVEL', 'WITH', 'keyword.other'],
]) assert.match(scope(line, word), new RegExp(want.replaceAll('.', '\\.')), `${line}: ${word}`);
console.log('grammar ok');
