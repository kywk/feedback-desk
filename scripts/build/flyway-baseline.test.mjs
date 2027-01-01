import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import test from 'node:test';

// ADR 0029. Keep the original bytes pinned independently of the current schema manifest.
for (const [service, expected] of Object.entries({
    airedale: 'e10e75149beb564c75da0abb0e4315f90e257c5c5617675496c94925286dfb7d',
    'webhook-receiver': 'bd97d4e2689139d717e7b64e028fd6a4f79cba85cab11dafed695bcafd6cd980',
})) {
    test(`${service} 的 Flyway V1 保持定版內容`, () => {
        const sql = new URL(`../../services/${service}/db/migrations/V1__init.sql`, import.meta.url);
        assert.equal(createHash('sha256').update(readFileSync(sql)).digest('hex'), expected,
            'V1 已定版，請新增下一版 Flyway 遷移。');
    });
}

test('主庫升版前指紋保持定版，發行清單與兩庫遷移逐版相符', () => {
    const prefix = new URL('../../services/airedale/db/manifest-v1.json', import.meta.url);
    assert.equal(createHash('sha256').update(readFileSync(prefix)).digest('hex'),
        '787c7923b8c4e0d8fd01b0346e9336d720f9ca62e40316f218107075bce4d481');
    execFileSync('python3', ['-B', '-c', `
from pathlib import Path
from scripts.release.layout import database_files, load_layout
for name, spec in load_layout(".")["databases"].items():
    database_files(Path(spec["sourceDir"]), name)
`], { cwd: new URL('../../', import.meta.url) });
});
