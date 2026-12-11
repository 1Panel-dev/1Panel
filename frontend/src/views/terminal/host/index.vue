<template>
    <div>
        <LayoutContent v-loading="loading" :title="$t('terminal.host', 2)">
            <template #leftToolBar>
                <el-button type="primary" @click="onOpenDialog('create')">
                    {{ $t('terminal.addHost') }}
                </el-button>
                <el-button type="primary" plain @click="onOpenGroupDialog()">
                    {{ $t('commons.table.group') }}
                </el-button>
                <el-button type="primary" plain :disabled="selects.length === 0" @click="onBatchDelete(null)">
                    {{ $t('commons.button.delete') }}
                </el-button>
            </template>
            <template #rightToolBar>
                <el-select v-model="group" @change="applyFilters" clearable class="p-w-200">
                    <template #prefix>{{ $t('commons.table.group') }}</template>
                    <el-option :label="$t('commons.table.all')" value=""></el-option>
                    <el-option v-for="item in groupList" :key="item.id" :label="item.name" :value="String(item.id)" />
                </el-select>
                <el-select
                    v-model="userFilter"
                    :aria-label="$t('commons.login.username')"
                    :placeholder="$t('commons.table.all')"
                    clearable
                    filterable
                    class="p-w-200"
                    @change="applyFilters"
                >
                    <template #prefix>{{ $t('commons.login.username') }}</template>
                    <el-option :label="$t('commons.table.all')" value="" />
                    <el-option v-for="name in userList" :key="name" :label="name" :value="name" />
                </el-select>
                <TableSearch @search="applyFilters" v-model:searchName="info" />
                <TableRefresh @search="refresh" />
                <fu-table-column-select
                    :columns="columns"
                    trigger="hover"
                    :title="$t('commons.table.selectColumn')"
                    popper-class="popper-class"
                    :only-icon="true"
                />
            </template>
            <template #main>
                <ComplexTable
                    :columns="columns"
                    localKey="terminalHostColumn"
                    :cache-pagination="false"
                    :pagination-config="paginationConfig"
                    v-model:selects="selects"
                    :data="data"
                    @search="search"
                    @sort-change="changeSort"
                >
                    <el-table-column type="selection" fix />
                    <el-table-column :label="$t('terminal.ip')" prop="addr" sortable="custom" fix />
                    <el-table-column
                        :label="$t('commons.login.username')"
                        show-overflow-tooltip
                        prop="user"
                        sortable="custom"
                    />
                    <el-table-column :label="$t('commons.table.port')" prop="port" sortable="custom" />
                    <el-table-column
                        :label="$t('commons.table.group')"
                        prop="group"
                        sortable="custom"
                        min-width="80"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <fu-select-rw-switch v-model="row.groupID" @change="updateGroup(row)">
                                <template #read>
                                    {{ row.groupBelong }}
                                </template>
                                <el-option
                                    v-for="item in groupList"
                                    :key="item.id"
                                    :label="item.name"
                                    :value="item.id"
                                />
                            </fu-select-rw-switch>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('commons.table.title')" show-overflow-tooltip prop="name" />
                    <el-table-column
                        :label="$t('commons.table.description')"
                        show-overflow-tooltip
                        prop="description"
                    />
                    <el-table-column :label="$t('terminal.authMode')" prop="authMode" sortable="custom" min-width="100">
                        <template #default="{ row }">
                            {{
                                $t(
                                    row.authMode === 'passwordless'
                                        ? 'terminal.passwordless'
                                        : row.authMode === 'key'
                                          ? 'terminal.keyMode'
                                          : 'terminal.passwordMode',
                                )
                            }}
                        </template>
                    </el-table-column>
                    <fu-table-operations width="200px" :buttons="buttons" :label="$t('commons.table.operate')" fix />
                </ComplexTable>
            </template>
        </LayoutContent>

        <OpDialog ref="opRef" @search="refresh" />
        <OperateDialog @search="refresh" ref="dialogRef" />
        <GroupDialog @search="refresh" ref="dialogGroupRef" />
    </div>
</template>

<script setup lang="ts">
import { useSearchState } from '@/utils/search-reset';
import GroupDialog from '@/components/agent-group/index.vue';
import OperateDialog from '@/views/terminal/host/operate/index.vue';
import { deleteHost, editHostGroup, getHostUsers, searchHosts } from '@/api/modules/terminal';
import { getAgentGroupList } from '@/api/modules/group';
import { toRef, reactive, ref } from 'vue';
import i18n from '@/lang';
import { Host } from '@/api/interface/host';
import type { HostConnectTarget } from '@/components/terminal/connection-menu/types';
import type { FuTableColumnConfig } from '@/components/table/shared';
import { MsgSuccess } from '@/utils/message';

const emit = defineEmits<{ connect: [target: HostConnectTarget] }>();

const columns = ref<FuTableColumnConfig[]>([]);
const tableSort = reactive({ orderBy: '', order: '' });
const changeSort = ({ prop, order }: { prop: string; order: string | null }) => {
    tableSort.orderBy = order ? prop : '';
    tableSort.order = order || '';
    paginationConfig.currentPage = 1;
    search();
};
const loading = ref();
const data = ref();
const groupList = ref();
const selects = ref<any>([]);
const paginationConfig = reactive({
    currentPage: 1,
    pageSize: 20,
    total: 0,
});
const info = ref();
const userFilter = ref('');
const group = ref('');
const userList = ref<string[]>([]);
useSearchState('terminal/host/index', {
    search: info,
    userFilter,
    group,
    page: toRef(paginationConfig, 'currentPage'),
    pageSize: toRef(paginationConfig, 'pageSize'),
});

const opRef = ref();

const acceptParams = () => {
    refresh();
};

const dialogRef = ref();
const onOpenDialog = async (
    title: string,
    rowData: Partial<Host.Host> = {
        port: 22,
        user: 'root',
        authMode: 'password',
    },
) => {
    let params = {
        title,
        rowData: { ...rowData },
    };
    dialogRef.value!.acceptParams(params);
};

const dialogGroupRef = ref();
const onOpenGroupDialog = () => {
    dialogGroupRef.value!.acceptParams({ type: 'host' });
};

const onBatchDelete = async (row: Host.Host | null) => {
    let names = [];
    let ids = [];
    if (row) {
        names = [row.name + '[' + row.addr + ']'];
        ids = [row.id];
    } else {
        selects.value.forEach((item: Host.Host) => {
            names.push(item.name + '[' + item.addr + ']');
            ids.push(item.id);
        });
    }
    opRef.value.acceptParams({
        title: i18n.global.t('commons.button.delete'),
        names: names,
        msg: i18n.global.t('commons.msg.operatorHelper', [
            i18n.global.t('terminal.host'),
            i18n.global.t('commons.button.delete'),
        ]),
        api: deleteHost,
        params: { ids: ids },
    });
};

const refresh = () => {
    // Options only change after edits or an explicit refresh, not pagination or sorting.
    void Promise.allSettled([
        getAgentGroupList('host').then((res) => {
            groupList.value = res.data;
        }),
        getHostUsers().then((res) => {
            userList.value = res.data || [];
        }),
    ]);
    return search();
};

const updateGroup = async (row: any) => {
    await editHostGroup({ id: row.id, groupID: row.groupID });
    search();
    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
};

const buttons = [
    {
        label: i18n.global.t('commons.button.conn'),
        click: (row: Host.Host) => {
            const address = `${row.user}@${row.addr}:${row.port}`;
            emit('connect', { id: row.id, title: row.name ? `${row.name} - ${address}` : address });
        },
    },
    {
        label: i18n.global.t('commons.button.edit'),
        click: (row: any) => {
            onOpenDialog('edit', row);
        },
    },
    {
        label: i18n.global.t('commons.button.delete'),
        click: (row: Host.Host) => {
            onBatchDelete(row);
        },
    },
];

const applyFilters = () => {
    paginationConfig.currentPage = 1;
    search();
};

let searchVersion = 0;
const search = async () => {
    const version = ++searchVersion;
    const params = {
        page: paginationConfig.currentPage,
        pageSize: paginationConfig.pageSize,
        groupID: Number(group.value),
        info: info.value,
        userFilter: userFilter.value,
        orderBy: tableSort.orderBy,
        order: tableSort.order,
    };
    loading.value = true;
    try {
        const res = await searchHosts(params);
        if (version !== searchVersion) return;
        data.value = res.data.items || [];
        paginationConfig.total = res.data.total;
    } catch {
        // The HTTP client reports request errors; preserve the last successful result.
    } finally {
        if (version === searchVersion) loading.value = false;
    }
};

defineExpose({
    acceptParams,
});
</script>
