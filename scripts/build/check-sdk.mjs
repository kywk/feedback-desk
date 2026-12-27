import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

const { aiModules } = JSON.parse(readFileSync('deploy/v1/layout.json', 'utf8')).release;
assert.deepEqual(Object.keys(aiModules).sort(), ['github.com/kywk/corgi/sdks/go', 'github.com/kywk/rudy']);
const cwd = 'services/airedale';
const sums = new Set(readFileSync(cwd + '/go.sum', 'utf8').split('\n'));
for (const GOWORK of ['off', resolve('go.work')]) {
    for (const [name, { version, sum }] of Object.entries(aiModules)) {
        const selected = JSON.parse(execFileSync(process.env.GO || 'go',
            ['list', '-mod=readonly', '-m', '-json', name],
            { cwd, env: { ...process.env, GOWORK } }));
        assert(!selected.Replace && selected.Version === version && selected.Sum === sum &&
            sums.has(`${name} ${version} ${sum}`), `AI module mismatch: ${name} (${GOWORK})`);
    }
}
