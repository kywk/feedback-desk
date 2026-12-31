import assert from 'node:assert/strict';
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
