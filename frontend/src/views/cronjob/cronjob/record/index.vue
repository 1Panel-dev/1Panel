<template>
    <div v-if="source" v-loading="loading">
        <div class="app-status card-interval">
            <el-card>
                <div class="flex w-full flex-col gap-4 md:flex-row">
                    <div class="flex flex-wrap gap-4 ml-3">
                        <el-popover
                            v-if="source.task.name.length >= 15"
                            placement="top-start"
                            :trigger="hasFinePointer ? 'hover' : 'click'"
                            width="250"
                            :content="taskLabel"
                        >
                            <template #reference>
                                <el-tag style="float: left" effect="dark" type="success">
                                    {{ taskTypeLabel }} - {{ source.task.name.substring(0, 12) }}...
                                </el-tag>
                            </template>
                        </el-popover>
                        <el-tag v-else class="float-left" effect="dark" type="success">
                            {{ taskLabel }}
                        </el-tag>

                        <Status class="mt-0.5" :status="taskStatus" />
                    </div>
                    <div v-if="!clusterSource || canManageReport" class="mt-0.5">
                        <el-button type="primary" :disabled="!canRun" :loading="submitting" link @click="onHandle">
                            {{ $t('commons.button.handle') }}
                        </el-button>
                        <template v-if="nextTaskStatus">
                            <el-divider direction="vertical" />
                            <el-button
                                type="primary"
                                :disabled="!canUseReportActions"
                                :loading="changingStatus"
                                link
                                @click="onChangeStatus"
                            >
                                {{
                                    $t(nextTaskStatus === 'enable' ? 'commons.button.enable' : 'commons.button.disable')
                                }}
                            </el-button>
                        </template>
                        <el-divider direction="vertical" />
                        <el-button type="primary" :disabled="!canClean" :loading="delLoading" link @click="onClean">
                            {{ $t('commons.button.clean') }}
                        </el-button>
                    </div>
                </div>
            </el-card>
        </div>

        <LayoutContent>
            <template #title>
                <div class="flex flex-wrap items-center justify-between gap-4">
                    <el-page-header :content="$t('cronjob.record')" @back="close" />
                    <ReportFilters
                        v-model:time-range="timeRangeLoad"
                        v-model:status="searchInfo.status"
                        :additional-statuses="additionalStatuses"
                        :refresh-disabled="fetching || actionsBusy"
                        @change="onFiltersChange"
                        @refresh="refresh"
                    />
                </div>
            </template>
            <template #main>
                <el-alert
                    v-if="loadFailed"
                    class="mb-4"
                    :title="$t('commons.msg.operationFailed')"
                    type="error"
                    :closable="false"
                    show-icon
                >
                    <el-button type="primary" link :disabled="fetching || actionsBusy" @click="refresh">
                        {{ $t('commons.button.retry') }}
                    </el-button>
                </el-alert>
                <div class="mainClass">
                    <el-row v-if="currentRecord" :gutter="20" class="mainRowClass row-box">
                        <el-col :span="7">
                            <el-card class="el-card">
                                <div class="infinite-list" style="overflow: auto">
                                    <ComplexTable
                                        style="cursor: pointer"
                                        :data="visibleRecords"
                                        :show-header="false"
                                        @row-click="forDetail"
                                    >
                                        <el-table-column min-width="230px">
                                            <template #default="{ row }">
                                                <button
                                                    type="button"
                                                    class="record-row flow-root w-full text-left"
                                                    :aria-current="row.id === currentRecord.id ? 'true' : undefined"
                                                    @click.stop="forDetail(row)"
                                                >
                                                    <span v-if="row.id === currentRecord.id" class="select-sign"></span>
                                                    <component
                                                        :is="runStatusComponent"
                                                        class="mr-2 mt-1 ml-1 float-left w-20"
                                                        :status="row.status"
                                                    />
                                                    <span class="mt-0.5 block">
                                                        {{ row.startTime || row.scheduledTime }}
                                                    </span>
                                                </button>
                                            </template>
                                        </el-table-column>
                                        <el-table-column v-if="ordinarySource?.task.type === 'shell'" min-width="30px">
                                            <template #default="{ row }">
                                                <el-tooltip :content="$t('cronjob.stop')">
                                                    <el-button
                                                        v-if="row.status === 'Waiting'"
                                                        class="float-right"
                                                        link
                                                        type="primary"
                                                        @click.stop="onStop(row.id)"
                                                        icon="SwitchButton"
                                                    />
                                                </el-tooltip>
                                            </template>
                                        </el-table-column>
                                    </ComplexTable>
                                </div>
                                <div class="page-item">
                                    <el-pagination
                                        :page-size="searchInfo.pageSize"
                                        :current-page="searchInfo.page"
                                        @current-change="handleCurrentChange"
                                        @size-change="handleSizeChange"
                                        :pager-count="5"
                                        :page-sizes="[5, 10, 20, 50, 100, 200, 500, 1000]"
                                        small
                                        layout="total, sizes, prev, pager, next"
                                        :total="searchInfo.recordTotal"
                                    />
                                </div>
                            </el-card>
                        </el-col>
                        <el-col :span="17">
                            <el-card class="el-card">
                                <el-form label-position="top">
                                    <el-row type="flex">
                                        <el-form-item class="descriptionWide">
                                            <template #label>
                                                <span class="status-label">{{ $t('commons.search.timeStart') }}</span>
                                            </template>
                                            <span class="status-count">{{ currentRecord.startTime || '-' }}</span>
                                        </el-form-item>
                                        <el-form-item class="description">
                                            <template #label>
                                                <span class="status-label">{{ $t('commons.table.interval') }}</span>
                                            </template>
                                            <el-button v-if="intervalPending" link :loading="true" />
                                            <span v-else class="status-count">
                                                {{ formatInterval(currentRecord.interval) }}
                                            </span>
                                        </el-form-item>
                                        <el-form-item class="description">
                                            <template #label>
                                                <span class="status-label">{{ $t('commons.table.status') }}</span>
                                            </template>
                                            <component :is="runStatusComponent" :status="currentRecord.status" />
                                            <el-tooltip
                                                v-if="recordMessage && recordMessageType"
                                                :content="recordMessage"
                                                :trigger="['hover', 'focus', 'click']"
                                            >
                                                <el-button
                                                    class="mt-0.5"
                                                    :aria-label="$t('commons.table.message')"
                                                    :type="recordMessageType"
                                                    icon="Warning"
                                                    link
                                                />
                                            </el-tooltip>
                                        </el-form-item>
                                        <el-form-item
                                            v-if="ordinarySource && currentRecord.skippedCount"
                                            class="description"
                                        >
                                            <template #label>
                                                <span class="status-label">{{ $t('cronjob.skippedCount') }}</span>
                                            </template>
                                            <span class="status-count">{{ currentRecord.skippedCount }}</span>
                                        </el-form-item>
                                    </el-row>
                                    <p v-if="recordMessage && !recordMessageType" class="mb-3 break-words">
                                        {{ recordMessage }}
                                    </p>
                                    <el-row v-if="showLog">
                                        <LogFile
                                            selectable
                                            :defaultButton="true"
                                            class="w-full"
                                            :key="currentRecord.taskID"
                                            @stop-reading="refresh"
                                            :heightDiff="420"
                                            :config="{
                                                type: 'task',
                                                colorMode: 'task',
                                                taskID: currentRecord.taskID,
                                                tail: true,
                                                operateNode: clusterSource ? 'local' : undefined,
                                            }"
                                        />
                                    </el-row>
                                </el-form>
                            </el-card>
                        </el-col>
                    </el-row>
                </div>
                <div v-if="loaded && !loading && !currentRecord && !loadFailed" class="app-warn">
                    <div>
                        <span>{{ $t('cronjob.noRecord') }}</span>
                        <div>
                            <img src="@/assets/images/no_app.svg" />
                        </div>
                    </div>
                </div>
            </template>
        </LayoutContent>

        <DialogPro v-model="open" :title="$t('commons.button.clean')" size="small">
            <el-form ref="deleteForm" label-position="left" v-loading="delLoading">
                <el-form-item>
                    <el-checkbox v-model="cleanData" :label="$t('cronjob.cleanData')" />
                    <el-checkbox v-if="cleanData" v-model="cleanRemoteData" :label="$t('cronjob.cleanRemoteData')" />
                    <span class="input-help">
                        {{ $t('cronjob.cleanDataHelper') }}
                    </span>
                </el-form-item>
            </el-form>
            <template #footer>
                <span class="dialog-footer">
                    <el-button @click="open = false" :disabled="delLoading">
                        {{ $t('commons.button.cancel') }}
                    </el-button>
                    <el-button type="primary" :loading="delLoading" :disabled="!canClean" @click="cleanRecord">
                        {{ $t('commons.button.confirm') }}
                    </el-button>
                </span>
            </template>
        </DialogPro>
    </div>
</template>

<script lang="ts" setup>
import { panelCacheKey, writePanelCache, readCachedPageSize } from '@/utils/panel-cache';
import { computed, onBeforeUnmount, reactive, ref, shallowRef, watch } from 'vue';
import { useDocumentVisibility, useIntervalFn, useMediaQuery } from '@vueuse/core';
import type { Cronjob } from '@/api/interface/cronjob';
import { searchRecords, handleOnce, updateStatus, cleanRecords, stopCronjob } from '@/api/modules/cronjob';
import LogFile from '@/components/log/file/index.vue';
import Status from '@/components/status/index.vue';
import i18n from '@/lang';
import { ElMessageBox } from 'element-plus';
import { MsgSuccess } from '@/utils/message';
import { hasManagePermissionAccess } from '@/utils/permission';
import {
    clusterBackupTaskType,
    type ClusterBackupCronjobExtension,
    type ClusterBackupPlan,
} from '@/extensions/cronjob';
import { hasBackup, runningRecordStatuses } from '../helper';
import ReportFilters from './report-filters.vue';

type OrdinaryTask = Pick<Cronjob.CronjobInfo, 'id' | 'name' | 'type' | 'status'>;

type ReportSource =
    | { kind: 'ordinary'; task: OrdinaryTask }
    | {
          kind: 'cluster';
          task: ClusterBackupPlan;
          extension: ClusterBackupCronjobExtension;
      };

type ReportRecord = Pick<Cronjob.Record, 'id' | 'status'> & {
    startTime?: string;
    scheduledTime?: string;
    taskID?: string;
    message?: string;
    interval?: number;
    skippedCount?: number;
};

const props = defineProps<{ canManageCluster?: boolean }>();
const emit = defineEmits<{ close: [] }>();
const source = shallowRef<ReportSource>();
const ordinarySource = computed(() => (source.value?.kind === 'ordinary' ? source.value : undefined));
const clusterSource = computed(() => (source.value?.kind === 'cluster' ? source.value : undefined));
const taskStatus = ref('');
const taskTypeLabel = computed(() => {
    const type = ordinarySource.value?.task.type || clusterBackupTaskType;
    return i18n.global.t(type === 'clean' ? 'setting.diskClean' : 'cronjob.' + type);
});
const taskLabel = computed(() => taskTypeLabel.value + ' - ' + source.value?.task.name);
const runStatusComponent = computed(() => clusterSource.value?.extension.ClusterBackupRunStatus ?? Status);
const additionalStatuses = computed(() =>
    clusterSource.value
        ? [
              { value: 'Running', label: i18n.global.t('commons.status.running') },
              {
                  value: 'Warning',
                  label: i18n.global.t('xpack.cluster.planUploadWarning'),
              },
          ]
        : undefined,
);
const hasFinePointer = useMediaQuery('(hover: hover) and (pointer: fine)');
const loading = ref(false);
const loaded = ref(false);
const loadFailed = ref(false);
const fetching = ref(false);
const submitting = ref(false);
const changingStatus = ref(false);
const delLoading = ref(false);
const actionsBusy = computed(() => submitting.value || changingStatus.value || delLoading.value);
const hasActiveRun = ref(false);
let requestVersion = 0;

const records = ref<ReportRecord[]>([]);
const selectedRecordID = ref<number>();
const visibleRecords = computed(() => {
    if (!clusterSource.value) return records.value;
    const start = (searchInfo.page - 1) * searchInfo.pageSize;
    return records.value.slice(start, start + searchInfo.pageSize);
});
const currentRecord = computed(
    () => visibleRecords.value.find(({ id }) => id === selectedRecordID.value) ?? visibleRecords.value[0],
);
const recordMessage = computed(() => currentRecord.value?.message?.trim());
const recordMessageType = computed(() => {
    const status = currentRecord.value?.status;
    if (status === 'Warning') return 'warning';
    if (status === 'Failed' || status === 'Unexecuted') return 'danger';
    return undefined;
});
const intervalPending = computed(() => {
    const item = currentRecord.value;
    if (!item) return false;
    return clusterSource.value
        ? item.interval == null && runningRecordStatuses.includes(item.status)
        : !item.interval && item.status === 'Waiting';
});
const showLog = computed(() => {
    const item = currentRecord.value;
    return !!item?.taskID && (!clusterSource.value || !['Waiting', 'Unexecuted'].includes(item.status));
});
const canManageReport = computed(() =>
    clusterSource.value
        ? props.canManageCluster === true
        : hasManagePermissionAccess('cronjob_view', { nodeAdmin: true }),
);
const canUseReportActions = computed(() => canManageReport.value && !actionsBusy.value);
const clusterRecordsReady = computed(() => loaded.value && !loadFailed.value && !fetching.value);
const nextTaskStatus = computed(() => {
    if (taskStatus.value === 'Enable') return 'disable';
    if (taskStatus.value === 'Disable') return 'enable';
    return undefined;
});
const canRun = computed(
    () =>
        canUseReportActions.value &&
        taskStatus.value !== 'Pending' &&
        (!clusterSource.value || (clusterRecordsReady.value && !hasActiveRun.value)),
);
const canClean = computed(
    () =>
        canUseReportActions.value &&
        (clusterSource.value
            ? clusterRecordsReady.value && records.value.some(({ status }) => !runningRecordStatuses.includes(status))
            : records.value.length > 0),
);

const open = ref(false);
const cleanData = ref(false);
const cleanRemoteData = ref(false);

const timeRangeLoad = ref<[Date, Date] | null>(null);
const searchInfo = reactive({
    cacheSizeKey: 'cronjob-record-page-size',
    page: 1,
    pageSize: 10,
    recordTotal: 0,
    status: '',
});

const formatInterval = (interval?: number) => {
    if (interval === 0 && clusterSource.value) return '0ms';
    if (!interval || interval < 0) return '-';

    const totalMilliseconds = Math.floor(interval);
    const hours = Math.floor(totalMilliseconds / 3600000);
    const minutes = Math.floor((totalMilliseconds % 3600000) / 60000);
    const seconds = Math.floor((totalMilliseconds % 60000) / 1000);
    const milliseconds = totalMilliseconds % 1000;
    return [
        hours ? `${hours}h` : '',
        minutes ? `${minutes}min` : '',
        seconds ? `${seconds}s` : '',
        milliseconds ? `${milliseconds}ms` : '',
    ]
        .filter(Boolean)
        .join(' ');
};

const search = async (background = false) => {
    const currentSource = source.value;
    if (!currentSource || (background && fetching.value)) return;
    const version = ++requestVersion;
    const now = new Date();
    const [startTime, endTime] = timeRangeLoad.value ?? [new Date(new Date(now).setHours(0, 0, 0, 0)), now];
    const { page, pageSize, status } = searchInfo;
    fetching.value = true;
    loading.value = !background;
    try {
        if (currentSource.kind === 'ordinary') {
            const { data } = await searchRecords({
                page,
                pageSize,
                cronjobID: currentSource.task.id,
                startTime,
                endTime,
                status,
            });
            if (version !== requestVersion) return;
            records.value = data.items ?? [];
            searchInfo.recordTotal = data.total;
        } else {
            const { extension, task } = currentSource;
            const { data } = await extension.listClusterBackupRuns(task.id, {
                startTime: startTime.toISOString(),
                endTime: endTime.toISOString(),
                status: status || undefined,
            });
            if (version !== requestVersion) return;
            const items = data.items ?? [];
            hasActiveRun.value =
                data.active === true || items.some((run) => runningRecordStatuses.includes(run.status));
            records.value = items
                .filter((run) => {
                    const scheduledAt = Date.parse(run.scheduledAt);
                    return (
                        scheduledAt >= startTime.getTime() &&
                        scheduledAt <= endTime.getTime() &&
                        (!status || run.status === status)
                    );
                })
                .map((run) => ({
                    ...run,
                    startTime: run.startedAt ? extension.planTime(run.startedAt) : undefined,
                    scheduledTime: extension.planTime(run.scheduledAt),
                }));
            searchInfo.recordTotal = records.value.length;
            searchInfo.page = Math.min(
                searchInfo.page,
                Math.max(1, Math.ceil(searchInfo.recordTotal / searchInfo.pageSize)),
            );
        }
        loaded.value = true;
        loadFailed.value = false;
    } catch {
        if (version === requestVersion) loadFailed.value = true;
    } finally {
        if (version === requestVersion) {
            fetching.value = false;
            loading.value = false;
        }
    }
};

const onFiltersChange = () => {
    searchInfo.page = 1;
    selectedRecordID.value = undefined;
    records.value = [];
    void search();
};

const refresh = () => {
    if (!fetching.value && !actionsBusy.value) void search(true);
};

const handleSizeChange = (value: number) => {
    searchInfo.pageSize = value;
    searchInfo.page = 1;
    selectedRecordID.value = undefined;
    writePanelCache('pagination', panelCacheKey(`size:${searchInfo.cacheSizeKey}`), value);
    if (ordinarySource.value) void search();
};

const handleCurrentChange = (value: number) => {
    searchInfo.page = value;
    selectedRecordID.value = undefined;
    if (ordinarySource.value) void search();
};

const forDetail = (row: ReportRecord) => {
    selectedRecordID.value = row.id;
};

const onHandle = async () => {
    const currentSource = source.value;
    if (!currentSource || !canRun.value) return;
    submitting.value = true;
    try {
        const execute =
            currentSource.kind === 'cluster'
                ? currentSource.extension.runClusterBackupPlan(currentSource.task.id)
                : handleOnce(currentSource.task.id);
        await execute.then(
            () => MsgSuccess(i18n.global.t('commons.msg.operationSuccess')),
            (error) => {
                if (currentSource.kind === 'cluster') throw error;
            },
        );
        if (source.value !== currentSource) return;
        selectedRecordID.value = undefined;
        searchInfo.page = 1;
        await search();
    } finally {
        if (source.value === currentSource) submitting.value = false;
    }
};

const onChangeStatus = async () => {
    const currentSource = source.value;
    const status = nextTaskStatus.value;
    if (!currentSource || !status || !canUseReportActions.value) return;
    const confirmed = await confirmReportAction(`cronjob.${status}Msg`, 'cronjob.changeStatus');
    if (!confirmed || source.value !== currentSource || status !== nextTaskStatus.value || !canUseReportActions.value) {
        return;
    }
    const enabled = status === 'enable';
    const itemStatus = enabled ? 'Enable' : 'Disable';
    changingStatus.value = true;
    try {
        if (currentSource.kind === 'cluster') {
            await currentSource.extension.setClusterBackupPlanEnabled(currentSource.task.id, enabled);
        } else {
            await updateStatus({ id: currentSource.task.id, status: itemStatus });
        }
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        if (source.value === currentSource) taskStatus.value = itemStatus;
    } finally {
        if (source.value === currentSource) changingStatus.value = false;
    }
};

const confirmReportAction = (messageKey: string, titleKey: string, type?: 'warning') =>
    ElMessageBox.confirm(i18n.global.t(messageKey), i18n.global.t(titleKey), {
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
        type,
    }).then(
        () => true,
        () => false,
    );

const onClean = async () => {
    const currentSource = source.value;
    if (!currentSource || !canClean.value) return;
    if (currentSource.kind === 'ordinary' && hasBackup(currentSource.task.type)) {
        open.value = true;
        return;
    }
    const messageKey = currentSource.kind === 'cluster' ? 'cronjob.cleanClusterBackupRuns' : 'commons.msg.clean';
    const confirmed = await confirmReportAction(messageKey, 'commons.button.clean', 'warning');
    if (confirmed && source.value === currentSource) await cleanRecord();
};

const onStop = async (id: number) => {
    const currentSource = ordinarySource.value;
    if (!currentSource) return;
    await ElMessageBox.confirm(i18n.global.t('cronjob.stopHelper'), i18n.global.t('cronjob.stop'), {
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
        type: 'warning',
    }).then(async () => {
        if (ordinarySource.value !== currentSource) return;
        await stopCronjob(id);
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    });
};

const cleanRecord = async () => {
    const currentSource = source.value;
    if (!currentSource || !canClean.value) return;
    delLoading.value = true;
    try {
        if (currentSource.kind === 'cluster') {
            await currentSource.extension.cleanClusterBackupRuns(currentSource.task.id);
        } else {
            await cleanRecords(currentSource.task.id, cleanData.value, cleanRemoteData.value);
        }
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        if (source.value !== currentSource) return;
        open.value = false;
        onFiltersChange();
    } finally {
        if (source.value === currentSource) delLoading.value = false;
    }
};

const visibility = useDocumentVisibility();
const { pause, resume } = useIntervalFn(refresh, 5000, { immediate: false });
watch([source, hasActiveRun, visibility, loadFailed], ([currentSource, active, pageVisibility, failed]) => {
    if (currentSource?.kind === 'cluster' && pageVisibility === 'visible' && active && !failed) {
        resume();
    } else {
        pause();
    }
});

const startReport = (nextSource: ReportSource) => {
    source.value = nextSource;
    taskStatus.value =
        nextSource.kind === 'ordinary' ? nextSource.task.status : nextSource.task.enabled ? 'Enable' : 'Disable';
    loaded.value = false;
    loadFailed.value = false;
    hasActiveRun.value = false;
    submitting.value = false;
    changingStatus.value = false;
    records.value = [];
    selectedRecordID.value = undefined;
    open.value = false;
    delLoading.value = false;
    cleanData.value = false;
    cleanRemoteData.value = false;
    searchInfo.page = 1;
    searchInfo.pageSize = readCachedPageSize(searchInfo.cacheSizeKey) || 10;
    searchInfo.recordTotal = 0;
    searchInfo.status = '';
    const start = new Date();
    start.setDate(start.getDate() - 7);
    start.setHours(0, 0, 0, 0);
    const end = new Date();
    end.setHours(23, 59, 59, 999);
    timeRangeLoad.value = [start, end];
    void search();
};

const acceptParams = ({ rowData }: { rowData: OrdinaryTask }) => startReport({ kind: 'ordinary', task: rowData });

const acceptClusterPlan = (plan: ClusterBackupPlan, extension: ClusterBackupCronjobExtension) =>
    startReport({ kind: 'cluster', task: plan, extension });

const resetSource = () => {
    requestVersion++;
    pause();
    source.value = undefined;
};

const close = () => {
    if (!source.value) return;
    resetSource();
    emit('close');
};

onBeforeUnmount(resetSource);

defineExpose({ acceptParams, acceptClusterPlan, close });
</script>

<style lang="scss" scoped>
.record-row {
    padding: 0;
    border: 0;
    background: transparent;
    color: inherit;
    font: inherit;
    cursor: pointer;
}

.infinite-list {
    height: calc(100vh - 320px);
    height: calc(100dvh - 320px);
    .select-sign {
        &::before {
            float: left;
            margin-left: -3px;
            position: relative;
            width: 3px;
            height: 24px;
            content: '';
            background: $primary-color;
            border-radius: 20px;
        }
    }
    .el-tag {
        margin-left: 20px;
        margin-right: 20px;
    }
}

.descriptionWide {
    width: 40%;
}
.description {
    width: 30%;
}
.page-item {
    margin-top: 10px;
    font-size: 12px;
    float: right;
}

@media only screen and (max-width: 1400px) {
    .mainClass {
        overflow: auto;
    }
    .mainRowClass {
        min-width: 1200px;
    }
}

@media only screen and (max-width: 1024px) {
    .mainClass {
        overflow: visible;
    }

    .mainRowClass {
        min-width: 0;
        flex-direction: column;

        > .el-col {
            flex: 0 0 100%;
            width: 100%;
            max-width: 100%;
        }
    }
}

@media only screen and (max-width: 767px) {
    .infinite-list {
        height: 320px;
        height: clamp(220px, 38dvh, 360px);
    }

    .descriptionWide,
    .description {
        width: 100%;
        min-width: 0;
    }

    .page-item {
        float: none;
        max-width: 100%;
        overflow-x: auto;
    }
}
</style>
