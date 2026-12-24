<template>
    <div>
        <LayoutContent v-loading="loading" :title="$t('logs.operation')">
            <template #search>
                <LogRouter current="OperationLog" />
            </template>
            <template #leftToolBar>
                <el-button v-permission type="primary" plain @click="onClean()">
                    {{ $t('logs.deleteLogs') }}
                </el-button>
            </template>
            <template #rightToolBar>
                <el-select v-model="searchGroup" @change="search()" clearable filterable class="p-w-200">
                    <template #prefix>{{ $t('logs.resource') }}</template>
                    <el-option :label="$t('commons.table.all')" value="" />
                    <el-option :label="$t('logs.detail.dashboard')" value="dashboard" />
                    <el-option :label="$t('logs.detail.apps')" value="apps" />
                    <el-option :label="$t('xpack.customApp.name')" value="custom" />
                    <el-option :label="$t('logs.detail.openresty')" value="openresty" />
                    <el-option :label="$t('logs.detail.websites')" value="websites" />
                    <el-option :label="$t('logs.detail.monitor')" value="monitor" />
                    <el-option :label="$t('logs.detail.runtimes')" value="runtimes" />
                    <el-option :label="$t('logs.detail.ai')" value="ai" />
                    <el-option :label="$t('logs.detail.mcp')" value="mcp" />
                    <el-option :label="$t('aiTools.agents.agent')" value="agents" />
                    <el-option :label="$t('aiTools.model.downloader')" value="model" />
                    <el-option label="vLLM" value="vllm" />
                    <el-option :label="$t('logs.detail.ai_proxy')" value="ai-proxy" />
                    <el-option :label="$t('logs.detail.ai_benchmark')" value="ai-benchmark" />
                    <el-option :label="$t('logs.detail.skills_hub')" value="skills-hub" />
                    <el-option :label="$t('logs.detail.databases')" value="databases" />
                    <el-option :label="$t('xpack.cluster.cluster')" value="cluster" />
                    <el-option :label="$t('logs.detail.containers')" value="containers" />
                    <el-option :label="$t('logs.detail.vms')" value="vms" />
                    <el-option :label="$t('menu.system')" value="hosts" />
                    <el-option :label="$t('logs.detail.files')" value="files" />
                    <el-option :label="$t('logs.detail.cronjobs')" value="cronjobs" />
                    <el-option :label="$t('cronjob.library.library')" value="script" />
                    <el-option :label="$t('logs.detail.toolbox')" value="toolbox" />
                    <el-option :label="$t('logs.detail.process')" value="process" />
                    <el-option label="WAF" value="waf" />
                    <el-option :label="$t('logs.detail.nodes')" value="nodes" />
                    <el-option :label="$t('logs.detail.sync')" value="sync" />
                    <el-option :label="$t('logs.detail.exchange')" value="exchange" />
                    <el-option :label="$t('logs.detail.tampers')" value="tampers" />
                    <el-option :label="$t('logs.detail.xsetting')" value="xsetting" />
                    <el-option :label="$t('logs.detail.licenses')" value="licenses" />
                    <el-option :label="$t('logs.detail.logs')" value="logs" />
                    <el-option :label="$t('logs.detail.settings')" value="settings" />
                    <el-option :label="$t('logs.detail.xapp')" value="xapp" />
                    <el-option :label="$t('logs.detail.ops_report')" value="ops-report" />
                    <el-option :label="$t('logs.detail.alert')" value="alert" />
                    <el-option :label="$t('logs.detail.backups')" value="backups" />
                    <el-option :label="$t('logs.detail.groups')" value="groups" />
                    <el-option :label="$t('logs.detail.users')" value="users" />
                    <el-option :label="$t('logs.detail.roles')" value="roles" />
                    <el-option :label="$t('logs.detail.auth')" value="auth" />
                    <el-option :label="$t('logs.detail.auth_sources')" value="auth-sources" />
                    <el-option :label="$t('logs.detail.commands')" value="commands" />
                </el-select>
                <el-select v-model="searchStatus" @change="search()" clearable filterable class="p-w-200">
                    <template #prefix>{{ $t('commons.table.status') }}</template>
                    <el-option :label="$t('commons.table.all')" value="" />
                    <el-option :label="$t('commons.status.success')" value="Success" />
                    <el-option :label="$t('commons.status.failed')" value="Failed" />
                </el-select>
                <el-select v-if="isAdmin" v-model="searchNode" @change="search()" clearable filterable class="p-w-200">
                    <template #prefix>{{ $t('xpack.node.node') }}</template>
                    <el-option :label="$t('commons.table.all')" value="" />
                    <el-option
                        v-for="(node, index) in nodes"
                        :key="index"
                        :label="loadNodeName(node.name)"
                        :value="node.name"
                    />
                </el-select>
                <TableSearch @search="search()" v-model:searchName="searchName" />
                <TableRefresh @search="search()" />
                <TableSetting title="operation-log-refresh" @search="search()" />
            </template>
            <template #main>
                <ComplexTable
                    :cache-pagination="false"
                    :pagination-config="paginationConfig"
                    :data="data"
                    @search="search"
                    :heightDiff="330"
                >
                    <el-table-column :label="$t('logs.resource')" prop="group" min-width="110" fix>
                        <template #default="{ row }">
                            <span v-if="row.source && row.source.indexOf('-') === -1">
                                {{ $t('logs.detail.' + row.source) }}
                            </span>
                            <span v-else>{{ $t('logs.detail.' + row.source.replace('-', '_')) }}</span>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('commons.table.user')"
                        prop="user"
                        min-width="110"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <el-text v-if="isAPIKeyAccess(row) && row.status === 'Failed'" type="info">
                                {{ $t('logs.unauthenticated') }}
                            </el-text>
                            <span v-else>{{ row.user || '-' }}</span>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('logs.sourceIP')" prop="ip" min-width="150" show-overflow-tooltip>
                        <template #default="{ row }">
                            {{ row.ip || '-' }}
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('commons.table.operate')" min-width="280" prop="detailZH">
                        <template #default="{ row }">
                            <span v-if="row.mcpCredential" class="break-words">
                                {{ $t('logs.mcpCredential.' + row.mcpCredential.action) }}
                                <span v-if="row.mcpCredential.name">[{{ row.mcpCredential.name }}]</span>
                            </span>
                            <span v-else-if="isAPIKeyAccess(row) && row.status === 'Success'" class="break-words">
                                {{
                                    row.apiKeyName
                                        ? $t('logs.apiKeyAccessSuccessNamed', { name: row.apiKeyName })
                                        : $t('logs.apiKeyAccessSuccess')
                                }}
                            </span>
                            <span v-else class="break-words">
                                {{ language === 'zh' || language === 'zh-Hant' ? row.detailZH : row.detailEN }}
                            </span>
                            <el-tooltip
                                v-if="isAPIKeyAccess(row)"
                                :content="$t('logs.apiKeyAccessHelp')"
                                v-bind="TABLE_TOOLTIP_OPTIONS"
                                :trigger="isMobile ? 'click' : ['hover', 'focus']"
                                :popper-style="{ maxWidth: 'min(360px, calc(100vw - 32px))' }"
                            >
                                <el-button
                                    link
                                    type="info"
                                    icon="InfoFilled"
                                    :aria-label="$t('logs.apiKeyAccessHelp')"
                                    @click.stop
                                />
                            </el-tooltip>
                            <span
                                v-else-if="row.authMethod === 'api_key'"
                                class="ms-1 break-words text-xs text-[var(--el-text-color-secondary)]"
                            >
                                {{
                                    row.apiKeyName
                                        ? $t('logs.viaAPIKeyNamed', { name: row.apiKeyName })
                                        : $t('logs.viaAPIKey')
                                }}
                            </span>
                        </template>
                    </el-table-column>
                    <el-table-column
                        v-if="isXpackOrEE"
                        :label="$t('xpack.node.node')"
                        prop="node"
                        min-width="90"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <span>{{ loadNodeName(row.node) || '-' }}</span>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('commons.table.status')" prop="status">
                        <template #default="{ row }">
                            <Status
                                :status="row.status"
                                :msg="row.mcpCredential && row.status === 'Success' ? '' : row.message"
                            />
                        </template>
                    </el-table-column>
                    <el-table-column
                        prop="createdAt"
                        :label="$t('commons.table.date')"
                        :formatter="dateFormat"
                        min-width="180"
                        show-overflow-tooltip
                    />
                </ComplexTable>
            </template>
        </LayoutContent>

        <ConfirmDialog ref="confirmDialogRef" @confirm="onSubmitClean"></ConfirmDialog>
    </div>
</template>

<script setup lang="ts">
import { TABLE_TOOLTIP_OPTIONS } from '@/components/table/shared';
import { useSearchState } from '@/utils/search-reset';
import ConfirmDialog from '@/components/confirm-dialog/index.vue';
import LogRouter from '@/views/log/router/index.vue';
import { dateFormat } from '@/utils/date';
import type { Log } from '@/api/interface/log';
import { cleanLogs, getOperationLogs } from '@/api/modules/log';
import { toRef, onMounted, reactive, ref } from 'vue';
import i18n from '@/lang';
import { MsgSuccess } from '@/utils/message';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { listNodes } from '@/utils/node';
import { apiKeyManagementDetail, isAPIKeyAccess } from './api-key';
import { parseMCPCredential } from './mcp';

const loading = ref();
const data = ref<(Log.OperationLog & { mcpCredential?: ReturnType<typeof parseMCPCredential> })[]>([]);
const confirmDialogRef = ref();
const paginationConfig = reactive({
    currentPage: 1,
    pageSize: 20,
    total: 0,
});
const searchName = ref<string>('');
useSearchState(
    'log/operation/index',
    { search: searchName, page: toRef(paginationConfig, 'currentPage'), pageSize: toRef(paginationConfig, 'pageSize') },
    { onRevisit: () => search() },
);
const searchGroup = ref<string>('');
const searchStatus = ref<string>('');
const searchNode = ref<string>('');
const nodes = ref();

const { globalStore, currentNode, isAdmin, isXpackOrEE, isMobile, language } = useGlobalStore();

const search = async () => {
    let params = {
        operation: searchName.value,
        page: paginationConfig.currentPage,
        pageSize: paginationConfig.pageSize,
        status: searchStatus.value,
        source: searchGroup.value,
        node: searchNode.value,
    };
    loading.value = true;
    await getOperationLogs(params)
        .then((res) => {
            loading.value = false;
            data.value = (res.data.items || []).map((item) => ({
                ...item,
                apiKeyName: item.apiKeyName?.trim(),
                mcpCredential: parseMCPCredential(item),
                detailZH: apiKeyManagementDetail(item.source, item.detailZH) ?? loadDetail(item.detailZH),
                detailEN: apiKeyManagementDetail(item.source, item.detailEN) ?? loadDetail(item.detailEN),
            }));
            paginationConfig.total = res.data.total;
        })
        .catch(() => {
            loading.value = false;
        });
};

const loadNodeName = (node: string) => {
    if (node === 'local') {
        return globalStore.getMasterAlias();
    }
    return node;
};

const onClean = async () => {
    let params = {
        header: i18n.global.t('logs.deleteLogs'),
        operationInfo: i18n.global.t('commons.msg.delete'),
        submitInputInfo: i18n.global.t('logs.deleteLogs'),
    };
    confirmDialogRef.value!.acceptParams(params);
};

const loadDetail = (log: string) => {
    return log.replace(/\[([^\]]+)\]/g, (matched, token: string) => {
        const transKey = resolveReplacementKey(token);
        if (!transKey) {
            return matched;
        }
        return '[' + i18n.global.t(transKey) + ']';
    });
};

const loadNodes = async () => {
    await listNodes('all')
        .then((res) => {
            nodes.value = res || [];
        })
        .catch(() => {
            nodes.value = [];
        });
};

const normalizedReplacements: Record<string, string> = {
    enable: 'commons.button.enable',
    disable: 'commons.button.disable',
    start: 'commons.button.start',
    stop: 'commons.button.stop',
    restart: 'commons.button.restart',
    reload: 'commons.operate.reload',
    sync: 'commons.button.sync',
    update: 'commons.button.update',
    upgrade: 'commons.button.upgrade',
    open: 'commons.button.open',
    close: 'commons.button.close',
    up: 'commons.button.up',
    down: 'commons.button.down',
    login: 'commons.button.login',
    delete: 'commons.button.delete',
    create: 'commons.button.create',
    add: 'commons.button.add',
    edit: 'commons.button.edit',
    save: 'commons.button.save',
    clean: 'commons.button.clean',
    clear: 'commons.button.clean',
    get: 'commons.button.get',
    install: 'commons.button.install',
    uninstall: 'commons.button.uninstall',
    backup: 'commons.button.backup',
    recover: 'commons.button.recover',
    upload: 'commons.button.upload',
    download: 'commons.button.download',
    bind: 'commons.button.bind',
    unbind: 'commons.button.unbind',
    verify: 'commons.button.verify',
    rebuild: 'commons.operate.rebuild',
    remove: 'commons.msg.remove',
    kill: 'container.kill',
    pause: 'container.pause',
    unpause: 'container.unpause',
    allow: 'firewall.allow',
    deny: 'firewall.deny',
    accept: 'firewall.accept',
    drop: 'firewall.drop',
    reject: 'firewall.stop',
    running: 'commons.status.running',
    stopped: 'commons.status.stopped',
    success: 'commons.status.success',
    failed: 'commons.status.failed',
    created: 'commons.status.created',
    restarting: 'commons.status.restarting',
    paused: 'commons.status.paused',
    exited: 'commons.status.exited',
    dead: 'commons.status.dead',
    light: 'setting.light',
    dark: 'setting.dark',
    darkgold: 'setting.darkGold',
    auto: 'setting.auto',
    cn: 'setting.cn',
    intl: 'setting.intl',
    status: 'commons.table.status',
    all: 'commons.table.all',
    operate: 'commons.table.operate',
    true: 'commons.true',
    false: 'commons.false',
};

const exactReplacements: Record<string, string> = {
    disableBanPing: 'firewall.disableBanPing',
    enableBanPing: 'firewall.enableBanPing',
    UserName: 'commons.login.username',
    PanelName: 'setting.title',
    Language: 'setting.language',
    Theme: 'setting.theme',
    MenuTabs: 'setting.menuTabs',
    MenuAccordion: 'setting.menuAccordion',
    SessionTimeout: 'setting.sessionTimeout',
    SecurityEntrance: 'setting.entrance',
    ExpirationDays: 'setting.expirationTime',
    OpsReportExportFormat: 'xpack.opsReport.page.defaultFormat',
    OpsReportSchedule: 'xpack.opsReport.page.generationRule',
    OpsReportSavePath: 'xpack.opsReport.page.savePath',
    OpsReportThreshold: 'xpack.opsReport.page.threshold',
    OpsReportAutoExport: 'xpack.opsReport.page.autoExport',
    ComplexityVerification: 'setting.complexity',
    MFAStatus: 'setting.mfa',
    GPUMonitorStatus: 'monitor.enableMonitor',
    GPUMonitorStoreDays: 'monitor.storeDays',
    GPUMonitorInterval: 'monitor.interval',
    VLLMMonitorStatus: 'monitor.enableMonitor',
    VLLMMonitorStoreDays: 'monitor.storeDays',
    VLLMMonitorInterval: 'monitor.interval',
    MonitorInterval: 'monitor.interval',
    MonitorStatus: 'monitor.enableMonitor',
    MonitorStoreDays: 'monitor.storeDays',
    ApiInterfaceStatus: 'setting.apiInterface',
    ComponentSize: 'setting.componentSize',
    Region: 'setting.region',
    SystemIP: 'setting.systemIP',
    ProxyType: 'setting.proxyType',
    ProxyUrl: 'setting.proxyUrl',
    ProxyPort: 'setting.proxyPort',
    ProxyPasswdKeep: 'setting.proxyPasswdKeep',
    ProxyDocker: 'setting.proxyDocker',
    SyncToNode: 'setting.syncToNode',
    IPWhiteList: 'setting.ipWhiteList',
    ApiKeyValidityTime: 'setting.apiKeyValidityTime',
    DeveloperMode: 'setting.developerMode',
};

const resolveReplacementKey = (token: string): string | undefined => {
    if (exactReplacements[token]) {
        return exactReplacements[token];
    }
    return normalizedReplacements[token.toLowerCase()];
};

const onSubmitClean = async () => {
    await cleanLogs({ logType: 'operation' });
    search();
    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
};

onMounted(() => {
    if (isAdmin.value && isXpackOrEE.value) {
        loadNodes();
    }
    searchNode.value = isAdmin.value ? '' : currentNode.value;
    search();
});
</script>

<style scoped lang="scss">
.tag-button {
    &.no-active {
        background: none;
        border: none;
    }
}
</style>
