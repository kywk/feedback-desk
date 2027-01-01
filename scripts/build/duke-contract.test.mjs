import assert from 'node:assert/strict';
import test from 'node:test';
import partition from '../../contracts/unified/duke.cjs';

const info = { version: '2.0.0' };
const discovery = '/api/client-capabilities';
const header = 'operationId method path wave status access callers tests security idempotency ifMatch responses';
function fixture() {
    const paths = { '/api/v1/sample': { get: { operationId: 'existing' } } };
    const rows = [header.replaceAll(' ', '\t')];
    for (const [index, path] of [discovery, '/oauth/sample', '/api/v2/a', '/api/v2/b', '/api/v2/c', '/api/v2/d'].entries()) {
        const id = index ? 'sample' + index : 'readClientCapabilities';
        const wave = 'A' + (index || 1);
        paths[path] = { get: {
            operationId: id, 'x-wave': wave, 'x-status': 'planned', 'x-access': 'sample',
            'x-callers': ['client'], 'x-acceptance': ['test'], security: [],
            'x-idempotency': 'read', responses: { 200: {} },
        } };
        rows.push([id, 'GET', path, wave, 'planned', 'sample', 'client', 'test', '[]', 'read', '-', '200'].join('\t'));
    }
    return { paths, inventory: rows.join('\n') };
}

test('新版清單雙向核對，舊版另交原驗證器', () => {
    const { paths, inventory } = fixture();
    const { legacy, duke } = partition({ info, paths }, inventory);
    assert.deepEqual(Object.keys(legacy), ['/api/v1/sample']);
    assert.equal(duke.size, 6);
    for (const wrong of [inventory.split('\n').slice(0, -1).join('\n'),
        inventory + '\n' + inventory.split('\n')[1], inventory.replace('GET', 'POST'),
        inventory.replace('/oauth/sample', '/oauth/other'), inventory.replace('A3', 'A2'),
        inventory.replace('[]', '[{"bearer":[]}]'), inventory.replace('read\t', 'operation-key\t')]) {
        assert.throws(() => partition({ info, paths }, wrong), /duke.tsv/);
    }
    delete paths['/api/v2/a'];
    assert.throws(() => partition({ info, paths }, inventory), /缺少 A1–A5 波次/);
});

test('僅發現端點可配合清單切換為 local，其他操作不接受同步放寬', () => {
    const { paths, inventory } = fixture();
    paths[discovery].get['x-status'] = 'local';
    assert.throws(() => partition({ info, paths }, inventory), /duke.tsv/);
    partition({ info, paths }, inventory.replace('planned', 'local'));
    paths['/oauth/sample'].get['x-status'] = 'local';
    assert.throws(() => partition({ info, paths }, inventory.replaceAll('A1\tplanned', 'A1\tlocal')), /sample1/);
});

test('拒絕清單和契約同時改錯發現端點、波次或重複識別', () => {
    for (const [path, key, value] of [[discovery, 'operationId', 'other'],
        ['/api/v2/a', 'x-wave', 'A6'], ['/api/v2/a', 'operationId', 'existing'], ['/api/v2/c', 'operationId', 'sample2']]) {
        const { paths, inventory } = fixture();
        const before = paths[path].get[key];
        paths[path].get[key] = value;
        assert.throws(() => partition({ info, paths }, inventory.replace(before, value)), assert.AssertionError);
    }
});

test('只接受 2.0.0 且新版操作與清單皆不得為空', () => {
    const { paths, inventory } = fixture();
    assert.throws(() => partition({ info: { version: '1.0.0' }, paths }, inventory), /info.version/);
    assert.throws(() => partition({ info, paths: {} }, inventory), /缺少 A1–A5 操作/);
    assert.throws(() => partition({ info, paths }, inventory.split('\n')[0]), /duke.tsv 不可為空/);
});
