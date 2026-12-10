<template>
    <div>
        <LayoutContent v-loading="loading || batchPending" v-if="!reportRow" :title="$t('menu.cronjob')">
            <template #leftToolBar>
                <el-button type="primary" :disabled="!canCreateTask" @click="onOpenDialog('')">
                    {{ $t('commons.button.create') }}
                </el-button>
                <el-button v-permission v-node-admin @click="onOpenGroupDialog()">
                    {{ $t('commons.table.group') }}
                </el-button>
                <el-button-group>
                    <el-button plain :disabled="!canOperateSelection" @click="onBatchChangeStatus('enable')">
                        {{ $t('commons.button.enable') }}
                    </el-button>
                    <el-button plain :disabled="!canOperateSelection" @click="onBatchChangeStatus('disable')">
                        {{ $t('commons.button.disable') }}
                    </el-button>
                    <el-tooltip :disabled="!selectionHasRunningPlan" :content="$t('xpack.cluster.taskRunning')">
                        <el-button
                            plain
                            :disabled="!canOperateSelection || selectionHasRunningPlan"
                            @click="onDelete()"
                        >
                            {{ $t('commons.button.delete') }}
                        </el-button>
                    </el-tooltip>
                </el-button-group>

                <el-button-group>
                    <el-button :disabled="!canCreateTask" @click="onImport">
                        {{ $t('commons.button.import') }}
                    </el-button>
                    <el-button :disabled="!canOperateSelection" @click="onExport">
                        {{ $t('commons.button.export') }}
                    </el-button>
                </el-button-group>
            </template>
            <template #rightToolBar>
                <TableViewSwitch v-model="viewMode" storage-key="cronjob" />
                <el-select v-if="canViewClusterPlans" v-model="searchType" @change="resetPageAndSearch" class="p-w-200">
                    <template #prefix>{{ $t('cronjob.taskType') }}</template>
                    <el-option :label="$t('cronjob.all')" value="all" />
                    <el-option :label="$t('cronjob.clusterBackup')" :value="clusterBackupTaskType" />
                </el-select>
                <el-select v-model="searchGroupID" @change="resetPageAndSearch" clearable class="p-w-200">
                    <template #prefix>{{ $t('commons.table.group') }}</template>
                    <el-option v-for="item in groupOptions" :key="item.id" :label="item.name" :value="item.id" />
                </el-select>
                <TableSearch @search="search()" v-model:searchName="searchName" />
                <TableRefresh @search="search()" />
                <TableSetting title="cronjob-refresh" @search="search()" />
            </template>
            <template #main>
                <ComplexTable
                    :selection-context="() => [searchName, searchGroupID, searchType, currentNode]"
                    :row-key="cronjobRowKey"
                    :cache-pagination="false"
                    :pagination-config="paginationConfig"
                    :default-sort="
                        paginationConfig.order !== 'null'
                            ? { prop: paginationConfig.orderBy, order: paginationConfig.order }
                            : undefined
                    "
                    v-model:view-mode="viewMode"
                    v-model:selects="selects"
                    @sort-change="search"
                    @search="search"
                    :data="data"
                    :heightDiff="300"
                >
                    <el-table-column type="selection" :selectable="canSelectRow" fix />
                    <el-table-column
                        :label="$t('cronjob.taskName')"
                        :min-width="180"
                        prop="name"
                        sortable
                        card-type="name"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <el-text type="primary" class="cursor-pointer" @click="loadDetail(row)">
                                {{ row.name }}
                            </el-text>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('cronjob.taskType')" prop="type" min-width="130" card-type="content">
                        <template #default="{ row }">
                            <el-tooltip
                                v-if="row.clusterPlan"
                                :content="`${row.clusterPlan.clusterName} · ${clusterExtension?.appName(row.clusterPlan.app)}`"
                                :trigger="['hover', 'focus', 'click']"
                                placement="top"
                            >
                                <span class="cursor-help" tabindex="0">{{ taskTypeLabel(row.type) }}</span>
                            </el-tooltip>
                            <span v-else>{{ taskTypeLabel(row.type) }}</span>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('commons.table.group')"
                        min-width="120"
                        prop="group"
                        card-type="content"
                    >
                        <template #default="{ row }">
                            <fu-select-rw-switch
                                :model-value="rowGroupID(row)"
                                :write-trigger="canEditRowGroup(row) ? 'onClick' : 'disabled'"
                                @change="updateGroup(row, $event)"
                            >
                                <template #read>
                                    {{ rowGroupName(row) }}
                                </template>
                                <el-option
                                    v-for="item in groupOptions"
                                    :key="item.id"
                                    :label="item.name"
                                    :value="item.id"
                                />
                            </fu-select-rw-switch>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('commons.table.status')"
                        :min-width="90"
                        prop="status"
                        sortable
                        card-type="status"
                    >
                        <template #default="{ row }">
                            <Status
                                v-if="['Enable', 'Disable', 'Pending'].includes(row.status)"
                                :status="row.status"
                                :operate="canManageRow(row) && row.status !== 'Pending'"
                                :disabled="listMutationPending"
                                @click="onChangeStatus(row)"
                            />
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('cronjob.cronSpec')"
                        show-overflow-tooltip
                        :min-width="120"
                        card-type="description"
                    >
                        <template #default="{ row }">
                            <div v-for="(item, index) of row.spec.split('&&')" :key="index">
                                <div v-if="row.expand || (!row.expand && index < 3)">
                                    <span>
                                        {{ scheduleLabel(row, item) }}
                                    </span>
                                </div>
                            </div>
                            <div v-if="!row.expand && row.spec.split('&&').length > 3">
                                <el-button type="primary" link @click="row.expand = true">
                                    {{ $t('commons.button.expand') }}...
                                </el-button>
                            </div>
                            <div v-if="row.expand && row.spec.split('&&').length > 3">
                                <el-button type="primary" link @click="row.expand = false">
                                    {{ $t('commons.button.collapse') }}
                                </el-button>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('cronjob.retainCopies')"
                        :min-width="120"
                        prop="retainCopies"
                        card-type="content"
                    >
                        <template #default="{ row }">
                            <el-button
                                v-if="row.clusterPlan || hasBackup(row.type)"
                                :disabled="!canViewBackups(row)"
                                @click="loadBackups(row)"
                                plain
                                size="small"
                            >
                                {{ row.retainCopies }}{{ $t('cronjob.retainCopiesUnit') }}
                            </el-button>
                            <span v-else>{{ row.retainCopies }}</span>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('cronjob.lastRecordTime')"
                        :min-width="120"
                        show-overflow-tooltip
                        prop="lastRecordTime"
                        card-type="description"
                    >
                        <template #default="{ row }">
                            <span :title="row.clusterPlan?.latestMessage || undefined">
                                <el-button
                                    v-if="row.lastRecordStatus === 'Success'"
                                    icon="Select"
                                    link
                                    type="success"
                                />
                                <el-button
                                    v-else-if="row.lastRecordStatus === 'Failed' || row.lastRecordStatus === 'Canceled'"
                                    icon="CloseBold"
                                    link
                                    :type="row.lastRecordStatus === 'Failed' ? 'danger' : 'info'"
                                />
                                <el-button
                                    v-else-if="runningRecordStatuses.includes(row.lastRecordStatus ?? '')"
                                    :loading="true"
                                    link
                                    type="info"
                                />
                                <el-button
                                    v-else-if="row.lastRecordStatus === 'Warning'"
                                    icon="Warning"
                                    link
                                    type="warning"
                                />
                                <el-button
                                    v-else-if="row.lastRecordStatus === 'Unexecuted'"
                                    icon="Minus"
                                    link
                                    type="info"
                                />
                                {{ row.lastRecordTime }}
                            </span>
                        </template>
                    </el-table-column>
                    <el-table-column :min-width="120" :label="$t('setting.backupAccount')" card-type="content-full">
                        <template #default="{ row }">
                            <span v-if="!row.clusterPlan && !hasBackup(row.type)">-</span>
                            <div v-else>
                                <el-button plain size="small" v-if="row.downloadAccount">
                                    {{
                                        row.downloadAccount === 'localhost' ? $t('setting.LOCAL') : row.downloadAccount
                                    }}
                                </el-button>
                                <span v-else>-</span>
                                <el-button
                                    v-if="row.sourceAccounts?.length > 1"
                                    plain
                                    size="small"
                                    @click="openBackupAccounts(row)"
                                >
                                    +{{ row.sourceAccounts.length - 1 }}
                                </el-button>
                            </div>
                        </template>
                    </el-table-column>
                    <fu-table-operations
                        width="200px"
                        :buttons="buttons"
                        :ellipsis="2"
                        :label="$t('commons.table.operate')"
                        :min-width="isMobile ? 'auto' : 200"
                        :fixed="isMobile ? false : 'right'"
                        fix
                        card-type="button"
                    />
                </ComplexTable>
            </template>
        </LayoutContent>

        <OpDialog ref="opRef">
            <template #content>
                <el-form class="mt-4 mb-1" v-if="showClean" ref="deleteForm" label-position="left">
                    <el-form-item>
                        <el-checkbox v-model="cleanData" :label="$t('cronjob.cleanData')" />
                        <el-checkbox
                            v-if="cleanData"
                            v-model="cleanRemoteData"
                            :label="$t('cronjob.cleanRemoteData')"
                        />
                        <span class="input-help">
                            {{ $t('cronjob.cleanDataHelper') }}
                        </span>
                    </el-form-item>
                </el-form>
            </template>
        </OpDialog>
        <OpDialog ref="opExportRef" />
        <GroupDialog @search="search()" ref="dialogGroupRef" />
        <Records
            v-if="reportRow"
            ref="dialogRecordRef"
            :can-manage-cluster="reportRow.clusterPlan ? canManagePlan(reportRow.clusterPlan) : false"
            @close="onReportClosed"
        />
        <Import
            :can-import-ordinary="canManageAgentCronjobs"
            :can-import-cluster="canManageClusterPlans"
            @search="search"
            ref="dialogImportRef"
        />
        <Backups @search="search" ref="dialogBackupRef" />
        <component
            :is="clusterExtension?.ClusterBackupPlanDrawer"
            v-if="backupClusterPlan"
            :key="backupClusterPlan.id"
            :plan="backupClusterPlan"
            ref="clusterBackupPlanDrawerRef"
        />
        <el-dialog v-model="backupAccountsVisible" :title="$t('setting.backupAccount')" width="400px">
            <div v-for="account in backupAccounts" :key="account" class="mb-2">
                {{ account === 'localhost' ? $t('setting.LOCAL') : account }}
                <el-icon v-if="account === downloadAccount" size="12" class="relative top-px left-1"><Star /></el-icon>
            </div>
        </el-dialog>
    </div>
</template>

<script lang="ts" setup>
import { useSearchState } from '@/utils/search-reset';
import Records from '@/views/cronjob/cronjob/record/index.vue';
import Backups from '@/views/cronjob/cronjob/backup/index.vue';
import Import from '@/views/cronjob/cronjob/import/index.vue';
import { serializeCronjobBundle } from '@/views/cronjob/cronjob/import/transfer';
import {
    computed,
    nextTick,
    onActivated,
    onDeactivated,
    onMounted,
    onUnmounted,
    ref,
    shallowRef,
    toRef,
    toRefs,
    watch,
} from 'vue';
import { useDocumentVisibility, useIntervalFn } from '@vueuse/core';
import {
    deleteCronjob,
    editCronjobGroup,
    exportCronjob,
    searchCronjobPage,
    handleOnce,
    updateStatus,
} from '@/api/modules/cronjob';
import i18n from '@/lang';
import { Cronjob } from '@/api/interface/cronjob';
import GroupDialog from '@/components/group/index.vue';
import { ElMessageBox } from 'element-plus';
import { MsgError, MsgSuccess, MsgWarning } from '@/utils/message';
import { hasBackup, runningRecordStatuses, transSpecToStr } from './helper';
import { cronjobRowKey, isCronjobSelectable, loadCronjobListPage, splitCronjobSelection } from './list-pagination';
import { getCurrentDateFormatted } from '@/utils/date';
import { downloadBlob } from '@/utils/file';
import { getGroupList } from '@/api/modules/group';
import type { Group } from '@/api/interface/group';
import { routerToNameWithQuery } from '@/utils/router';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { useOperateNodeContext } from '@/composables/useOperateNodeContext';
import { usePageState } from '@/composables/usePageState';
import { hasManagePermissionAccess } from '@/utils/permission';
import {
    clusterBackupTaskType,
    loadClusterBackupCronjobExtension,
    useClusterBackupCronjob,
    type ClusterBackupPlan,
    type ClusterBackupPlanTransfer,
} from '@/extensions/cronjob';

type AgentCronjobRow = Cronjob.CronjobInfo & { clusterPlan?: never };
type ClusterCronjobRow = Pick<
    Cronjob.CronjobInfo,
    | 'id'
    | 'name'
    | 'type'
    | 'groupID'
    | 'spec'
    | 'specCustom'
    | 'status'
    | 'retainCopies'
    | 'sourceAccounts'
    | 'downloadAccount'
    | 'lastRecordStatus'
    | 'lastRecordTime'
> & {
    clusterPlan: ClusterBackupPlan;
};
type CronjobRow = AgentCronjobRow | ClusterCronjobRow;

const taskTypeLabel = (type: string) => {
    const key = type === 'clean' ? 'setting.diskClean' : `cronjob.${type}`;
    const label = i18n.global.t(key);
    return label === key ? type || '-' : label;
};

const scheduleLabel = (row: CronjobRow, expression: string): string => {
    if (row.clusterPlan) return clusterExtension.value?.formatSchedule(expression) ?? expression;
    return row.specCustom ? expression : transSpecToStr(expression);
};

const { currentNode, isMobile } = useGlobalStore();
useOperateNodeContext(currentNode);
const { canView: canViewClusterPlans, canManage: canManageClusterPlans } = useClusterBackupCronjob();
const canManageAgentCronjobs = computed(() => hasManagePermissionAccess('cronjob_view', { nodeAdmin: true }));
const canCreateTask = computed(() => canManageClusterPlans.value || canManageAgentCronjobs.value);
const clusterExtension = shallowRef<Awaited<ReturnType<typeof loadClusterBackupCronjobExtension>>>(null);
const backupClusterPlan = shallowRef<ClusterBackupPlan>();
const clusterBackupPlanDrawerRef = ref<{ open: () => void }>();

const loading = ref(false);
const viewMode = ref<'table' | 'card'>('table');
const selects = ref<CronjobRow[]>([]);
const reportRow = shallowRef<CronjobRow>();
const batchPending = ref(false);
const rowMutationPending = ref(false);
const listMutationPending = computed(() => batchPending.value || rowMutationPending.value);

const opRef = ref();
const showClean = ref();
const cleanData = ref();
const cleanRemoteData = ref();
const opExportRef = ref();
const dialogImportRef = ref();

const data = ref<CronjobRow[]>([]);
const groupOptions = ref<Group.GroupInfo[]>([]);
const groupsByID = computed(() => new Map(groupOptions.value.map((group) => [group.id, group])));
const defaultGroupID = computed(() => groupOptions.value.find((group) => group.isDefault)?.id);
const dialogGroupRef = ref();
const canManagePlan = (plan: ClusterBackupPlan) =>
    canViewClusterPlans.value && (plan.canManage ?? canManageClusterPlans.value);

const isClusterPlanRunning = (plan: ClusterBackupPlan) => runningRecordStatuses.includes(plan.latestStatus ?? '');

const canManageRow = (row: CronjobRow) =>
    row.clusterPlan ? canManagePlan(row.clusterPlan) : canManageAgentCronjobs.value;
const canEditRowGroup = (row: CronjobRow) =>
    canManageRow(row) &&
    !listMutationPending.value &&
    groupOptions.value.length > 0 &&
    (!row.clusterPlan || !!clusterExtension.value);
const rowGroupID = (row: CronjobRow) => row.groupID || defaultGroupID.value;
const rowGroupName = (row: CronjobRow) => {
    const group = groupsByID.value.get(rowGroupID(row));
    if (group) return group.name;
    if (row.clusterPlan?.groupName) return row.clusterPlan.groupName;
    return row.clusterPlan && !row.clusterPlan.groupID ? i18n.global.t('commons.table.default') : '-';
};
const canViewBackups = (row: CronjobRow) =>
    row.clusterPlan ? canViewClusterPlans.value : canManageAgentCronjobs.value;
const rowHasRunningPlan = (row: CronjobRow) => !!row.clusterPlan && isClusterPlanRunning(row.clusterPlan);

const canSelectRow = (row: CronjobRow) =>
    isCronjobSelectable(row, canManageAgentCronjobs.value, !!row.clusterPlan && canManagePlan(row.clusterPlan));

const canOperateSelection = computed(
    () => !listMutationPending.value && selects.value.length > 0 && selects.value.every(canSelectRow),
);
const selectionHasRunningPlan = computed(() => selects.value.some(rowHasRunningPlan));
const pageState = usePageState(() => ({
    paginationConfig: {
        currentPage: 1,
        pageSize: 20,
        total: 0,
        orderBy: 'createdAt',
        order: 'null',
    },
    searchName: undefined as string | undefined,
    searchGroupID: undefined as number | undefined,
}));
const paginationConfig = pageState.paginationConfig;
const { searchName, searchGroupID } = toRefs(pageState);
const searchType = ref<'all' | typeof clusterBackupTaskType>('all');
const clusterPlansOnly = computed(() => canViewClusterPlans.value && searchType.value === clusterBackupTaskType);
let searchVersion = 0;
let fetching = false;
const listActive = ref(true);
useSearchState(
    'cronjob/cronjob/index',
    { search: searchName, page: toRef(paginationConfig, 'currentPage'), pageSize: toRef(paginationConfig, 'pageSize') },
    { onRevisit: () => search() },
);

const resetPageAndSearch = () => {
    paginationConfig.currentPage = 1;
    void search();
};

const loadClusterPlans = async (
    query: string,
    groupIDs: number[],
    orderBy: string,
    order: string,
    background: boolean,
): Promise<ClusterCronjobRow[]> => {
    clusterExtension.value ??= await loadClusterBackupCronjobExtension();
    const extension = clusterExtension.value;
    if (!extension) return [];
    const { data } = await extension.listClusterBackupPlans(background);
    return (data.items ?? [])
        .filter((plan) => !groupIDs.length || groupIDs.includes(plan.groupID ?? 0))
        .filter((plan) => [plan.name, plan.clusterName].some((value) => value?.toLowerCase().includes(query)))
        .map((plan): ClusterCronjobRow => ({
            id: plan.id,
            name: plan.name,
            type: clusterBackupTaskType,
            groupID: plan.groupID ?? 0,
            spec: plan.spec,
            specCustom: true,
            status: plan.enabled ? 'Enable' : 'Disable',
            retainCopies: plan.retainCopies,
            lastRecordStatus: plan.latestStatus ?? '',
            lastRecordTime: plan.latestRunAt ? extension.planTime(plan.latestRunAt) : '-',
            sourceAccounts: (plan.accounts ?? []).map((account) => (account === 'local' ? 'localhost' : account)),
            downloadAccount: plan.defaultAccount === 'local' ? 'localhost' : plan.defaultAccount,
            clusterPlan: plan,
        }))
        .sort((left, right) => {
            if (order === 'null' || (orderBy !== 'name' && orderBy !== 'status')) return 0;
            const comparison = left[orderBy].localeCompare(right[orderBy]);
            return order === 'ascending' ? comparison : -comparison;
        });
};

const search = async (column?: any, background = false) => {
    if (!listActive.value) return;
    if (column) {
        paginationConfig.orderBy = column.order ? column.prop : 'createdAt';
        paginationConfig.order = column.order || 'null';
    }
    const group = searchGroupID.value;
    const params = {
        info: searchName.value ?? '',
        groupIDs: group ? (group === defaultGroupID.value ? [group, 0] : [group]) : [],
        page: paginationConfig.currentPage,
        pageSize: paginationConfig.pageSize,
        orderBy: paginationConfig.orderBy,
        order: paginationConfig.order,
    } satisfies Cronjob.Search;
    const clusterOnly = clusterPlansOnly.value;
    const node = currentNode.value;
    const version = ++searchVersion;
    const isCurrent = () => version === searchVersion && node === currentNode.value;
    let sourceFailed = false;
    fetching = true;
    loading.value = !background;
    try {
        const clusterRows = canViewClusterPlans.value
            ? await loadClusterPlans(
                  params.info.trim().toLowerCase(),
                  params.groupIDs,
                  params.orderBy,
                  params.order,
                  background,
              ).catch(() => {
                  sourceFailed = true;
                  return [];
              })
            : [];
        if (!isCurrent()) return;
        const loadAgentPage = async (page: number) => {
            if (!isCurrent()) return;
            return searchCronjobPage({ ...params, page }, undefined, background)
                .then(({ data }) => data)
                .catch(() => {
                    sourceFailed = true;
                    return undefined;
                });
        };
        const { items, total } = await loadCronjobListPage<ClusterCronjobRow, AgentCronjobRow>(
            params.page,
            params.pageSize,
            clusterRows,
            clusterOnly ? undefined : loadAgentPage,
        );
        if (!isCurrent()) return;
        if (background && sourceFailed) {
            // A failed source can change the combined pagination. Refresh only rows we can match.
            const latestRows = new Map([...clusterRows, ...items].map((row) => [cronjobRowKey(row), row]));
            data.value = data.value.map((row) => latestRows.get(cronjobRowKey(row)) ?? row);
            return;
        }
        const lastPage = Math.max(1, Math.ceil(total / params.pageSize));
        if (params.page > lastPage) {
            paginationConfig.currentPage = lastPage;
            void search(undefined, background);
            return;
        }
        data.value = items;
        paginationConfig.total = total;
        if (!background) void loadGroups(isCurrent).catch(() => {});
    } finally {
        if (version === searchVersion) {
            fetching = false;
            loading.value = false;
        }
    }
};

const visibility = useDocumentVisibility();
const shouldRefreshRunningRows = computed(
    () =>
        listActive.value &&
        !reportRow.value &&
        visibility.value === 'visible' &&
        data.value.some((row) => runningRecordStatuses.includes(row.lastRecordStatus ?? '')),
);
const { pause: pauseRunningRowsRefresh, resume: resumeRunningRowsRefresh } = useIntervalFn(
    () => {
        if (shouldRefreshRunningRows.value && !fetching && !listMutationPending.value) void search(undefined, true);
    },
    5000,
    { immediate: false },
);
watch(shouldRefreshRunningRows, (refresh) => {
    if (refresh) resumeRunningRowsRefresh();
    else pauseRunningRowsRefresh();
});

const dialogRecordRef = ref<InstanceType<typeof Records>>();
const dialogBackupRef = ref();
const backupAccountsVisible = ref(false);
const backupAccounts = ref<string[]>([]);
const downloadAccount = ref('');

const onOpenDialog = (id: string, type?: typeof clusterBackupTaskType) => {
    routerToNameWithQuery('CronjobOperate', type ? { id, type } : { id });
};

const resolveBatchRows = (rows: CronjobRow[], node: string, singleAgentDelete = false) => {
    const currentRows = new Map(data.value.map((row) => [cronjobRowKey(row), row]));
    const resolved: CronjobRow[] = [];
    if (!listActive.value || node !== currentNode.value || listMutationPending.value) return resolved;
    for (const row of rows) {
        const current = currentRows.get(cronjobRowKey(row));
        const allowed = current && (singleAgentDelete ? canManageAgentCronjobs.value : canSelectRow(current));
        if (!allowed) return [];
        resolved.push(current);
    }
    return resolved;
};

const showBatchResult = (requested: number, failed: CronjobRow[], successMessage?: string) => {
    const names = failed.map((row) => `${row.name} (${taskTypeLabel(row.type)})`).join(', ');
    if (failed.length === requested) {
        MsgError(i18n.global.t('cronjob.batchOperationFailed', [names]));
    } else if (failed.length > 0) {
        MsgWarning(i18n.global.t('cronjob.batchPartialFailure', [names]));
    } else if (successMessage) {
        MsgSuccess(i18n.global.t(successMessage));
    }
};

const runMutationBatch = async (
    rows: CronjobRow[],
    operation: (row: CronjobRow) => Promise<unknown>,
    successMessage: string,
) => {
    batchPending.value = true;
    const failed: CronjobRow[] = [];
    try {
        for (const row of rows) {
            try {
                await operation(row);
            } catch {
                failed.push(row);
            }
        }
        showBatchResult(rows.length, failed, successMessage);
        if (listActive.value) await search();
    } finally {
        batchPending.value = false;
    }
};

const onDelete = (row?: CronjobRow) => {
    if (listMutationPending.value) return;
    if (
        row ? !canManageRow(row) || rowHasRunningPlan(row) : !canOperateSelection.value || selectionHasRunningPlan.value
    )
        return;
    const rows = row ? [row] : [...selects.value];
    const node = currentNode.value;
    const hasClusterPlan = rows.some((item) => item.clusterPlan);
    showClean.value = hasClusterPlan || rows.some((item) => hasBackup(item.type));
    cleanData.value = false;
    cleanRemoteData.value = !hasClusterPlan;
    opRef.value.acceptParams({
        title: i18n.global.t('commons.button.delete'),
        names: rows.map((item) => item.name),
        msg: i18n.global.t('commons.msg.operatorHelper', [
            i18n.global.t('menu.cronjob'),
            i18n.global.t('commons.button.delete'),
        ]),
        api: async () => {
            const currentRows = resolveBatchRows(rows, node, !!row && !row.clusterPlan);
            const extension = clusterExtension.value;
            if (!currentRows.length || (hasClusterPlan && !extension)) {
                showBatchResult(rows.length, rows);
                return;
            }
            if (currentRows.some((item) => item.clusterPlan && isClusterPlanRunning(item.clusterPlan))) {
                MsgWarning(i18n.global.t('xpack.cluster.taskRunning'));
                return;
            }
            const deleteBackups = cleanData.value;
            const deleteRemote = deleteBackups && cleanRemoteData.value;
            await runMutationBatch(
                currentRows,
                (item) =>
                    item.clusterPlan
                        ? extension.deleteClusterBackupPlan(item.id, deleteBackups, deleteRemote)
                        : deleteCronjob(
                              { ids: [item.id], cleanData: deleteBackups, cleanRemoteData: deleteRemote },
                              node,
                          ),
                'commons.msg.deleteSuccess',
            );
        },
        noMsg: true,
    });
};

const onImport = () => {
    if (canCreateTask.value) dialogImportRef.value?.acceptParams();
};

const onExport = () => {
    if (!canOperateSelection.value) return;
    const rows = [...selects.value];
    const node = currentNode.value;
    opExportRef.value.acceptParams({
        title: i18n.global.t('commons.button.export'),
        names: rows.map((item) => item.name),
        msg: i18n.global.t('commons.msg.operatorHelper', [
            i18n.global.t('menu.cronjob'),
            i18n.global.t('commons.button.export'),
        ]),
        api: () => exportSelection(rows, node),
        noMsg: true,
    });
};

const exportSelection = async (rows: CronjobRow[], node: string) => {
    const currentRows = resolveBatchRows(rows, node);
    const extension = clusterExtension.value;
    const { ordinary, cluster } = splitCronjobSelection(currentRows);
    if (!currentRows.length || (cluster.length && !extension)) {
        showBatchResult(rows.length, rows);
        return;
    }
    batchPending.value = true;
    try {
        const date = getCurrentDateFormatted();
        const failed: CronjobRow[] = [];
        let ordinaryFile: Blob | undefined;
        let plans: ClusterBackupPlanTransfer[] | undefined;
        if (ordinary.length) {
            try {
                ordinaryFile = await exportCronjob({ ids: ordinary.map((item) => item.id) }, node);
            } catch {
                failed.push(...ordinary);
            }
        }
        if (cluster.length) {
            try {
                plans = await extension.exportClusterBackupPlans(cluster.map((item) => item.id));
            } catch {
                failed.push(...cluster);
            }
        }
        if (ordinaryFile && plans) {
            const content = serializeCronjobBundle(JSON.parse(await ordinaryFile.text()), plans);
            downloadBlob(new Blob([content], { type: 'application/json' }), `1panel-cronjob-${date}.json`);
        } else if (ordinaryFile) {
            downloadBlob(ordinaryFile, `1panel-cronjob-${date}.json`);
        } else if (plans) {
            const content = JSON.stringify({ version: 1, type: clusterBackupTaskType, plans }, null, 4);
            downloadBlob(new Blob([content], { type: 'application/json' }), `1panel-cluster-backup-plans-${date}.json`);
        }
        showBatchResult(rows.length, failed);
    } catch {
        showBatchResult(rows.length, rows);
    } finally {
        batchPending.value = false;
    }
};

const loadGroups = async (isCurrent: () => boolean) => {
    const res = await getGroupList('cronjob');
    if (!listActive.value || !isCurrent()) return;
    const selected = searchGroupID.value;
    const wasDefault = selected === defaultGroupID.value;
    groupOptions.value = res.data || [];
    if (!selected) return;
    if (!groupsByID.value.has(selected)) {
        searchGroupID.value = undefined;
        resetPageAndSearch();
    } else if (wasDefault !== (selected === defaultGroupID.value)) {
        void search();
    }
};

const updateGroup = async (row: CronjobRow, groupID: number) => {
    if (!canEditRowGroup(row) || !groupsByID.value.has(groupID)) return;
    const node = currentNode.value;
    rowMutationPending.value = true;
    try {
        if (row.clusterPlan) {
            await clusterExtension.value.setClusterBackupPlanGroup(row.id, groupID);
        } else {
            await editCronjobGroup(row.id, groupID, node);
        }
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        if (listActive.value && node === currentNode.value) await search();
    } finally {
        rowMutationPending.value = false;
    }
};

const onOpenGroupDialog = () => {
    dialogGroupRef.value!.acceptParams({ type: 'cronjob', hideDefaultButton: true });
};

const onChangeStatus = (row: CronjobRow) => {
    if (!canManageRow(row) || listMutationPending.value || row.status === 'Pending') return;
    return changeSelectionStatus([row], row.status === 'Enable' ? 'disable' : 'enable');
};

const onBatchChangeStatus = (status: 'enable' | 'disable') => {
    if (canOperateSelection.value) return changeSelectionStatus([...selects.value], status);
};

const changeSelectionStatus = async (rows: CronjobRow[], status: 'enable' | 'disable') => {
    const node = currentNode.value;
    const confirmed = await ElMessageBox.confirm(
        i18n.global.t('cronjob.' + status + 'Msg'),
        i18n.global.t('cronjob.changeStatus'),
        {
            confirmButtonText: i18n.global.t('commons.button.confirm'),
            cancelButtonText: i18n.global.t('commons.button.cancel'),
        },
    ).then(
        () => true,
        () => false,
    );
    if (!confirmed) return;
    const currentRows = resolveBatchRows(rows, node);
    const extension = clusterExtension.value;
    if (!currentRows.length || (currentRows.some((item) => item.clusterPlan) && !extension)) {
        showBatchResult(rows.length, rows);
        return;
    }
    const enabled = status === 'enable';
    await runMutationBatch(
        currentRows,
        (item) =>
            item.clusterPlan
                ? extension.setClusterBackupPlanEnabled(item.id, enabled)
                : updateStatus({ id: item.id, status: enabled ? 'Enable' : 'Disable' }, node),
        'commons.msg.operationSuccess',
    );
};

const loadBackups = async (row: CronjobRow) => {
    if (!canViewBackups(row)) return;
    const plan = row.clusterPlan;
    if (plan) {
        backupClusterPlan.value = plan;
        await nextTick();
        if (backupClusterPlan.value === plan) clusterBackupPlanDrawerRef.value?.open();
        return;
    }
    dialogBackupRef.value?.acceptParams({ cronjobID: row.id, cronjob: row.name });
};

const openBackupAccounts = (row: CronjobRow) => {
    backupAccounts.value = row.sourceAccounts || [];
    downloadAccount.value = row.downloadAccount;
    backupAccountsVisible.value = true;
};

const onHandle = async (row: CronjobRow) => {
    const node = currentNode.value;
    const [current] = resolveBatchRows([row], node);
    const extension = clusterExtension.value;
    if (!current || rowHasRunningPlan(current) || (current.clusterPlan && !extension)) return;
    rowMutationPending.value = true;
    try {
        const execute = current.clusterPlan ? extension.runClusterBackupPlan(current.id) : handleOnce(current.id, node);
        await execute.then(() => MsgSuccess(i18n.global.t('commons.msg.operationSuccess'))).catch(() => {});
        if (listActive.value && node === currentNode.value) await search();
    } finally {
        rowMutationPending.value = false;
    }
};

const loadDetail = async (row: CronjobRow) => {
    const extension = clusterExtension.value;
    if (row.clusterPlan && (!canViewClusterPlans.value || !extension)) return;
    reportRow.value = row;
    await nextTick();
    if (reportRow.value !== row) return;
    if (row.clusterPlan) {
        if (extension) await dialogRecordRef.value?.acceptClusterPlan(row.clusterPlan, extension);
        return;
    }
    await dialogRecordRef.value?.acceptParams({ rowData: { ...row } });
};

const onReportClosed = () => {
    reportRow.value = undefined;
    void search();
};

const buttons = [
    {
        label: i18n.global.t('commons.button.handle'),
        show: canManageRow,
        click: onHandle,
        disabled: (row: CronjobRow) => listMutationPending.value || row.status === 'Pending' || rowHasRunningPlan(row),
    },
    {
        label: i18n.global.t('cronjob.record'),
        click: loadDetail,
    },
    {
        label: i18n.global.t('commons.button.edit'),
        show: canManageRow,
        click: (row: CronjobRow) => onOpenDialog(String(row.id), row.clusterPlan ? clusterBackupTaskType : undefined),
        disabled: () => listMutationPending.value,
    },
    {
        label: i18n.global.t('commons.button.delete'),
        show: canManageRow,
        click: onDelete,
        disabled: (row: CronjobRow) => listMutationPending.value || rowHasRunningPlan(row),
    },
];

onMounted(() => {
    search();
});

const closeClusterViews = () => {
    if (reportRow.value?.clusterPlan) reportRow.value = undefined;
    backupClusterPlan.value = undefined;
};

watch([currentNode, canViewClusterPlans], ([node, canView], [previousNode, couldView]) => {
    if (node !== previousNode) {
        reportRow.value = undefined;
        searchGroupID.value = undefined;
        data.value = [];
        closeClusterViews();
    } else if (!canView && couldView) {
        data.value = data.value.filter((row) => !row.clusterPlan);
        closeClusterViews();
    }
    if (listActive.value) void search();
});
onActivated(() => (listActive.value = true));
onDeactivated(() => {
    listActive.value = false;
    ++searchVersion;
    fetching = false;
    loading.value = false;
    reportRow.value = undefined;
    closeClusterViews();
});
onUnmounted(() => {
    listActive.value = false;
    ++searchVersion;
});
</script>
