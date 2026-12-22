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
                <TableSearch
                    :placeholder="
                        $t('commons.table.name') + ' / ' + $t('terminal.ip') + ' / ' + $t('commons.table.description')
                    "
                    @search="applyFilters"
                    v-model:searchName="info"
                />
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
                    :selection-context="() => [info]"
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
                    <template #footerLeft="{ selected, toggleSelection }">
                        <div class="footer-left-button" v-permission>
                            <el-select v-model="batchOperation" class="p-w-200">
                                <template #prefix>
                                    <el-checkbox :model-value="selected" @click.stop @change="toggleSelection" />
                                </template>
                                <el-option :label="$t('commons.table.setGroup')" value="group" />
                                <el-option :label="$t('commons.button.delete')" value="delete" />
                            </el-select>
                            <el-button
                                type="primary"
                                :disabled="!selects.length || !batchOperation"
                                @click="runBatchOperation"
                            >
                                {{ $t('website.batchOperate') }}
                                <span v-if="selects.length" class="ml-1">({{ selects.length }})</span>
                            </el-button>
                        </div>
                    </template>
                </ComplexTable>
            </template>
        </LayoutContent>

        <DrawerPro
            v-model="batchGroup.visible"
            :confirm-before-close="batchGroup.loading"
            :header="$t('commons.table.setGroup')"
            size="30%"
        >
            <el-form label-position="top">
                <el-form-item :label="$t('commons.table.group')" required>
                    <el-select v-model="batchGroup.groupID" :disabled="batchGroup.loading" filterable>
                        <el-option v-for="item in groupList" :key="item.id" :label="item.name" :value="item.id" />
                    </el-select>
                </el-form-item>
            </el-form>
            <template #footer>
                <el-button :disabled="batchGroup.loading" @click="batchGroup.visible = false">
                    {{ $t('commons.button.cancel') }}
                </el-button>
                <el-button
                    type="primary"
                    :loading="batchGroup.loading"
                    :disabled="!batchGroup.groupID"
                    @click="submitGroup"
                >
                    {{ $t('commons.button.confirm') }}
                </el-button>
            </template>
        </DrawerPro>
        <OpDialog ref="opRef" @search="refresh" />
        <OperateDialog @search="refresh" ref="dialogRef" />
        <GroupDialog @search="refresh" ref="dialogGroupRef" />
    </div>
</template>

<script setup lang="ts">
import { useSearchState } from '@/utils/search-reset';
import GroupDialog from '@/components/agent-group/index.vue';
import OperateDialog from '@/views/terminal/host/operate/index.vue';
import { batchUpdateHostGroup, deleteHost, editHostGroup, getHostUsers, searchHosts } from '@/api/modules/terminal';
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
const selects = ref<Host.Host[]>([]);
const batchOperation = ref<'group' | 'delete'>();
const batchGroup = reactive({
    visible: false,
    loading: false,
    groupID: undefined as number | undefined,
    ids: [] as number[],
});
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

const runBatchOperation = () => {
    if (batchOperation.value === 'delete') return onDelete();
    if (batchOperation.value === 'group') {
        batchGroup.ids = selects.value.map((host) => host.id);
        batchGroup.groupID = undefined;
        batchGroup.visible = true;
    }
};

const submitGroup = async () => {
    if (!batchGroup.groupID || batchGroup.loading) return;
    batchGroup.loading = true;
    try {
        await batchUpdateHostGroup({ ids: batchGroup.ids, groupID: batchGroup.groupID });
        batchGroup.visible = false;
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        await search();
    } finally {
        batchGroup.loading = false;
    }
};

const onDelete = (row?: Host.Host) => {
    const rows = row ? [row] : selects.value;
    const title = i18n.global.t('commons.button.delete');
    opRef.value.acceptParams({
        title,
        names: rows.map((host) => `${host.name}[${host.addr}]`),
        msg: i18n.global.t('commons.msg.operatorHelper', [i18n.global.t('terminal.host'), title]),
        api: deleteHost,
        params: { ids: rows.map((host) => host.id) },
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

const updateGroup = async (row: Host.Host) => {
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
        click: onDelete,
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
