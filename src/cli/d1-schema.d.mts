export interface SchemaRow {
    type: string;
    name: string;
    sql: string | null;
}

export const migration: '0001_init.sql';
export const schemaQuery: string;
export function initialSql(directory: string): string;
export function digest(text: string): string;
export function applicationObjects(rows: SchemaRow[]): SchemaRow[];
export function fingerprint(objects: Array<SchemaRow & { sql: string }>): string;
