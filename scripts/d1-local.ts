import { join } from 'node:path';
import { readFileSync } from 'node:fs';
import { stripJsonc } from '../src/cli/deploy-dir';
import { checkD1, databaseBinding } from '../src/cli/d1';
import { runProcess } from '../src/cli/runtime';

const persist = process.argv[2] ?? '.wrangler/state';
try {
    const db = databaseBinding(JSON.parse(stripJsonc(readFileSync('wrangler.dev.jsonc', 'utf8'))));
    if (db.migrations_dir !== 'migrations' || db.remote) {
        throw new Error('本機 DB 必須使用本機資料與 migrations 目錄。');
    }
    await checkD1(
        (args) => runProcess(process.execPath, ['node_modules/wrangler/bin/wrangler.js', ...args]),
        ['--local', '-c', 'wrangler.dev.jsonc', '--persist-to', persist],
        join(process.cwd(), 'migrations'),
    );
} catch (error) {
    console.error(error instanceof Error ? error.message : error);
    process.exitCode = 1;
}
