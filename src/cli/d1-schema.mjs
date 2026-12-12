import { createHash } from 'node:crypto';
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

export const migration = '0001_init.sql';
export const schemaQuery = 'SELECT type, name, sql FROM sqlite_schema';

export function initialSql(directory) {
    const entries = readdirSync(directory, { withFileTypes: true });
    if (entries.length !== 1 || entries[0].name !== migration || !entries[0].isFile()) {
        throw new Error(`migrations 必須只有 ${migration}。`);
    }
    return readFileSync(join(directory, migration), 'utf8');
}

export function digest(text) {
    return createHash('sha256').update(text).digest('hex');
}

// Preserve quoted defaults and identifiers when normalizing SQL whitespace/comments.
function normalize(sql) {
    return sql.replace(/'(?:''|[^'])*'|"(?:""|[^"])*"|`(?:``|[^`])*`|\[[^\]]*\]|--[^\n]*|\/\*[\s\S]*?\*\/|\s+/g,
        (token) => /^['"`\[]/.test(token) ? token : ' ').trim();
}

export function applicationObjects(rows) {
    return rows.filter(({ type, name }) => !name.startsWith('sqlite_') &&
        !(type === 'table' && (['_cf_KV', '_cf_ALARM', '_cf_METADATA'].includes(name) || name === 'd1_migrations')));
}

export function fingerprint(objects) {
    const definitions = objects.map(({ type, name, sql }) => JSON.stringify([type, name, normalize(sql)]));
    return digest(JSON.stringify(definitions.sort()));
}
