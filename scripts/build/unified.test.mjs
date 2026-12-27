import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import test from 'node:test';
import { parse } from 'yaml';

test('整併只產生與檢查 airedale-client，舊版回歸有獨立入口', () => {
    const plan = (...targets) => execFileSync('make', ['-n', ...targets], { encoding: 'utf8' });
    for (const target of ['generate', 'check-generated']) {
        const command = plan(target);
        assert.match(command, /--filter @airedale\/airedale-client --fail-if-no-match run /);
        assert.doesNotMatch(command, /collie/);
    }
    const unified = plan('build', 'verify');
    assert.doesNotMatch(unified, /collie|pnpm -r/);
    assert.match(unified, /@airedale\/airedale-web/);
    assert.match(unified, /services\/airedale\/\.\.\./);
    assert.match(plan('build-legacy', 'check-legacy-generated'), /@airedale\/collie-client/);
});

test('工作區拒絕跨界引用與舊 Go 模組', t => {
    const cwd = mkdtempSync(join(tmpdir(), 'airedale-boundaries-'));
    t.after(() => rmSync(cwd, { recursive: true, force: true }));
    const { packages } = parse(readFileSync('pnpm-workspace.yaml', 'utf8'));
    for (const file of ['package.json', 'pnpm-workspace.yaml', 'pnpm-lock.yaml', 'go.unified.work',
        ...packages.map(dir => join(dir, 'package.json'))]) {
        mkdirSync(join(cwd, dirname(file)), { recursive: true });
        copyFileSync(file, join(cwd, file));
    }
    const check = () => spawnSync(process.execPath, [resolve('scripts/build/check-boundaries.mjs')],
        { cwd, encoding: 'utf8' });
    const probe = join(cwd, 'apps/airedale-web/probe.ts');
    writeFileSync(probe, "import '@airedale/airedale-client/unified'");
    const valid = check();
    assert.equal(valid.status, 0, valid.stderr);
    for (const name of ['@airedale/collie-client', '../../packages/collie-client/src/index',
        '../../services/airedale/internal']) {
        writeFileSync(probe, `import '${name}'`);
        const result = check();
        assert.notEqual(result.status, 0);
        assert.match(result.stderr, /不得引用/);
    }
    writeFileSync(join(cwd, 'go.unified.work'), '\nuse ./services/collie\n', { flag: 'a' });
    assert.match(check().stderr, /整併 Go 工作區清單不符/);
});
