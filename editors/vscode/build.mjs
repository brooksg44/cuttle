import { build } from 'esbuild';
import { copyFileSync, mkdirSync } from 'node:fs';
mkdirSync('out', { recursive: true });
// One drawing script, shared with the dashboard.
copyFileSync('../../server/diagram.js', 'out/diagram.js');
copyFileSync('../../LICENSE', 'LICENSE');
await build({ entryPoints: ['src/extension.ts'], bundle: true, platform: 'node', format: 'cjs', target: 'node20', external: ['vscode'], outfile: 'out/extension.js', minify: true });
