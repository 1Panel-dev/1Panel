import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { compileTemplate, parse } from '@vue/compiler-sfc';
import ts from 'typescript';
import { computed, reactive, ref } from 'vue';

test('编排排序应用于普通查询与静默刷新，并可清除', async () => {
    const filename = 'compose/index.vue';
    const source = readFileSync(new URL('../src/views/container/compose/index.vue', import.meta.url), 'utf8');
    const { descriptor, errors } = parse(source, { filename });
    assert.deepEqual(errors, []);
    assert.deepEqual(compileTemplate({ source: descriptor.template.content, filename, id: 'compose-sort' }).errors, []);
    assert.match(
        descriptor.template.content,
        /<el-select\s+v-model="composeSort"[^>]*clearable[^>]*value-on-clear=""[^>]*@change="search\(\)"/,
    );
    assert.match(descriptor.template.content, /:value="`\$\{field\}:ascending`"/);
    assert.match(descriptor.template.content, /:value="`\$\{field\}:descending`"/);

    const ast = ts.createSourceFile('compose.ts', descriptor.scriptSetup.content, ts.ScriptTarget.Latest, true);
    const script = ast.statements
        .filter((item) => !ts.isImportDeclaration(item))
        .map((item) => item.getText(ast))
        .join('\n');
    const { outputText } = ts.transpileModule(script, { compilerOptions: { target: ts.ScriptTarget.ESNext } });
    const calls = [];
    const statsCalls = [];
    const selected = {
        name: 'selected',
        path: '',
        composeFileExists: false,
        containers: [{ state: 'running', containerID: 'selected-running' }],
    };
    const other = {
        name: 'other',
        path: '',
        composeFileExists: false,
        containers: [{ state: 'running', containerID: 'other-running' }],
    };
    let items = [selected, other];
    let respond = () => ({ data: { items } });
    const bindings = {
        computed,
        reactive,
        ref,
        useGlobalStore: () => ({}),
        useSearchState: () => {},
        localStorage: { getItem: () => 'false', setItem: () => {} },
        searchCompose: async (params) => {
            calls.push(params);
            return respond();
        },
        containerListStats: async () => {
            statsCalls.push(true);
            return { data: [] };
        },
    };
    const state = new Function(
        ...Object.keys(bindings),
        `${outputText}\nreturn { isActive, isExist, loading, data, searchName, currentCompose, composeSort, composeSortFields, search, refresh };`,
    )(...Object.values(bindings));
    assert.deepEqual(Object.keys(state.composeSortFields), ['name', 'createdAt', 'state']);
    state.isActive.value = state.isExist.value = true;
    state.searchName.value = 'demo';

    await state.search(true);
    assert.equal(state.currentCompose.value.name, 'selected');
    items = [other, selected];
    state.composeSort.value = 'state:descending';
    await state.search();
    await state.refresh();
    assert.equal(state.data.value[0].name, 'other');
    assert.equal(state.currentCompose.value.name, 'selected');
    assert.equal(statsCalls.length, 1);

    state.composeSort.value = '';
    items = undefined;
    await state.search();
    await state.refresh();
    assert.deepEqual(state.data.value, []);
    const base = { info: 'demo', page: 1, pageSize: 100, excludeAppStore: true };
    const defaults = { ...base, orderBy: '', order: '' };
    const sorted = { ...base, orderBy: 'state', order: 'descending' };
    assert.deepEqual(calls, [defaults, sorted, sorted, defaults, defaults]);

    const pending = [];
    respond = () => new Promise((resolve, reject) => pending.push({ resolve, reject }));
    state.composeSort.value = 'state:descending';
    const staleRefresh = state.refresh();
    const staleSearch = state.search(true);
    state.composeSort.value = '';
    const cleared = state.search();
    assert.deepEqual(calls.slice(-3), [sorted, sorted, defaults]);

    pending[1].resolve({ data: { items: [other] } });
    await staleSearch;
    assert.equal(state.loading.value, true);
    assert.deepEqual(state.data.value, []);
    assert.equal(state.currentCompose.value.name, 'selected');
    assert.equal(statsCalls.length, 1);

    const skippedRefresh = state.refresh();
    assert.equal(pending.length, 3);
    await skippedRefresh;
    pending[2].resolve({ data: { items: [selected, other] } });
    await cleared;
    assert.equal(state.loading.value, false);
    const skippedWhileStale = state.refresh();
    assert.equal(pending.length, 3);
    await skippedWhileStale;
    pending[0].resolve({ data: { items: [other] } });
    await staleRefresh;
    assert.deepEqual(state.data.value, [selected, other]);

    const error = new Error('查询失败');
    const failed = assert.rejects(state.search(), error);
    pending[3].reject(error);
    await failed;
    assert.equal(state.loading.value, false);
    assert.deepEqual(state.data.value, [selected, other]);

    const quietFailure = assert.rejects(state.refresh(), error);
    pending[4].reject(error);
    await quietFailure;
    const resumedRefresh = state.refresh();
    const repeatedTick = state.refresh();
    assert.equal(pending.length, 6);
    await repeatedTick;
    pending[5].resolve({ data: { items: [other, selected] } });
    await resumedRefresh;
    assert.deepEqual(state.data.value, [other, selected]);
    const retried = state.search(true);
    pending[6].resolve({ data: { items: [other] } });
    await retried;
    assert.equal(state.loading.value, false);
    assert.equal(state.currentCompose.value.name, 'other');
    assert.equal(statsCalls.length, 2);
});
