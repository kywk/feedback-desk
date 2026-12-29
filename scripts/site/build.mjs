#!/usr/bin/env node
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync, copyFileSync, existsSync, mkdirSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const args = process.argv.slice(2);
let outArg = '_site';

for (let i = 0; i < args.length; i++) {
  if (args[i] === '--out' && args[i + 1]) {
    outArg = args[++i];
  } else if (args[i].startsWith('--out=')) {
    outArg = args[i].slice('--out='.length);
  }
}

const outDir = resolve(outArg);
const assetsDir = resolve(outDir, 'assets');
const previewDir = resolve(outDir, 'preview');

rmSync(outDir, { recursive: true, force: true });
mkdirSync(assetsDir, { recursive: true });
mkdirSync(previewDir, { recursive: true });

// 1. Copy static landing site files
let html = readFileSync(resolve(root, 'site/index.html'), 'utf8');
for (const file of ['styles.css', 'frame.css', 'app.js']) {
  const content = readFileSync(resolve(root, 'site', file));
  const version = createHash('sha256').update(content).digest('hex').slice(0, 12);
  writeFileSync(resolve(outDir, file), content);
  html = html.replaceAll(`"./${file}"`, `"./${file}?v=${version}"`);
}
writeFileSync(resolve(outDir, 'index.html'), html);

// 2. Copy single-source-of-truth brand assets from apps/airedale-web
for (const asset of ['mark.svg', 'favicon.svg', 'login-art.webp']) {
  copyFileSync(
    resolve(root, 'apps/airedale-web/src/brand', asset),
    resolve(assetsDir, asset),
  );
}

// 3. Build the real Vue 3 synthetic preview into <outDir>/preview with relative base
const webDir = resolve(root, 'apps/airedale-web');
const viteBin = resolve(webDir, 'node_modules/.bin/vite');
function buildPreview(config, destination) {
  const args = ['build', '--config', config, '--base', './', '--outDir', destination, '--emptyOutDir'];
  if (existsSync(viteBin)) {
    execFileSync(viteBin, args, { cwd: webDir, stdio: 'inherit' });
  } else {
    execFileSync('pnpm', ['--filter', '@airedale/airedale-web', 'exec', 'vite', ...args],
      { cwd: root, stdio: 'inherit' });
  }
}

buildPreview('vite.preview.config.ts', previewDir);
buildPreview('../../scripts/site/vite.embed.mjs', resolve(outDir, 'embed'));

// 4. Add preview/index.html redirect so /preview/ opens preview.html directly
writeFileSync(
  resolve(previewDir, 'index.html'),
  `<!doctype html>
<html lang="zh-Hant-TW">
  <head>
    <meta charset="utf-8" />
    <meta http-equiv="refresh" content="0; url=./preview.html" />
    <title>Airedale｜合成預覽</title>
  </head>
  <body>
    <p>正在前往 <a href="./preview.html">Airedale 合成預覽</a>…</p>
  </body>
</html>
`,
);

// 5. Disable Jekyll on GitHub Pages
writeFileSync(resolve(outDir, '.nojekyll'), '');

console.log(`Airedale GitHub Pages site built at: ${outDir}`);
