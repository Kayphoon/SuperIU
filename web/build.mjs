import { build } from 'esbuild';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const webDir = path.dirname(fileURLToPath(import.meta.url));
const rootDir = path.resolve(webDir, '..');
const outdir = path.resolve(rootDir, 'internal/webui/dist');
const entryEnv = process.env.ENTRY || './src/main.tsx';
let entry = path.isAbsolute(entryEnv) ? entryEnv : path.resolve(process.cwd(), entryEnv);
if (!fs.existsSync(entry)) entry = path.resolve(webDir, entryEnv);
const production = process.env.NODE_ENV === 'production';

fs.mkdirSync(outdir, { recursive: true });

await build({
  entryPoints: [entry],
  outdir,
  bundle: true,
  format: 'esm',
  platform: 'browser',
  target: ['es2020'],
  jsx: 'automatic',
  entryNames: 'app',
  chunkNames: 'chunks/[name]-[hash]',
  assetNames: 'assets/[name]-[hash]',
  loader: {
    '.css': 'css',
    '.tsx': 'tsx',
    '.ts': 'ts',
    '.svg': 'dataurl',
    '.png': 'dataurl',
    '.jpg': 'dataurl',
    '.jpeg': 'dataurl',
    '.gif': 'dataurl',
    '.webp': 'dataurl',
  },
  define: {
    'process.env.NODE_ENV': JSON.stringify(production ? 'production' : 'development'),
  },
  minify: production,
  sourcemap: production ? false : 'inline',
  logLevel: 'info',
});

const cssPath = path.join(outdir, 'app.css');
const hasCSS = fs.existsSync(cssPath);
const html = `<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>SuperIU</title>
${hasCSS ? '    <link rel="stylesheet" href="/app.css" />\n' : ''}  </head>
  <body>
    <div id="root"></div>
    <script type="module" src="/app.js"></script>
  </body>
</html>
`;
fs.writeFileSync(path.join(outdir, 'index.html'), html);
console.log(`built ${path.relative(rootDir, entry)} -> ${path.relative(rootDir, outdir)}/index.html`);
