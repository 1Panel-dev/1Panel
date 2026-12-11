import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { setImmediate } from 'node:timers/promises';
import { compileTemplate, parse } from '@vue/compiler-sfc';
import ts from 'typescript';
import { computed, reactive, ref } from 'vue';

const filename = 'compose/index.vue';
const source = readFileSync(new URL('../src/views/container/compose/index.vue', import.meta.url), 'utf8');
const { descriptor, errors } = parse(source, { filename });
const ast = ts.createSourceFile('compose.ts', descriptor.scriptSetup.content, ts.ScriptTarget.Latest, true);
const script = ast.statements
    .filter((item) => !ts.isImportDeclaration(item))
    .map((item) => item.getText(ast))
    .join('\n');
const { outputText } = ts.transpileModule(script, { compilerOptions: { target: ts.ScriptTarget.ESNext } });

function createState(bindings, fields) {
    return new Function(...Object.keys(bindings), `${outputText}\nreturn { ${fields} };`)(...Object.values(bindings));
}

test('编排排序应用于普通查询与静默刷新，并可清除', async () => {
    assert.deepEqual(errors, []);
    assert.deepEqual(compileTemplate({ source: descriptor.template.content, filename, id: 'compose-sort' }).errors, []);
    assert.match(
        descriptor.template.content,
        /<el-select\s+v-model="composeSort"[^>]*clearable[^>]*value-on-clear=""[^>]*@change="search\(\)"/,
    );
    assert.match(descriptor.template.content, /:value="`\$\{field\}:ascending`"/);
    assert.match(descriptor.template.content, /:value="`\$\{field\}:descending`"/);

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
    const state = createState(
        bindings,
        'isActive, isExist, loading, data, searchName, currentCompose, composeSort, composeSortFields, search, refresh',
    );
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

function detailFixture() {
    const lists = [];
    const details = [];
    const stats = [];
    let revisit;
    const defer = (requests) => () => new Promise((resolve, reject) => requests.push({ resolve, reject }));
    const state = createState(
        {
            computed,
            reactive,
            ref,
            useGlobalStore: () => ({}),
            useSearchState: (_key, _state, options) => {
                revisit = options.onRevisit;
            },
            localStorage: { getItem: () => 'false', setItem: () => {} },
            searchCompose: defer(lists),
            inspect: defer(details),
            containerListStats: async (_config, ids) => {
                stats.push(ids);
                return { data: [] };
            },
            listComposeTemplate: async () => ({ data: [] }),
            loadBaseDir: async () => ({ data: '/fixture' }),
            composeOperate: async () => {},
            ElMessageBox: { confirm: async () => true },
            i18n: { global: { t: (key) => key } },
            MsgSuccess: () => {},
        },
        'isActive, isExist, isOnCreate, form, detailLoading, currentCompose, currentYamlPath, composeContent, ' +
            'data, tableData, searchName, search, refresh, loadDetail, inspectCompose, onOpenDialog, handleComposeOperate',
    );
    state.isActive.value = state.isExist.value = true;
    return { ...state, lists, details, stats, revisit };
}

for (const rejected of [false, true]) {
    test(`旧 YAML ${rejected ? '失败' : '成功'}时创建表单可用`, async () => {
        const ui = detailFixture();
        await ui.loadDetail({ name: 'previous', path: '/main.yaml', composeFileExists: false, containers: [] });
        ui.currentCompose.value.composeFileExists = true;
        ui.currentCompose.value.containers.push({ state: 'running', containerID: 'old-running' });
        const request = ui.inspectCompose('previous', '/main.yaml');
        const error = new Error('旧 YAML 请求失败');
        const completion = rejected ? assert.rejects(request, error) : request;
        assert.equal(ui.detailLoading.value, true);

        await ui.onOpenDialog();
        ui.form.dirName = 'draft';
        if (rejected) ui.details[0].reject(error);
        else ui.details[0].resolve({ data: '旧 YAML' });
        assert.equal(ui.detailLoading.value, false);
        await completion;
        assert.equal(ui.detailLoading.value, false);
        assert.equal(ui.isOnCreate.value, true);
        assert.equal(ui.form.dirName, 'draft');
        assert.equal(ui.composeContent.value, '');
        assert.deepEqual(ui.stats, []);
    });
}

for (const operationFirst of [true, false]) {
    test(`${operationFirst ? '操作' : '重访'}列表先返回时使用重访结果刷新详情`, async () => {
        const ui = detailFixture();
        const before = {
            name: 'project',
            path: '/main.yaml,/extra.yaml',
            composeFileExists: true,
            runningCount: 0,
            containers: [{ state: 'exited', containerID: 'project-container' }],
        };
        const after = {
            ...before,
            runningCount: 1,
            containers: [{ state: 'running', containerID: 'project-container' }],
        };
        await ui.loadDetail(before);
        ui.currentYamlPath.value = '/extra.yaml';
        const yaml = ui.inspectCompose(before.name, ui.currentYamlPath.value);
        ui.details[1].resolve({ data: '选中的 YAML' });
        await yaml;

        ui.handleComposeOperate('up', before);
        await setImmediate();
        const revisit = ui.revisit();
        const completeOperation = () => ui.lists[0].resolve({ data: { items: [before] } });
        if (operationFirst) {
            completeOperation();
            await setImmediate();
            assert.equal(ui.details.length, 2);
        }
        ui.lists[1].resolve({ data: { items: [after] } });
        await revisit;
        if (!operationFirst) completeOperation();
        await setImmediate();

        assert.equal(ui.data.value[0].runningCount, 1);
        assert.equal(ui.currentCompose.value.runningCount, 1);
        assert.equal(ui.tableData.value[0].state, 'running');
        assert.equal(ui.currentYamlPath.value, '/extra.yaml');
        assert.equal(ui.details.length, 3);
        ui.details[2].resolve({ data: '更新的 YAML' });
        await setImmediate();
        assert.deepEqual(ui.stats, [['project-container']]);
    });
}

for (const silent of [false, true]) {
    test(`筛选暂时隐藏当前项目后，${silent ? '静默轮询' : '普通查询'}匹配时仅刷新一次详情`, async () => {
        const ui = detailFixture();
        const before = { name: 'a', path: '/main.yaml,/extra.yaml', composeFileExists: true, runningCount: 0 };
        const after = {
            ...before,
            runningCount: 1,
            containers: [
                { state: 'running', containerID: 'a-running' },
                { state: 'exited', containerID: 'a-stopped' },
            ],
        };
        await ui.loadDetail(before);
        ui.currentYamlPath.value = '/extra.yaml';
        const yaml = ui.inspectCompose(before.name, ui.currentYamlPath.value);
        ui.details[1].resolve({ data: '选中的 YAML' });
        await yaml;

        ui.searchName.value = 'b';
        ui.handleComposeOperate('up', before);
        await setImmediate();
        ui.lists[0].resolve({ data: { items: [{ name: 'b' }] } });
        await setImmediate();
        assert.equal(ui.data.value[0].name, 'b');
        assert.equal(ui.currentCompose.value.name, 'a');
        assert.equal(ui.details.length, 2);

        ui.searchName.value = '';
        const restore = silent ? ui.refresh() : ui.search();
        ui.lists[1].resolve({ data: { items: [after] } });
        await restore;
        assert.equal(ui.currentCompose.value.runningCount, 1);
        assert.equal(ui.currentYamlPath.value, '/extra.yaml');
        ui.details[2].resolve({ data: '更新的 YAML' });
        await setImmediate();
        assert.deepEqual(ui.stats, [['a-running']]);

        const next = ui.refresh();
        ui.lists[2].resolve({ data: { items: [after] } });
        await next;
        assert.equal(ui.details.length, 3);
        assert.deepEqual(ui.stats, [['a-running']]);
    });
}
