import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { parse } from '@vue/compiler-sfc';
import ts from 'typescript';
import { ref } from 'vue';

const { descriptor } = parse(readFileSync(new URL('../src/views/app-store/apps/index.vue', import.meta.url), 'utf8'));
const script = ts.createSourceFile('apps.ts', descriptor.scriptSetup.content, ts.ScriptTarget.Latest, true);
const sync = script.statements.find(
    (s) => ts.isVariableStatement(s) && s.declarationList.declarations[0].name.getText(script) === 'sync',
);
const handler = ts.transpileModule(sync.getText(script), {
    compilerOptions: { target: ts.ScriptTarget.ESNext },
}).outputText;

function page(flags = {}, message = 'success') {
    const calls = [];
    const record =
        (name) =>
        (...args) => {
            calls.push([name, ...args]);
            return { message };
        };
    const bindings = {
        syncing: ref(false),
        canUpdate: ref(true),
        req: {},
        newUUID: () => 'task-id',
        isMaster: ref(true),
        isXpackOrEE: ref(true),
        isAdmin: ref(true),
        isEnterprise: ref(false),
        isOffline: ref(false),
        isProductPro: ref(true),
        syncCustomAppstore: ref(false),
        getLocalAppSyncConfig: async () => ({ data: { enabled: true } }),
        dispatchAppSync: record('dispatch'),
        syncApp: record('official'),
        syncCutomAppStore: record('custom'),
        syncLocalApp: record('local'),
        openTaskLog: record('node log'),
        MsgSuccess: record('message'),
        taskLogRef: ref({ openWithTaskID: record('master log') }),
        search: () => {},
        ...flags,
    };
    return {
        sync: new Function(...Object.keys(bindings), handler + '\nreturn sync;')(...Object.values(bindings)),
        calls,
    };
}

for (const type of ['local', 'remote']) {
    test(`the ${type} button submits one master task`, async () => {
        assert.ok(descriptor.template.content.includes(`@click="sync('${type}')"`));
        const { sync, calls } = page();
        await sync(type);
        assert.deepEqual(calls, [
            ['dispatch', { taskID: 'task-id', type }],
            ['master log', 'task-id', true, 'local'],
        ]);
    });
}

test('disabling the setting retains both single-node actions', async () => {
    const { sync, calls } = page({ getLocalAppSyncConfig: async () => ({ data: { enabled: false } }) });
    await sync('remote');
    await sync('local');
    assert.deepEqual(
        calls.map(([name]) => name),
        ['official', 'node log', 'local', 'node log'],
    );
});

test('child, community and restricted sessions only sync the current node', async () => {
    for (const flag of ['isMaster', 'isXpackOrEE', 'isAdmin']) {
        const { sync, calls } = page({
            [flag]: ref(false),
            getLocalAppSyncConfig: () => assert.fail('read master setting'),
        });
        await sync('remote');
        await sync('local');
        assert.deepEqual(
            calls.map(([name]) => name),
            ['official', 'node log', 'local', 'node log'],
        );
    }
});

test('a single node keeps its custom source and remote status feedback', async () => {
    const { sync, calls } = page({ isMaster: ref(false), syncCustomAppstore: ref(true) }, 'already syncing');
    await sync('remote');
    assert.deepEqual(calls, [
        ['custom', { taskID: 'task-id' }],
        ['message', 'already syncing'],
    ]);
});
