<template>
    <div v-loading="loading">
        <LayoutContent :title="$t('xpack.alert.list')" v-loading="loading">
            <template #prompt>
                <el-alert type="info" :closable="false" class="!mt-2">
                    <template #title>
                        {{ $t('xpack.alert.agentOfflineAlertHelper') }}
                    </template>
                </el-alert>
            </template>
            <template #leftToolBar>
                <el-button v-permission type="primary" @click="openView('create')">
                    {{ $t('xpack.alert.addTask') }}
                </el-button>
            </template>
            <template #rightToolBar>
                <div class="dropdowns">
                    <el-select filterable clearable v-model="req.type" @change="changeFilter" class="!w-52 dropdown">
                        <template #prefix>{{ $t('commons.table.type') }}</template>
                        <template v-if="isMaster">
                            <el-option
                                v-if="!isEE"
                                value="panelPwdEndTime"
                                :label="$t('xpack.alert.panelPwdEndTime')"
                            />
                            <el-option value="panelLogin" :label="$t('xpack.alert.panelLogin')" />
                            <el-option
                                v-if="isProductPro && !isEE"
                                value="licenseException"
                                :label="$t('xpack.alert.licenseException')"
                            />
                            <el-option
                                v-if="isProductPro"
                                value="nodeException"
                                :label="$t('xpack.alert.nodeException')"
                            />
                            <el-option v-if="!isEE" value="panelUpdate" :label="$t('xpack.alert.panelUpdate')" />
                        </template>
                        <el-option value="appUpdate" :label="$t('xpack.alert.appUpdate')" />
                        <el-option value="sshLogin" :label="$t('xpack.alert.sshLogin')" />
                        <el-option value="ssl" :label="$t('xpack.alert.ssl')" />
                        <el-option value="siteEndTime" :label="$t('xpack.alert.siteEndTime')" />
                        <el-option value="cpu" :label="$t('xpack.alert.cpu')" />
                        <el-option value="memory" :label="$t('xpack.alert.memory')" />
                        <el-option value="disk" :label="$t('xpack.alert.disk')" />
                        <el-option value="load" :label="$t('xpack.alert.load')" />
                        <el-option value="clams" :label="$t('xpack.alert.clams')" />
                        <el-option value="shell" :label="$t('xpack.alert.cronjob', [$t('cronjob.shell')])" />
                        <el-option value="app" :label="$t('xpack.alert.cronjob', [$t('cronjob.app')])" />
                        <el-option value="website" :label="$t('xpack.alert.cronjob', [$t('cronjob.website')])" />
                        <el-option value="database" :label="$t('xpack.alert.cronjob', [$t('cronjob.database')])" />
                        <el-option
                            v-if="showClusterAlerts"
                            :value="clusterBackupTaskType"
                            :label="$t('xpack.alert.cronjob', [$t('cronjob.clusterBackup')])"
                        />
                        <el-option value="directory" :label="$t('xpack.alert.cronjob', [$t('cronjob.directory')])" />
                        <el-option value="log" :label="$t('xpack.alert.cronjob', [$t('cronjob.log')])" />
                        <el-option value="snapshot" :label="$t('xpack.alert.cronjob', [$t('cronjob.snapshot')])" />
                        <el-option value="curl" :label="$t('xpack.alert.cronjob', [$t('cronjob.curl')])" />
                        <el-option
                            value="cutWebsiteLog"
                            :label="$t('xpack.alert.cronjob', [$t('cronjob.cutWebsiteLog')])"
                        />
                        <el-option value="clean" :label="$t('xpack.alert.cronjob', [$t('cronjob.clean')])" />
                        <el-option value="ntp" :label="$t('xpack.alert.cronjob', [$t('cronjob.ntp')])" />
                    </el-select>
                    <el-select clearable filterable v-model="req.status" @change="changeFilter" class="!w-52 dropdown">
                        <template #prefix>{{ $t('commons.table.status') }}</template>
                        <el-option :label="$t('commons.button.enable')" value="Enable"></el-option>
                        <el-option :label="$t('commons.button.disable')" value="Disable"></el-option>
                    </el-select>
                </div>
            </template>
            <template #main>
                <ComplexTable
                    :cache-pagination="false"
                    :pagination-config="paginationConfig"
                    :data="data"
                    :row-key="alertRowKey"
                    :height-diff="380"
                    @sort-change="changeSort"
                    @search="search()"
                >
                    <el-table-column
                        :label="$t('commons.table.title')"
                        prop="title"
                        :formatter="formatTitle"
                        min-width="300px"
                        show-overflow-tooltip
                    ></el-table-column>
                    <el-table-column :label="$t('commons.table.status')" prop="status" width="110px">
                        <template #default="{ row }">
                            <span v-if="isClusterAlert(row) && !row.canManage">
                                {{ $t(row.status === 'Enable' ? 'commons.status.enabled' : 'commons.status.disabled') }}
                            </span>
                            <el-button
                                v-else-if="row.status === 'Enable'"
                                v-permission
                                @click="updateAlertStatus('disable', row)"
                                link
                                icon="VideoPlay"
                                type="success"
                            >
                                {{ $t('commons.status.enabled') }}
                            </el-button>
                            <el-button
                                v-permission
                                v-else
                                icon="VideoPause"
                                link
                                type="danger"
                                @click="updateAlertStatus('enable', row)"
                            >
                                {{ $t('commons.status.disabled') }}
                            </el-button>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('xpack.alert.alertMethod')"
                        prop="method"
                        width="200px"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <span v-if="row.method">{{ formatMethod(row) }}</span>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('xpack.alert.alertRule')"
                        prop="rule"
                        min-width="300px"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            {{ formatRule(row) }}
                        </template>
                    </el-table-column>
                    <el-table-column
                        v-if="isEE"
                        :label="$t('commons.table.creator')"
                        prop="createUser"
                        width="100px"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            {{ row.createUser || '-' }}
                        </template>
                    </el-table-column>
                    <fu-table-operations
                        :ellipsis="2"
                        width="130px"
                        :buttons="buttons"
                        :label="$t('commons.table.operate')"
                        :fixed="isMobile ? false : 'right'"
                        fix
                    />
                </ComplexTable>
            </template>
        </LayoutContent>
        <AddTask @search="search" ref="addTaskRef" />
    </div>
</template>

<script lang="ts" setup>
import { computed, onMounted, reactive, ref, toRef, watch } from 'vue';
import { useSearchState } from '@/utils/search-reset';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { getAlertConfigDisplayName } from '@/views/setting/alert/setting/drawer/secret-field';
import { MsgSuccess } from '@/utils/message';
import i18n from '@/lang';
import { ElMessageBox } from 'element-plus';
import AddTask from '@/views/setting/alert/dash/task/index.vue';
import { Alert } from '@/api/interface/alert';
import { UpdateAlertStatus, SearchAlerts, DeleteAlert, PageAlertConfigs } from '@/api/modules/alert';
import {
    clusterBackupTaskType,
    loadClusterBackupCronjobExtension,
    useClusterBackupCronjob,
} from '@/extensions/cronjob';
import { loadAlertPage } from './pagination';
import {
    cronjobAlertTypes,
    getCronjobAlertMode,
    getCronjobAlertModeLabel,
    getCronjobAlertTitle,
} from '@/utils/cronjob-alert';

const { isMobile, isMaster, isProductPro, isEE, currentNode } = useGlobalStore();
const { available: clusterBackupAvailable } = useClusterBackupCronjob();
const showClusterAlerts = computed(() => isMaster.value && clusterBackupAvailable.value);

type ClusterAlertRow = Alert.ClusterBackupAlert & { status: string; method: string };
type AlertRow = Alert.AlertInfo | ClusterAlertRow;
const isClusterAlert = (row: AlertRow): row is ClusterAlertRow => 'planID' in row;
const alertRowKey = (row: AlertRow) => (isClusterAlert(row) ? `cluster:${row.planID}` : `alert:${row.id}`);

const { t } = i18n.global;
const loading = ref(false);
const addTaskRef = ref();

const req = reactive({
    page: 1,
    pageSize: 10,
    total: 0,
    type: '',
    status: '',
    method: '',
});

const paginationConfig = reactive({
    currentPage: 1,
    pageSize: 20,
    total: 0,
    orderBy: 'created_at',
    order: 'null',
});
useSearchState(
    'setting/alert/dash/index',
    {
        page: toRef(paginationConfig, 'currentPage'),
        pageSize: toRef(paginationConfig, 'pageSize'),
    },
    { onRevisit: () => search() },
);
const data = ref<AlertRow[]>([]);
let requestVersion = 0;

const buttons = [
    {
        label: i18n.global.t('commons.button.edit'),
        permission: true,
        show: (row: AlertRow) => !isClusterAlert(row) || row.canManage,
        click: function (row: AlertRow) {
            if (isClusterAlert(row)) {
                if (row.canManage) addTaskRef.value.acceptClusterPlan(row);
                return;
            }
            openView('edit', row);
        },
    },
    {
        label: i18n.global.t('commons.button.delete'),
        permission: true,
        show: (row: AlertRow) => !isClusterAlert(row) || canDeleteClusterAlert(row),
        click: function (row: AlertRow) {
            onDelete(row);
        },
    },
];

const openView = async (
    title: string,
    rowData: Partial<Alert.AlertInfo> = {
        type: isMaster.value && !isEE.value ? 'panelPwdEndTime' : 'sshLogin',
        cycle: isMaster.value && !isEE.value ? 15 : 30,
        count: isMaster.value && !isEE.value ? 0 : 3,
        sendCount: 3,
        method: '',
        project: isMaster.value && !isEE.value ? '' : 'all',
        status: 'Enable',
        title: '',
    },
) => {
    let params = {
        title,
        rowData: { ...rowData },
    };
    addTaskRef.value.acceptParams(params);
};

const changeSort = ({ prop, order }) => {
    if (order) {
        paginationConfig.orderBy = prop == 'status' ? 'status' : prop;
        paginationConfig.order = order;
    }
    search();
};

const formatTitle = (row: AlertRow) => {
    if (isClusterAlert(row)) return t('xpack.alert.notificationTitle', [t('cronjob.clusterBackup'), row.planName]);
    if (row.type === 'appUpdate') return t('xpack.alert.appUpdate');
    return getCronjobAlertTitle(row, (type, taskName) =>
        t('xpack.alert.notificationTitle', [t('cronjob.' + type), taskName]),
    );
};

const formatRule = (row: AlertRow) => {
    if (isClusterAlert(row)) {
        return t('xpack.alert.notificationRule', [
            t('cronjob.clusterBackup'),
            t(getCronjobAlertModeLabel(row.alertTriggerMode)),
            row.alertCount,
        ]);
    }
    const type = row.type === 'cronJob' ? row.subType : row.type;
    if (cronjobAlertTypes.includes(type)) {
        return t('xpack.alert.notificationRule', [
            t('cronjob.' + type),
            t(getCronjobAlertModeLabel(getCronjobAlertMode(row.advancedParams))),
            row.sendCount,
        ]);
    }
    const ruleTemplates = {
        ssl: () => t('xpack.alert.timeRule', [row.cycle, row.sendCount]),
        siteEndTime: () => t('xpack.alert.timeRule', [row.cycle, row.sendCount]),
        panelPwdEndTime: () => t('xpack.alert.timeRule', [row.cycle, row.sendCount]),
        panelUpdate: () => t('xpack.alert.panelUpdateRule', [row.cycle, row.sendCount]),
        appUpdate: () => t('xpack.alert.appUpdateRule', [row.sendCount]),
        cpu: () => t('xpack.alert.avgRule', [row.cycle, t(`xpack.alert.${row.type}Name`), row.count, row.sendCount]),
        memory: () => t('xpack.alert.avgRule', [row.cycle, t(`xpack.alert.${row.type}Name`), row.count, row.sendCount]),
        load: () => t('xpack.alert.avgRule', [row.cycle, t(`xpack.alert.${row.type}Name`), row.count, row.sendCount]),
        disk: () => {
            return row.project === 'all'
                ? t('xpack.alert.allDiskRule', [row.count, row.cycle === 1 ? 'G' : '%', row.sendCount])
                : t('xpack.alert.diskRule', [row.project, row.count, row.cycle === 1 ? 'G' : '%', row.sendCount]);
        },
        clams: () => t('xpack.alert.clamsRule', [row.sendCount]),
        nodeException: () => t('xpack.alert.nodeExceptionRule', [row.sendCount]),
        licenseException: () => t('xpack.alert.licenseExceptionRule', [row.sendCount]),
        panelLogin: () => t('xpack.alert.panelLoginRule', [row.sendCount]),
        sshLogin: () => t('xpack.alert.sshLoginRule', [row.sendCount]),
    };

    return ruleTemplates[row.type] ? ruleTemplates[row.type]() : '';
};

const configMap = ref<Map<string, Alert.AlertConfigInfo>>(new Map());

const loadConfigMap = async (node: string, version: number) => {
    try {
        const res = await PageAlertConfigs({ page: 1, pageSize: 1000 }, node);
        const map = new Map<string, Alert.AlertConfigInfo>();
        for (const c of res.data?.items || []) {
            map.set(String(c.id), c);
        }
        if (version === requestVersion && node === currentNode.value) configMap.value = map;
    } catch {
        if (version === requestVersion && node === currentNode.value) configMap.value = new Map();
    }
};

const formatMethod = (row: AlertRow) => {
    if (!row.method) return '';

    const resolveMethodLabel = (method: string) => {
        const config = configMap.value.get(method);
        if (config) {
            const typeLabel = i18n.global.t(`xpack.alert.${config.type === 'email' ? 'mail' : config.type}`);
            try {
                const cfg = JSON.parse(config.config || '{}') as Record<string, unknown>;
                const name = getAlertConfigDisplayName(config.type, cfg);
                return name ? `${name}(${typeLabel})` : typeLabel;
            } catch {
                return typeLabel;
            }
        }
        const invalidLabel = /^\d+$/.test(method)
            ? i18n.global.t('xpack.alert.methodInvalid', [`#${method}`])
            : i18n.global.t('xpack.alert.methodInvalid', [method]);
        const oldLabel = i18n.global.t(`xpack.alert.${method}`);
        if (!oldLabel || oldLabel === `xpack.alert.${method}` || oldLabel.includes('.')) {
            return invalidLabel;
        }
        return oldLabel;
    };

    return `「${row.method
        .split(',')
        .filter(Boolean)
        .map((item) => resolveMethodLabel(item.trim()))
        .join('｜')}」`;
};

const search = async () => {
    if (req.status) {
        req.status = req.status.toLowerCase() === 'enable' ? 'Enable' : 'Disable';
    }
    if (!showClusterAlerts.value && req.type === clusterBackupTaskType) req.type = '';
    const version = ++requestVersion;
    const node = currentNode.value;
    loading.value = true;
    const params = {
        page: paginationConfig.currentPage,
        pageSize: paginationConfig.pageSize,
        type: req.type,
        status: req.status,
        method: req.method,
        orderBy: paginationConfig.orderBy,
        order: paginationConfig.order,
    };
    try {
        const clusterOnly = params.type === clusterBackupTaskType;
        const clusterAlerts: ClusterAlertRow[] = [];
        if (showClusterAlerts.value && (!params.type || clusterOnly)) {
            try {
                const extension = await loadClusterBackupCronjobExtension();
                const response = await extension?.listClusterBackupAlerts();
                for (const alert of response?.data.items ?? []) {
                    const status = alert.enabled ? 'Enable' : 'Disable';
                    if (!params.status || status === params.status) {
                        clusterAlerts.push({ ...alert, status, method: alert.alertMethod });
                    }
                }
            } catch (error) {
                if (clusterOnly) throw error;
            }
        }
        const [result] = await Promise.all([
            loadAlertPage<AlertRow>(
                params.page,
                params.pageSize,
                clusterAlerts,
                clusterOnly
                    ? undefined
                    : async (page, pageSize) => (await SearchAlerts({ ...params, page, pageSize }, node)).data,
            ).catch((error) => {
                if (!clusterAlerts.length) throw error;
                return loadAlertPage<AlertRow>(params.page, params.pageSize, clusterAlerts);
            }),
            loadConfigMap(node, version),
        ]);
        if (version !== requestVersion || node !== currentNode.value) return;
        data.value = result.items ?? [];
        paginationConfig.total = result.total;
    } catch (error) {
        if (version === requestVersion && node === currentNode.value) {
            data.value = [];
            paginationConfig.total = 0;
        }
    } finally {
        if (version === requestVersion) loading.value = false;
    }
};

const changeFilter = () => {
    paginationConfig.currentPage = 1;
    void search();
};

const canDeleteClusterAlert = (row: ClusterAlertRow) => row.canDelete ?? row.canManage;

const onDelete = (row: AlertRow) => {
    const node = currentNode.value;
    return ElMessageBox.confirm(i18n.global.t('xpack.alert.deleteMsg'), i18n.global.t('xpack.alert.deleteTitle'), {
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
    }).then(async () => {
        if (node !== currentNode.value) return;
        if (isClusterAlert(row)) {
            const extension = await loadClusterBackupCronjobExtension();
            if (!showClusterAlerts.value || !canDeleteClusterAlert(row) || !extension) return;
            await extension.deleteClusterBackupAlert(row.planID, row.updatedAt);
        } else {
            await DeleteAlert({ id: row.id });
        }
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        await search();
    });
};

const updateAlertStatus = (status: 'enable' | 'disable', row: AlertRow) => {
    ElMessageBox.confirm(i18n.global.t('xpack.alert.' + status + 'Msg'), i18n.global.t('xpack.alert.changeStatus'), {
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
    }).then(async () => {
        if (isClusterAlert(row)) {
            const extension = await loadClusterBackupCronjobExtension();
            if (!showClusterAlerts.value || !row.canManage || !extension) return;
            await extension.updateClusterBackupAlert(row.planID, {
                enabled: status === 'enable',
                updatedAt: row.updatedAt,
            });
        } else {
            await UpdateAlertStatus({ id: row.id, status: status === 'enable' ? 'Enable' : 'Disable' });
        }
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        await search();
    });
};

onMounted(() => {
    search();
});
watch([currentNode, showClusterAlerts], changeFilter);
</script>

<style lang="scss" scoped>
.dropdowns {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    flex: 1 1 auto;
    justify-content: flex-start;
}

.search-fields {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    flex: 1 1 auto;
    margin-top: 10px;
}

.el-tag {
    cursor: default;
}
</style>
