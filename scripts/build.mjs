#!/usr/bin/env node
/**
 * Builds everything the npm package ships:
 *   dist/public/      static files served by Workers Static Assets (CSS, JS)
 *   dist/worker/      the Worker bundle
 *   dist/cli.js       the airedale command
 */
import initSqlJs from 'sql.js';
import { applicationObjects, digest, fingerprint, initialSql, schemaQuery } from '../src/cli/d1-schema.mjs';
import { build } from 'esbuild';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { copyFileSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const dist = join(root, 'dist');
const pkg = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8'));

const sql = initialSql(join(root, 'migrations'));
const SQLite = await initSqlJs();
const db = new SQLite.Database();
db.run(sql);
const rows = [];
db.each(schemaQuery, (row) => rows.push(row));
db.close();
const objects = applicationObjects(rows);
if (!objects.some((row) => row.type === 'table') || rows.some((row) => row.name === 'd1_migrations')) {
    throw new Error('0001 必須建立應用表，歷史由 Wrangler 管理。');
}

rmSync(dist, { recursive: true, force: true });
const assets = join(dist, 'public', 'assets');
mkdirSync(assets, { recursive: true });
writeFileSync(join(dist, 'd1.json'), JSON.stringify({ sql: digest(sql), schema: fingerprint(objects) }));

await build({
    entryPoints: [join(root, 'client', 'feedback.js')],
    outfile: join(assets, 'app.js'),
    bundle: true,
    format: 'esm',
    platform: 'browser',
    target: ['es2020'],
    minify: true,
    legalComments: 'none',
});

execFileSync(join(root, 'node_modules', '.bin', 'tailwindcss'), ['-i', join(root, 'client', 'app.css'), '-o', join(assets, 'app.css'), '--minify'], {
    cwd: root,
    stdio: ['ignore', 'ignore', 'inherit'],
});

writeFileSync(join(dist, 'public', 'robots.txt'), 'User-agent: *\nDisallow:\n');
for (const icon of ['favicon.ico', 'favicon.svg', 'favicon-32.png', 'apple-touch-icon.png']) {
    copyFileSync(join(root, 'client', icon), join(dist, 'public', icon));
}

const assetVersion = createHash('sha256')
    .update(readFileSync(join(assets, 'app.css')))
    .update(readFileSync(join(assets, 'app.js')))
    .digest('hex')
    .slice(0, 10);

await build({
    entryPoints: { index: join(root, 'src', 'worker', 'index.tsx') },
    outdir: join(dist, 'worker'),
    // The MCP SDK (with zod) is about 650 KiB; it sits in its own chunk that is loaded only by /mcp
    // requests, so page requests do not pay for compiling it.
    splitting: true,
    chunkNames: 'chunk-[hash]',
    bundle: true,
    format: 'esm',
    platform: 'neutral',
    target: ['es2022'],
    conditions: ['workerd', 'worker', 'browser', 'import'],
    mainFields: ['module', 'main'],
    external: ['node:*', 'cloudflare:*'],
    jsx: 'automatic',
    jsxImportSource: 'hono/jsx',
    minify: true,
    legalComments: 'none',
    metafile: true,
    define: {
        __ASSET_VERSION__: JSON.stringify(assetVersion),
        __APP_VERSION__: JSON.stringify(pkg.version),
    },
}).then((result) => {
    for (const [file, output] of Object.entries(result.metafile.outputs)) {
        console.log(`${file.replace(`${root}/`, '')}: ${(output.bytes / 1024).toFixed(1)} KiB`);
    }
});

await build({
    entryPoints: { cli: join(root, 'src', 'cli', 'bin.ts'), 'd1-local': join(root, 'scripts', 'd1-local.ts') },
    outdir: dist,
    bundle: true,
    format: 'esm',
    platform: 'node',
    target: ['node20'],
    banner: { js: '#!/usr/bin/env node' },
    define: { __APP_VERSION__: JSON.stringify(pkg.version) },
    legalComments: 'none',
});

console.log(`assets version ${assetVersion}`);
