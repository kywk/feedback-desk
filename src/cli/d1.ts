import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { applicationObjects, digest, fingerprint, initialSql, migration, schemaQuery, type SchemaRow } from './d1-schema.mjs';
import { ARTIFACT_DIR, packageRoot, type WranglerConfig } from './deploy-dir';
import { CliError, type RunResult, type Runtime } from './runtime';
import { wrangler } from './wrangler';

type Row = Record<string, unknown>;
type Run = (args: string[]) => Promise<RunResult>;

function rows(result: RunResult): Row[] {
    if (result.code === 0) {
        try {
            const entries = JSON.parse(result.stdout);
            if (Array.isArray(entries) && entries.length === 1 && entries[0].success === true && Array.isArray(entries[0].results)) {
                return entries[0].results;
            }
        } catch {
            // Never infer an empty database from a failed or incomplete response.
        }
    }
    throw new CliError('D1 驗證查詢失敗，請檢查資料庫設定與權限。');
}

export async function checkD1(run: Run, flags: string[], installDir?: string, createName?: string) {
    const root = packageRoot();
    let expected: { sql: string; schema: string };
    let checksum: string;
    try {
        expected = JSON.parse(readFileSync(join(root, 'dist', 'd1.json'), 'utf8'));
        checksum = digest(initialSql(installDir ?? join(root, 'migrations')));
    } catch {
        throw new CliError('無法讀取 D1 指紋或唯一的初始化 SQL，請檢查安裝套件。');
    }
    if (!expected || checksum !== expected.sql || !/^[a-f0-9]{64}$/.test(expected.schema)) {
        throw new CliError('D1 初始化 SQL 與建置時不符。');
    }
    const query = (sql: string) => run(['d1', 'execute', 'DB', ...flags, '--json', '--command', sql]);
    let result = await query(schemaQuery);
    // Wrangler reports this specific 404 for a named binding without database_id.
    const missing = `Couldn't find a D1 DB named '${createName}' (bound as 'DB') in the API.`;
    if (createName && result.code !== 0 && (result.stdout + result.stderr).includes(missing)) {
        const created = await run(['d1', 'create', createName, '--no-update-config']);
        if (created.code !== 0) throw new CliError('無法建立指定的 D1 資料庫。');
        result = await query(schemaQuery);
    }

    async function inspect(response: RunResult) {
        const schema = rows(response);
        if (!schema.every((row): row is Row & SchemaRow => typeof row?.name === 'string' && typeof row.type === 'string' && (row.sql === null || typeof row.sql === 'string'))) {
            throw new CliError('D1 結構查詢格式錯誤。');
        }
        const objects = applicationObjects(schema);
        if (!schema.some((row) => row.name === 'd1_migrations' && row.type === 'table')) {
            if (!objects.length) return 'empty';
            throw new CliError('D1 非空且沒有安裝歷史，停止操作。');
        }
        const history = rows(await query('SELECT id, name, applied_at FROM d1_migrations LIMIT 2'));
        if (history.length !== 1 || history[0]?.id !== 1 || history[0].name !== migration || !history[0].applied_at) {
            throw new CliError('D1 安裝歷史不符，停止操作。');
        }
        if (!objects.every((row): row is SchemaRow & { sql: string } => typeof row.sql === 'string') || fingerprint(objects) !== expected.schema) {
            throw new CliError('D1 結構指紋不符，停止操作。');
        }
        return 'current';
    }

    if (await inspect(result) === 'empty') {
        if (!installDir) throw new CliError('D1 尚未安裝，請先執行 deploy。');
        const applied = await run(['d1', 'migrations', 'apply', 'DB', ...flags]);
        if (applied.code !== 0 || await inspect(await query(schemaQuery)) !== 'current') {
            throw new CliError('D1 初始化失敗，請保留現場並檢查安裝狀態。');
        }
    }
}

export function databaseBinding(config: WranglerConfig) {
    // Wrangler resolves by name or binding, whichever matches first.
    const matches = config.d1_databases?.filter((item) => item.binding === 'DB' || item.database_name === 'DB');
    const db = matches?.[0];
    if (matches?.length !== 1 || db?.binding !== 'DB' || !db.database_name || db.migrations_table || db.migrations_pattern) {
        throw new CliError('請設定唯一的 DB 綁定與 database_name，並使用預設的 D1 歷史表與檔案規則。');
    }
    return db;
}

export async function checkRemoteD1(rt: Runtime, dir: string, config: WranglerConfig, install = false) {
    const db = databaseBinding(config);
    await checkD1(
        (args) => wrangler(rt, args, { cwd: dir }),
        ['--remote'],
        install ? join(dir, ARTIFACT_DIR, 'migrations') : undefined,
        install && !db.database_id ? db.database_name : undefined,
    );
}
