import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { parse, parseAllDocuments } from 'yaml';
import { globSync, readFileSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import ts from 'typescript';

const read = file => readFileSync(file, 'utf8');
const root = JSON.parse(read('package.json'));
if (!root.private || root.bin || root.scripts?.prepare) {
    throw Error('根套件須維持私有，不得提供 CLI 或安裝時建置入口');
}

const projects = [
    'apps/airedale-web', 'apps/collie-web', 'apps/airedale-cli', 'apps/collie-cli',
    'packages/ui', 'packages/airedale-client', 'packages/collie-client',
];

const workspace = parse(read('pnpm-workspace.yaml'));
assert.deepEqual(workspace.packages.sort(), [...projects].sort(), 'pnpm 工作區清單不符');
const lock = parseAllDocuments(read('pnpm-lock.yaml')).at(-1).toJS();
assert.deepEqual(Object.keys(lock.importers).sort(), ['.', ...projects].sort(), '鎖檔工作區清單不符');

const work = JSON.parse(execFileSync(process.env.GO || 'go', ['work', 'edit', '-json', 'go.unified.work']));
assert.equal(work.Toolchain, 'go1.27.5');
assert.deepEqual(work.Replace ?? [], [], '整併工作區不得覆寫模組來源');
assert.deepEqual(work.Use.map(entry => entry.DiskPath).sort(), [
    './runtimes/agent-bridge', './runtimes/agent-runtime', './runtimes/repair-runner',
    './services/airedale', './services/dbcheck', './services/webhook-receiver',
], '整併 Go 工作區清單不符');

const legacy = /^(?:apps|packages)\/collie-/;
function check(file, specifier, options = {}) {
    const path = specifier.replace(/^(file|link|portal):/, '').replaceAll('\\', '/');
    const resolved = ts.resolveModuleName(path, resolve(file), options, ts.sys).resolvedModule;
    const target = resolved?.resolvedFileName ?? resolve(dirname(file), path);
    if (!legacy.test(file) && (legacy.test(relative('.', target)) ||
        /^(?:@airedale\/)?collie(?:-|\/|$)/.test(path))) {
        throw Error(`${file} 不得引用舊 Collie 套件 ${specifier}`);
    }
    const privateRoot = /^(services|runtimes|src\/worker)(\/|$)/;
    if (/^(src|client|migrations)(\/|$)/.test(relative('.', target))) {
        throw Error(`${file} 不得引用已退役的根目錄模組 ${specifier}`);
    }
    if (privateRoot.test(relative('.', target)) ||
        privateRoot.test(path.replace(/^(?:\.{1,2}\/|@[^/]+\/|\/)+/, '')) ||
        /^(?:@airedale\/)?(?:airedale|collie|dbcheck|webhook-receiver)\/internal(?:\/|$)/.test(path) ||
        /^(?:@airedale\/)?(?:agent-runtime|agent-bridge|repair-runner)(?:\/|$)/.test(path)) {
        console.error(`${file} 不得引用後端模組 ${specifier}`);
        process.exitCode = 1;
    }
}

for (const project of projects) {
    const manifest = join(project, 'package.json');
    const pkg = JSON.parse(read(manifest));
    const scripts = ['build', 'typecheck'];
    if (project.endsWith('-client')) scripts.push('generate', 'check:generated');
    if (pkg.name !== '@airedale/' + project.split('/')[1] || scripts.some(s => !pkg.scripts?.[s])) {
        throw Error(`${manifest} 請確認套件名稱及必要指令 ${scripts.join(', ')}`);
    }
    for (const group of ['dependencies', 'devDependencies', 'peerDependencies', 'optionalDependencies']) {
        for (const [name, version] of Object.entries(pkg[group] ?? {})) {
            check(manifest, name);
            if (/^(workspace|npm):/.test(version)) check(manifest, version.slice(version.indexOf(':') + 1));
            if (/^(file:|link:|portal:|\.)/.test(version)) check(manifest, version);
        }
    }

    const config = join(project, 'tsconfig.json');
    const options = ts.sys.fileExists(config)
        ? ts.getParsedCommandLineOfConfigFile(config, {}, {
            ...ts.sys, onUnRecoverableConfigFileDiagnostic: d => { throw Error(d.messageText); },
        }).options : {};
    for (const entry of globSync('**/*.{ts,tsx,mts,cts,js,jsx,mjs,cjs,vue}', {
        cwd: project, exclude: ['**/dist/**', '**/node_modules/**'],
    })) {
        const file = join(project, entry);
        const source = read(file);
        const blocks = file.endsWith('.vue')
            ? Array.from(source.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/gi), ([, attrs, body]) => {
                const src = attrs.match(/\bsrc\s*=\s*["']([^"']+)/)?.[1];
                if (src) check(file, src, options);
                return body;
            }) : [source];
        for (const block of blocks) {
            const { importedFiles, referencedFiles } = ts.preProcessFile(block, true, true);
            for (const ref of [...importedFiles, ...referencedFiles]) check(file, ref.fileName, options);
        }
    }
}
