<template>
    <DialogPro v-model="visible" :title="$t('commons.button.import')" size="large" @closed="resetFile">
        <div>
            <el-alert :closable="false" show-icon type="info" :title="$t('cronjob.importHelper')" />
            <el-alert
                v-if="data.some((row) => row.kind === 'cluster')"
                :closable="false"
                show-icon
                type="info"
                class="mt-2"
                :title="$t(canImportCluster ? 'cronjob.clusterBackupImportHelper' : 'commons.res.forbidden')"
            />
            <el-alert
                v-for="warning in importWarnings"
                :key="warning"
                :title="warning"
                type="warning"
                :closable="false"
                class="mt-2"
            />
            <el-upload
                action="#"
                :auto-upload="false"
                ref="uploadRef"
                class="float-left mt-2"
                :show-file-list="false"
                :limit="1"
                :disabled="submitting"
                accept=".json"
                :on-change="fileOnChange"
                :on-exceed="handleExceed"
                v-model:file-list="uploaderFiles"
            >
                <el-button class="float-left" type="primary">{{ $t('commons.button.upload') }}</el-button>
            </el-upload>

            <el-button :disabled="loading || !selects.length" :loading="submitting" @click="onImport" class="ml-2 mt-2">
                {{ $t('commons.button.import') }}
            </el-button>

            <el-card class="mt-2 w-full" v-loading="loading || submitting">
                <ComplexTable
                    :pagination-config="paginationConfig"
                    :cache-pagination="false"
                    row-key="key"
                    @search="search"
                    v-model:selects="selects"
                    :data="pageData"
                    :height="440"
                >
                    <el-table-column type="selection" :selectable="canSelectRow" fix />
                    <el-table-column
                        :label="$t('cronjob.taskName')"
                        :min-width="120"
                        prop="job.name"
                        show-overflow-tooltip
                    />
                    <el-table-column
                        :label="$t('commons.table.type')"
                        :min-width="120"
                        prop="type"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <el-tag>{{ taskTypeLabel(row) }}</el-tag>
                            <div v-if="row.kind === 'cluster'" class="input-help truncate" :title="row.job.clusterName">
                                {{ row.job.clusterName }}
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('cronjob.cronSpec')" show-overflow-tooltip :min-width="120">
                        <template #default="{ row }">
                            <div v-for="(item, index) of row.job.spec.split('&&')" :key="index">
                                <div v-if="row.expand || (!row.expand && index < 3)">
                                    <span>
                                        {{ scheduleLabel(row, item) }}
                                    </span>
                                </div>
                            </div>
                            <div v-if="!row.expand && row.job.spec.split('&&').length > 3">
                                <el-button type="primary" link @click="row.expand = true">
                                    {{ $t('commons.button.expand') }}...
                                </el-button>
                            </div>
                            <div v-if="row.expand && row.job.spec.split('&&').length > 3">
                                <el-button type="primary" link @click="row.expand = false">
                                    {{ $t('commons.button.collapse') }}
                                </el-button>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('cronjob.retainCopies')" :min-width="120" prop="job.retainCopies" />
                </ComplexTable>
            </el-card>
        </div>
        <template #footer>
            <span class="dialog-footer">
                <el-button @click="visible = false">
                    {{ $t('commons.button.cancel') }}
                </el-button>
            </span>
        </template>
    </DialogPro>
</template>

<script lang="ts" setup>
import { reactive, ref, shallowRef, watch } from 'vue';
import { genFileId, type UploadFile, type UploadFiles, type UploadProps, type UploadRawFile } from 'element-plus';
import { MsgError, MsgSuccess } from '@/utils/message';
import i18n from '@/lang';
import { importCronjob } from '@/api/modules/cronjob';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { clusterBackupTaskType, loadClusterBackupCronjobExtension } from '@/extensions/cronjob';
import { transSpecToObj, transSpecToStr } from '../helper';
import { parseCronjobTransfer, type CronjobImportRow } from './transfer';

const props = defineProps<{ canImportOrdinary: boolean; canImportCluster: boolean }>();
const emit = defineEmits<{ search: [] }>();
const { currentNode } = useGlobalStore();
const extension = shallowRef<Awaited<ReturnType<typeof loadClusterBackupCronjobExtension>>>(null);
const visible = ref(false);
const loading = ref(false);
const submitting = ref(false);
const importWarnings = ref<string[]>([]);
const selects = ref<CronjobImportRow[]>([]);
const data = ref<CronjobImportRow[]>([]);
const pageData = ref<CronjobImportRow[]>([]);
const uploadRef = ref();
const uploaderFiles = ref<UploadFiles>([]);
let fileVersion = 0;
const paginationConfig = reactive({ currentPage: 1, pageSize: 10, total: 0 });

const resetFile = () => {
    fileVersion++;
    loading.value = false;
    data.value = [];
    selects.value = [];
    pageData.value = [];
    importWarnings.value = [];
    uploaderFiles.value = [];
    paginationConfig.currentPage = 1;
    paginationConfig.total = 0;
};

const acceptParams = () => {
    if (submitting.value) return;
    resetFile();
    visible.value = true;
};

watch(currentNode, () => {
    visible.value = false;
    resetFile();
});

const search = () => {
    const start = (paginationConfig.currentPage - 1) * paginationConfig.pageSize;
    pageData.value = data.value.slice(start, start + paginationConfig.pageSize);
};

const canSelectRow = (row: CronjobImportRow) =>
    row.kind === 'cluster' ? props.canImportCluster : props.canImportOrdinary;

const taskTypeLabel = (row: CronjobImportRow) => {
    const type = row.kind === 'cluster' ? clusterBackupTaskType : row.job.type;
    return i18n.global.t(type === 'clean' ? 'setting.diskClean' : `cronjob.${type}`);
};

const scheduleLabel = (row: CronjobImportRow, expression: string) => {
    if (row.kind === 'cluster') return extension.value?.formatSchedule(expression) ?? expression;
    return row.job.specCustom || !transSpecToObj(expression) ? expression : transSpecToStr(expression);
};

const fileOnChange = async (uploadFile: UploadFile, uploadFiles: UploadFiles) => {
    if (submitting.value || !uploadFile.raw) return;
    resetFile();
    const version = fileVersion;
    uploaderFiles.value = uploadFiles;
    loading.value = true;
    try {
        const rows = parseCronjobTransfer(JSON.parse(await uploadFile.raw.text()));
        if (version !== fileVersion || !visible.value) return;
        data.value = rows;
        paginationConfig.total = rows.length;
        search();
        if (props.canImportCluster && rows.some((row) => row.kind === 'cluster')) {
            extension.value ??= await loadClusterBackupCronjobExtension().catch(() => null);
        }
    } catch {
        if (version === fileVersion && visible.value) MsgError(i18n.global.t('commons.msg.errImportFormat'));
    } finally {
        if (version === fileVersion) loading.value = false;
    }
};

const handleExceed: UploadProps['onExceed'] = (files) => {
    uploadRef.value.clearFiles();
    const file = files[0] as UploadRawFile;
    file.uid = genFileId();
    uploadRef.value.handleStart(file);
};

const onImport = async () => {
    if (submitting.value || loading.value) return;
    const selected = selects.value.filter(canSelectRow);
    if (!selected.length) return;
    const ordinary = selected.filter((row) => row.kind === 'ordinary');
    const cluster = selected.filter((row) => row.kind === 'cluster');
    const clusterAPI = extension.value;
    if (cluster.length && !clusterAPI) {
        MsgError(i18n.global.t('commons.msg.notSupportOperation'));
        return;
    }
    const node = currentNode.value;
    const version = fileVersion;
    importWarnings.value = [];
    submitting.value = true;
    try {
        const batches: {
            rows: CronjobImportRow[];
            request: Promise<{ data?: { imported?: number; warnings?: string[] } }>;
        }[] = [];
        if (ordinary.length) {
            batches.push({
                rows: ordinary,
                request: importCronjob(
                    ordinary.map(({ job }) => job),
                    node,
                ),
            });
        }
        if (cluster.length) {
            batches.push({
                rows: cluster,
                request: clusterAPI.importClusterBackupPlans(cluster.map(({ job }) => job)),
            });
        }
        const results = await Promise.allSettled(batches.map(({ request }) => request));
        const completed = new Set<string>();
        const warnings: string[] = [];
        const failures: string[] = [];
        let imported = false;
        results.forEach((result, index) => {
            const rows = batches[index].rows;
            if (result.status === 'fulfilled') {
                imported ||= result.value.data?.imported !== 0;
                warnings.push(...(result.value.data?.warnings ?? []));
                rows.forEach(({ key }) => completed.add(key));
            } else {
                failures.push(...rows.map(({ job }) => job.name));
            }
        });
        if (currentNode.value === node && imported) emit('search');
        if (!visible.value || version !== fileVersion) return;
        if (imported) MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        if (completed.size) {
            data.value = data.value.filter(({ key }) => !completed.has(key));
            paginationConfig.total = data.value.length;
            paginationConfig.currentPage = 1;
            selects.value = [];
            search();
        }
        if (completed.size && failures.length) {
            warnings.push(i18n.global.t('cronjob.batchPartialFailure', [failures.join(', ')]));
        }
        importWarnings.value = [...new Set(warnings)];
        if (completed.size && !failures.length && !warnings.length && !data.value.length) visible.value = false;
    } finally {
        submitting.value = false;
    }
};

defineExpose({ acceptParams });
</script>
