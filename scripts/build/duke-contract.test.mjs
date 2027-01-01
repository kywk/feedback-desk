import assert from 'node:assert/strict';
import test from 'node:test';
import partition from '../../contracts/unified/duke.cjs';

const info = { version: '2.0.0' };
const discovery = '/api/client-capabilities';
const header = 'operationId method path wave status access callers tests security idempotency ifMatch responses';
function fixture() {
    const paths = { '/api/v1/sample': { get: { operationId: 'existing', 'x-status': 'local' } } };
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

test('A1～A5 可逐項掛載，清單及 Go 掛載須各自吻合', () => {
    const { paths, inventory } = fixture();
    const mounted = new Map([['existing', { method: 'GET', path: '/api/v1/sample' }]]);
    let table = inventory;
    for (const path of [discovery, '/oauth/sample', '/api/v2/a', '/api/v2/b', '/api/v2/c', '/api/v2/d']) {
        const op = paths[path].get;
        const id = op.operationId;
        const route = { method: 'GET', path };
        mounted.set(id, route);
        const planned = partition({ info, paths }, table);
        assert.throws(() => partition.checkMounted(paths, planned.duke, mounted), /x-status/);
        op['x-status'] = 'local';
        assert.throws(() => partition({ info, paths }, table), /duke.tsv/);
        table = table.replace('planned', 'local');
        const { duke } = partition({ info, paths }, table);
        mounted.delete(id);
        assert.throws(() => partition.checkMounted(paths, duke, mounted), /x-status/);
        mounted.set(id, route);
        partition.checkMounted(paths, duke, mounted);
    }
});

test('拒絕 Go 方法、路徑、識別錯配、多掛路由或移除 v1', () => {
    const { paths, inventory } = fixture();
    paths['/api/v2/a'].get['x-status'] = 'local';
    const { duke } = partition({ info, paths }, inventory.replace('A2\tplanned', 'A2\tlocal'));
    const route = { method: 'GET', path: '/api/v2/a' };
    const mounted = new Map([['existing', { method: 'GET', path: '/api/v1/sample' }], ['sample2', route]]);
    const check = () => partition.checkMounted(paths, duke, mounted);
    check();
    for (const wrong of [{ ...route, method: 'POST' }, { ...route, path: '/api/v2/b' }]) {
        mounted.set('sample2', wrong);
        assert.throws(check, /Mounted route: sample2/);
    }
    mounted.set('sample2', route);
    mounted.set('unknown', route);
    assert.throws(check, /Mounted route: unknown/);
    mounted.delete('sample2');
    assert.throws(check, /sample2 x-status/);
    mounted.delete('unknown');
    mounted.set('sample2', route);
    mounted.delete('existing');
    paths['/api/v1/sample'].get['x-status'] = 'planned';
    assert.throws(check, /v1 must stay local/);
});

test('拒絕清單和契約同時改錯發現端點、波次或重複識別', () => {
    for (const [path, key, value] of [[discovery, 'operationId', 'other'],
        ['/api/v2/a', 'x-wave', 'A6'], [discovery, 'x-status', 'live'],
        ['/api/v2/a', 'operationId', 'existing'], ['/api/v2/c', 'operationId', 'sample2']]) {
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
