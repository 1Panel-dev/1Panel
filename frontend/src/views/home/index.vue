<template>
    <div :key="$route.fullPath" id="dashboard">
        <RouterButton
            show-expires-at
            :buttons="[
                {
                    label: i18n.global.t('menu.home'),
                    path: '/',
                },
            ]"
        />

        <el-alert
            v-if="!isSafety && showEntranceWarn"
            class="card-interval dashboard-entrance-alert"
            type="warning"
            @close="hideEntrance"
        >
            <template #title>
                <span class="flx-align-center dashboard-entrance-alert-title">
                    <span>{{ $t('home.entranceHelper') }}</span>
                    <el-link
                        class="dashboard-entrance-alert-link"
                        icon="Position"
                        v-if="isAdmin"
                        @click="jumpToPath(router, '/settings/safe')"
                        type="primary"
                    >
                        {{ $t('firewall.quickJump') }}
                    </el-link>
                </span>
            </template>
        </el-alert>

        <el-row :gutter="7" class="card-interval">
            <el-col :xs="24" :sm="24" :md="16" :lg="16" :xl="16">
                <CardWithHeader :header="$t('menu.home')" height="166px">
                    <template #header-r>
                        <el-button
                            class="h-button-setting"
                            :disabled="!isAdminOrNodeAdmin"
                            @click="quickJumpRef.acceptParams()"
                            link
                            icon="Setting"
                        />
                    </template>
                    <template #body>
                        <div class="h-overview">
                            <el-row>
                                <el-col class="overview-item" v-for="item in baseInfo.quickJump" :key="item.name">
                                    <span>{{ $t(item.title, 2) }}</span>
                                    <div class="count">
                                        <QuickDirectories
                                            v-if="item.name === 'File'"
                                            :count="item.detail"
                                            :disabled="!checkPermission('File')"
                                            @change="updateQuickDirectoryCount"
                                        />
                                        <el-button
                                            link
                                            :disabled="!checkPermission(item.name)"
                                            type="primary"
                                            @click="quickJump(item)"
                                            v-else
                                        >
                                            {{ item.detail }}
                                        </el-button>
                                    </div>
                                </el-col>
                            </el-row>
                        </div>
                    </template>
                </CardWithHeader>
                <CardWithHeader :header="$t('commons.table.status')" class="card-interval">
                    <template #header-r>
                        <el-radio-group v-if="hasGPU" v-model="statusView">
                            <el-radio-button value="system">{{ $t('menu.system') }}</el-radio-button>
                            <el-radio-button value="gpu">GPU</el-radio-button>
                        </el-radio-group>
                    </template>
                    <template #body>
                        <SystemStatus
                            ref="statusRef"
                            :view="statusView"
                            :style="{ marginBottom: statusView === 'gpu' ? '0' : '33px' }"
                        />
                    </template>
                </CardWithHeader>
                <CardWithHeader
                    :header="$t('menu.monitor')"
                    class="card-interval chart-card"
                    @mouseenter="refreshOptionsOnHover"
                >
                    <template #header-r>
                        <el-radio-group
                            style="float: right; margin-left: 5px"
                            v-model="chartOption"
                            @change="changeOption"
                        >
                            <el-radio-button value="network">{{ $t('home.network') }}</el-radio-button>
                            <el-radio-button value="io">{{ $t('home.io') }}</el-radio-button>
                            <el-radio-button v-if="hasVllm" value="vllm">
                                {{ $t('aiTools.vllmMonitor.tokenThroughput') }}
                            </el-radio-button>
                        </el-radio-group>
                        <el-select
                            v-if="chartOption === 'network'"
                            :model-value="activeNetwork"
                            @change="(value) => (searchInfo.netOption = value)"
                            @visible-change="(visible) => visible && onLoadNetworkOptions()"
                            class="p-w-200 float-right"
                        >
                            <template #prefix>{{ $t('home.networkCard') }}</template>
                            <el-option
                                v-for="item in netOptions"
                                :key="item"
                                :label="item == 'all' ? $t('commons.table.all') : item"
                                :value="item"
                            />
                        </el-select>
                        <el-select
                            v-if="chartOption === 'io'"
                            v-model="searchInfo.ioOption"
                            @change="onLoadBaseInfo(false, 'io')"
                            class="p-w-200 float-right"
                        >
                            <template #prefix>{{ $t('home.disk') }}</template>
                            <el-option
                                v-for="item in ioOptions"
                                :key="item"
                                :label="item == 'all' ? $t('commons.table.all') : item"
                                :value="item"
                            />
                        </el-select>
                        <el-select
                            v-if="chartOption === 'vllm'"
                            v-model="vllmID"
                            class="p-w-200 float-right"
                            :placeholder="$t('aiTools.model.deployments')"
                            @visible-change="(visible) => visible && loadVllmOptions()"
                        >
                            <el-option
                                v-for="item in vllmOptions"
                                :key="item.id"
                                :label="
                                    (item.alias || item.name) +
                                    (item.servedModelName ? ' · ' + item.servedModelName : '')
                                "
                                :value="item.id"
                                :disabled="item.source !== 'external' && item.status !== 'Running'"
                            >
                                <span>
                                    {{ item.alias || item.name
                                    }}{{ item.servedModelName ? ' · ' + item.servedModelName : '' }}
                                </span>
                                <Status class="ml-2" :status="item.status" />
                            </el-option>
                        </el-select>
                    </template>
                    <template #body>
                        <div class="monitor-chart-content">
                            <div class="monitor-tags" :style="monitorTagsStyle" v-if="chartOption === 'network'">
                                <el-tag>
                                    {{ $t('monitor.up') }}: {{ computeSizeFromKBs(currentChartInfo.netBytesSent) }}
                                </el-tag>
                                <el-tag>
                                    {{ $t('monitor.down') }}: {{ computeSizeFromKBs(currentChartInfo.netBytesRecv) }}
                                </el-tag>
                                <el-tag>{{ $t('home.totalSend') }}: {{ computeSize(currentInfo.netBytesSent) }}</el-tag>
                                <el-tag>{{ $t('home.totalRecv') }}: {{ computeSize(currentInfo.netBytesRecv) }}</el-tag>
                            </div>
                            <div class="monitor-tags" :style="monitorTagsStyle" v-if="chartOption === 'io'">
                                <el-tag>{{ $t('monitor.read') }}: {{ currentChartInfo.ioReadBytes }} MB</el-tag>
                                <el-tag>{{ $t('monitor.write') }}: {{ currentChartInfo.ioWriteBytes }} MB</el-tag>
                                <el-tag>
                                    {{ $t('home.rwPerSecond') }}: {{ currentChartInfo.ioCount }}
                                    {{ $t('commons.units.time') }}/s
                                </el-tag>
                                <el-tag>{{ $t('home.ioDelay') }}: {{ currentChartInfo.ioTime }} ms</el-tag>
                            </div>

                            <div v-if="chartOption === 'io'" class="mobile-monitor-chart">
                                <v-charts
                                    height="383px"
                                    id="ioChart"
                                    type="line"
                                    :option="chartsOption['ioChart']"
                                    :dataZoom="true"
                                />
                            </div>
                            <div v-if="chartOption === 'network'" class="mobile-monitor-chart">
                                <v-charts
                                    height="383px"
                                    id="networkChart"
                                    type="line"
                                    :option="chartsOption['networkChart']"
                                    :dataZoom="true"
                                />
                            </div>
                            <template v-if="chartOption === 'vllm'">
                                <div class="monitor-tags" :style="monitorTagsStyle">
                                    <el-tag>
                                        {{ $t('aiTools.vllmMonitor.promptThroughput') }}:
                                        {{ formatVllmMetric(vllmCurrent?.promptThroughput) }} tokens/s
                                    </el-tag>
                                    <el-tag>
                                        {{ $t('aiTools.vllmMonitor.generationThroughput') }}:
                                        {{ formatVllmMetric(vllmCurrent?.generationThroughput) }} tokens/s
                                    </el-tag>
                                    <el-tag>
                                        {{ $t('aiTools.vllmMonitor.processing') }}:
                                        {{ formatVllmMetric(vllmCurrent?.running) }}
                                    </el-tag>
                                    <el-tag>
                                        {{ $t('aiTools.vllmMonitor.queued') }}:
                                        {{ formatVllmMetric(vllmCurrent?.waiting) }}
                                    </el-tag>
                                </div>
                                <div class="mobile-monitor-chart">
                                    <v-charts
                                        height="383px"
                                        id="vllmChart"
                                        type="line"
                                        :option="vllmChartOption"
                                        :dataZoom="true"
                                    />
                                </div>
                                <div class="vllm-monitor-footer">
                                    <span>{{ vllmMonitorMessage }}</span>
                                    <el-button
                                        v-if="selectedVllm"
                                        link
                                        type="primary"
                                        @click="vllmMonitorRef?.acceptParams(selectedVllm)"
                                    >
                                        {{ $t('commons.button.view') }}
                                    </el-button>
                                </div>
                                <VllmMonitor v-if="selectedVllm" ref="vllmMonitorRef" />
                            </template>
                        </div>
                    </template>
                </CardWithHeader>
            </el-col>
            <el-col :xs="24" :sm="24" :md="8" :lg="8" :xl="8" class="dashboard-right">
                <el-carousel
                    class="my-carousel"
                    :class="{ 'no-indicator': carouselItemCount <= 1 }"
                    :key="simpleNodes.length + carouselItemCount"
                    height="368px"
                    indicator-position=""
                    arrow="never"
                    :autoplay="!showMemoCarousel || !memoEditing"
                >
                    <el-carousel-item key="systemInfo">
                        <CardWithHeader :header="$t('home.systemInfo')">
                            <template #header-r>
                                <el-popover
                                    popper-class="dashboard-carousel-popover"
                                    placement="bottom"
                                    :title="$t('home.carouselSetting')"
                                    width="220"
                                    trigger="click"
                                >
                                    <div class="dashboard-carousel-setting">
                                        <div class="setting-item mt-2">
                                            <span>{{ $t('home.systemInfo') }}</span>
                                            <div class="mr-4">-</div>
                                        </div>
                                        <div class="setting-item mt-2">
                                            <span>{{ $t('home.memo') }}</span>
                                            <el-switch
                                                v-model="memoCarouselSetting"
                                                active-value="Enable"
                                                inactive-value="Disable"
                                                @change="
                                                    (val) => updateDashboardCarouselSetting('DashboardMemoVisible', val)
                                                "
                                            />
                                        </div>
                                        <div class="setting-item">
                                            <span>{{ $t('setting.panel') }}</span>
                                            <el-switch
                                                v-model="simpleNodeCarouselSetting"
                                                active-value="Enable"
                                                inactive-value="Disable"
                                                @change="
                                                    (val) =>
                                                        updateDashboardCarouselSetting(
                                                            'DashboardSimpleNodeVisible',
                                                            val,
                                                        )
                                                "
                                            />
                                        </div>
                                    </div>
                                    <template #reference>
                                        <el-button
                                            class="h-button-setting"
                                            :disabled="!isAdminOrNodeAdmin"
                                            link
                                            icon="Setting"
                                        />
                                    </template>
                                </el-popover>
                                <el-tooltip :content="$t('commons.button.refresh')" placement="top">
                                    <el-button class="h-button-setting" @click="refreshDashboard" link icon="Refresh" />
                                </el-tooltip>
                                <el-tooltip :content="$t('home.tooltipSensitiveInfo')" placement="top">
                                    <el-button
                                        class="h-button-setting"
                                        @click="toggleSensitiveInfo"
                                        link
                                        :icon="showSensitiveInfo ? 'View' : 'Hide'"
                                    />
                                </el-tooltip>
                                <el-tooltip :content="$t('commons.button.copy')" placement="top">
                                    <el-button class="h-button-setting" @click="handleCopy" link icon="CopyDocument" />
                                </el-tooltip>
                            </template>
                            <template #body>
                                <el-scrollbar>
                                    <el-descriptions :column="1" class="ml-5 -mt-2 h-systemInfo" border>
                                        <el-descriptions-item
                                            class-name="system-content"
                                            label-class-name="system-label"
                                        >
                                            <template #label>
                                                <span class="system-label">{{ $t('home.hostname') }}</span>
                                            </template>
                                            {{ displaySensitiveInfo(baseInfo.hostname) }}
                                        </el-descriptions-item>
                                        <el-descriptions-item
                                            class-name="system-content"
                                            label-class-name="system-label"
                                        >
                                            <template #label>
                                                <span class="system-label">{{ $t('home.platformVersion') }}</span>
                                            </template>
                                            {{
                                                baseInfo.prettyDistro
                                                    ? baseInfo.prettyDistro
                                                    : baseInfo.platformVersion
                                                      ? baseInfo.platform + '-' + baseInfo.platformVersion
                                                      : baseInfo.platform
                                            }}
                                        </el-descriptions-item>
                                        <el-descriptions-item
                                            class-name="system-content"
                                            label-class-name="system-label"
                                        >
                                            <template #label>
                                                <span class="system-label">{{ $t('home.kernelVersion') }}</span>
                                            </template>
                                            {{ baseInfo.kernelVersion }}
                                        </el-descriptions-item>
                                        <el-descriptions-item
                                            class-name="system-content"
                                            label-class-name="system-label"
                                        >
                                            <template #label>
                                                <span class="system-label">{{ $t('home.kernelArch') }}</span>
                                            </template>
                                            {{ baseInfo.kernelArch }}
                                        </el-descriptions-item>
                                        <el-descriptions-item
                                            class-name="system-content"
                                            label-class-name="system-label"
                                        >
                                            <template #label>
                                                <span class="system-label">{{ $t('home.ip') }}</span>
                                            </template>
                                            {{ displaySensitiveInfo(baseInfo.ipV4Addr) }}
                                        </el-descriptions-item>
                                        <el-descriptions-item
                                            v-if="baseInfo.httpProxy && baseInfo.httpProxy !== 'noProxy'"
                                            class-name="system-content"
                                            label-class-name="system-label"
                                        >
                                            <template #label>
                                                <span class="system-label">{{ $t('home.proxy') }}</span>
                                                {{ baseInfo.httpProxy }}
                                            </template>
                                        </el-descriptions-item>
                                        <el-descriptions-item
                                            class-name="system-content"
                                            label-class-name="system-label"
                                        >
                                            <template #label>
                                                <span class="system-label">{{ $t('home.uptime') }}</span>
                                            </template>
                                            {{ currentInfo.timeSinceUptime }}
                                        </el-descriptions-item>
                                        <el-descriptions-item
                                            class-name="system-content"
                                            label-class-name="system-label"
                                        >
                                            <template #label>
                                                <span class="system-label">{{ $t('home.runningTime') }}</span>
                                            </template>
                                            {{ formatUptime(currentInfo.runningTime) }}
                                        </el-descriptions-item>
                                    </el-descriptions>
                                </el-scrollbar>
                            </template>
                        </CardWithHeader>
                    </el-carousel-item>
                    <el-carousel-item key="memoInfo" v-if="showMemoCarousel">
                        <CardWithHeader :header="$t('home.memo')" class="memo-card">
                            <template #header-r>
                                <el-tooltip v-if="!memoEditing" :content="$t('commons.button.edit')" placement="top">
                                    <el-button
                                        class="h-button-setting"
                                        :disabled="!isAdminOrNodeAdmin"
                                        @click="startMemoEdit"
                                        link
                                        icon="Edit"
                                    />
                                </el-tooltip>
                                <el-tooltip v-if="memoEditing" :content="$t('commons.button.save')" placement="top">
                                    <el-button
                                        class="h-button-setting"
                                        @click="saveMemo"
                                        link
                                        icon="Check"
                                        :loading="memoSaving"
                                    />
                                </el-tooltip>
                                <el-tooltip v-if="memoEditing" :content="$t('commons.button.cancel')" placement="top">
                                    <el-button class="h-button-setting" @click="cancelMemoEdit" link icon="Close" />
                                </el-tooltip>
                            </template>
                            <template #body>
                                <el-scrollbar height="286px">
                                    <div class="memo-container ml-5 mr-5">
                                        <el-input
                                            v-if="memoEditing"
                                            v-model="memoEditContent"
                                            type="textarea"
                                            :rows="10"
                                            :maxlength="500"
                                            :placeholder="$t('home.memoPlaceholder')"
                                            show-word-limit
                                        />
                                        <div v-else class="memo-content">
                                            <MarkDownEditor v-if="memoContent" :content="memoContent" />
                                            <div v-else class="memo-empty">
                                                <span class="memo-placeholder">
                                                    {{ $t('home.memoPlaceholder') }}
                                                </span>
                                            </div>
                                        </div>
                                    </div>
                                </el-scrollbar>
                            </template>
                        </CardWithHeader>
                    </el-carousel-item>
                    <el-carousel-item key="simpleNode" v-if="showSimpleNode()">
                        <CardWithHeader :header="$t('setting.panel')">
                            <template #header-r>
                                <el-tooltip :content="$t('xpack.node.panelItem')" placement="top">
                                    <el-button
                                        class="h-button-setting"
                                        @click="routerToNameWithQuery('SimpleNode', { uncached: 'true' })"
                                        link
                                        icon="Setting"
                                    />
                                </el-tooltip>
                            </template>
                            <template #body>
                                <el-scrollbar height="286px">
                                    <div class="simple-node cursor-pointer" v-for="row in simpleNodes" :key="row.id">
                                        <el-row :gutter="5">
                                            <el-col :span="21">
                                                <div class="name">
                                                    {{ row.name }}
                                                    <Status :status="row.status" :msg="row.message" />
                                                </div>
                                                <div class="detail">
                                                    {{ loadSource(row) }}
                                                </div>
                                            </el-col>

                                            <el-col :span="1">
                                                <el-button
                                                    @click="jumpPanel(row)"
                                                    size="small"
                                                    :disabled="row.status !== 'Healthy'"
                                                    class="visit"
                                                    round
                                                    plain
                                                    type="primary"
                                                >
                                                    {{ $t('commons.button.visit') }}
                                                </el-button>
                                            </el-col>
                                        </el-row>
                                        <div class="h-app-divider" />
                                    </div>
                                </el-scrollbar>
                            </template>
                        </CardWithHeader>
                    </el-carousel-item>
                </el-carousel>

                <AppLauncher ref="appRef" class="dashboard-app" />
            </el-col>
        </el-row>

        <QuickJump @search="onLoadBaseInfo(false, 'all')" ref="quickJumpRef" />
    </div>
</template>

<script lang="ts" setup>
import { onMounted, onBeforeUnmount, ref, reactive, computed, nextTick, watch, defineAsyncComponent } from 'vue';
import SystemStatus from '@/views/home/status/index.vue';
import AppLauncher from '@/views/home/app/index.vue';
import VCharts from '@/components/v-charts/index.vue';
import QuickJump from '@/views/home/quick/index.vue';
import QuickDirectories from '@/views/home/quick/directories.vue';
import CardWithHeader from '@/components/card-with-header/index.vue';
import MarkDownEditor from '@/components/mkdown-editor/index.vue';
import i18n from '@/lang';
import { Dashboard } from '@/api/interface/dashboard';
import { dateFormatForSecond, formatUptime } from '@/utils/date';
import { computeSize, computeSizeFromKBs } from '@/utils/size';
import { jumpToPath } from '@/utils/router';
import { copyText } from '@/utils/clipboard';
import { useRouter } from 'vue-router';
import { loadBaseInfo, loadCurrentInfo } from '@/api/modules/dashboard';
import { getIOOptions, getNetworkOptions } from '@/api/modules/host';
import {
    getSettingBaseInfo,
    getAgentSettingInfo,
    listAllSimpleNodes,
    getMemo,
    updateMemo,
    updateSetting,
} from '@/api/modules/setting';
import { routerToNameWithQuery, routerToPath } from '@/utils/router';
import {
    clearDashboardCache,
    clearDashboardCacheByPrefix,
    getDashboardCache,
    setDashboardCache,
} from '@/utils/dashboardCache';
import { MsgSuccess } from '@/utils/message';
import { useCan } from '@/composables/useMenuManagePermission';
import { readPages } from '@/utils/pagination';
import { loadExtensionComponent } from '@/extensions/optional';
import type { ReqPage, ResPage, ResultData } from '@/api/interface';
const router = useRouter();
import { useGlobalStore } from '@/composables/useGlobalStore';
const {
    showEntranceWarn,
    defaultNetwork,
    defaultIO,
    isAdmin,
    isOnRestart,
    globalStore,
    isAdminOrNodeAdmin,
    isXpackOrEE,
    isProductPro,
    isEnterprise,
    currentNode,
} = useGlobalStore();

interface VllmDeployment {
    id: number;
    alias: string;
    source?: 'local' | 'external';
    name: string;
    servedModelName: string;
    status: string;
}
interface VllmSnapshot {
    appInstallID: number;
    isExternal: boolean;
    vllmID: number;
    createdAt: string;
    status: string;
    intervalSeconds: number;
    promptThroughput: number | null;
    generationThroughput: number | null;
    running: number | null;
    waiting: number | null;
    metrics?: Record<string, Record<string, number>>;
}
const vllmModules = import.meta.glob<{
    pageVllm: (req: ReqPage & { info: string }) => Promise<ResultData<ResPage<VllmDeployment>>>;
    loadVllmCurrent: (id: number, signal: AbortSignal) => Promise<ResultData<VllmSnapshot>>;
}>('@/xpack/api/modules/vllm.ts', { eager: true });
const vllmMetricsModules = import.meta.glob<{
    calculateCurrentMetrics: (snapshot: VllmSnapshot, previous?: VllmSnapshot) => VllmSnapshot;
}>('@/xpack/views/vllm/monitor/current.ts', { eager: true });
const vllmAPI = Object.values(vllmModules)[0];
const vllmMetrics = Object.values(vllmMetricsModules)[0];
const VllmMonitor = defineAsyncComponent(() => loadExtensionComponent('/vllm/monitor/index.vue'));
const vllmMonitorRef = ref();
const canViewVllm = useCan('ai_model_view');
const vllmOptions = ref<VllmDeployment[]>([]);
const vllmID = ref<number>();
const vllmCurrent = ref<VllmSnapshot>();
const vllmLoadFailed = ref(false);
const vllmPoints = ref<Array<{ time: string; prompt: number | null; generation: number | null }>>([]);
let vllmTimer: ReturnType<typeof setTimeout>;
let vllmController: AbortController;
let vllmOptionsVersion = 0;
const hasVllm = computed(() => isProductPro.value && canViewVllm.value && vllmOptions.value.length > 0);
const selectedVllm = computed(() => vllmOptions.value.find((item) => item.id === vllmID.value));
const formatVllmMetric = (value?: number | null) =>
    value == null || !Number.isFinite(value) ? '--' : Number(value.toFixed(2)).toString();
const vllmMonitorMessage = computed(() => {
    if (!selectedVllm.value) return i18n.global.t('aiTools.model.readinessNotRunning');
    if (vllmLoadFailed.value) return i18n.global.t('aiTools.vllmMonitor.loadFailed');
    if (vllmCurrent.value?.status === 'unavailable') return i18n.global.t('aiTools.vllmMonitor.unavailable');
    if (vllmCurrent.value?.status === 'no_data') return i18n.global.t('aiTools.vllmMonitor.noMetrics');
    if (!vllmCurrent.value?.intervalSeconds) return i18n.global.t('commons.table.statusWaiting');
    return `${i18n.global.t('aiTools.vllmMonitor.sampleWindow')}: ${formatVllmMetric(vllmCurrent.value.intervalSeconds)} s`;
});
const vllmChartOption = computed(() => ({
    xData: loadMonitorChartTime(vllmPoints.value.map((point) => point.time)),
    yData: [
        {
            name: i18n.global.t('aiTools.vllmMonitor.promptThroughput'),
            data: loadMonitorChartData(vllmPoints.value.map((point) => point.prompt)),
        },
        {
            name: i18n.global.t('aiTools.vllmMonitor.generationThroughput'),
            data: loadMonitorChartData(vllmPoints.value.map((point) => point.generation)),
        },
    ],
    grid: monitorChartGrid,
    legend: monitorChartLegend,
    formatStr: 'tokens/s',
    yAxis: [
        {
            type: 'value',
            name: '( tokens/s )',
            min: 0,
            max: ({ max }: { max: number }) => (max > 0 ? undefined : 1),
        },
    ],
    tooltip: {
        trigger: 'axis',
        valueFormatter: (value: number | null) => `${formatVllmMetric(value)} tokens/s`,
    },
}));

const loadVllmOptions = async () => {
    if (!isProductPro.value || !canViewVllm.value || !vllmAPI || !vllmMetrics) return;
    const version = ++vllmOptionsVersion;
    const node = currentNode.value;
    try {
        const items = await readPages((page) => {
            if (version !== vllmOptionsVersion || node !== currentNode.value) throw new Error('node changed');
            return vllmAPI.pageVllm({ ...page, info: '' });
        });
        if (version !== vllmOptionsVersion || node !== currentNode.value) return;
        vllmOptions.value = items;
        if (
            !items.some((item) => item.id === vllmID.value && (item.source === 'external' || item.status === 'Running'))
        ) {
            vllmID.value = items.find((item) => item.source === 'external' || item.status === 'Running')?.id;
        }
        if (!items.length && chartOption.value === 'vllm') chartOption.value = 'network';
    } catch {
        if (version === vllmOptionsVersion) vllmLoadFailed.value = true;
    }
};

const stopVllmMonitor = (resetData = true) => {
    clearTimeout(vllmTimer);
    vllmController?.abort();
    if (resetData) {
        vllmCurrent.value = undefined;
        vllmPoints.value = [];
        vllmLoadFailed.value = false;
    }
};

const refreshVllmMonitor = async () => {
    const controller = new AbortController();
    vllmController = controller;
    try {
        const { data } = await vllmAPI.loadVllmCurrent(vllmID.value, controller.signal);
        if (controller.signal.aborted) return;
        const wasUnavailable = vllmCurrent.value?.status === 'unavailable';
        vllmCurrent.value = vllmMetrics.calculateCurrentMetrics(data, vllmCurrent.value);
        vllmLoadFailed.value = false;
        vllmPoints.value.push({
            time: dateFormatForSecond(new Date(data.createdAt)),
            prompt: vllmCurrent.value.promptThroughput,
            generation: vllmCurrent.value.generationThroughput,
        });
        if (data.status === 'unavailable' && !wasUnavailable) void loadVllmOptions();
    } catch {
        if (controller.signal.aborted) return;
        vllmCurrent.value = undefined;
        vllmLoadFailed.value = true;
        vllmPoints.value.push({ time: dateFormatForSecond(new Date()), prompt: null, generation: null });
    } finally {
        if (!controller.signal.aborted) {
            vllmPoints.value = vllmPoints.value.slice(-20);
            vllmTimer = setTimeout(refreshVllmMonitor, 3000);
        }
    }
};

const DASHBOARD_CACHE_TTL = {
    safeStatus: 10 * 60 * 1000,
    ioOptions: 60 * 60 * 1000,
};
const monitorChartGrid = { left: 65, right: 65, bottom: '20%' };
const monitorChartLegend = { top: 0, bottom: 'auto' };
const monitorTagsStyle = {
    left: `${monitorChartGrid.left}px`,
    right: `${monitorChartGrid.right}px`,
};
const monitorChartEmptyLength = 20;
const loadMonitorEmptyData = () => Array.from({ length: monitorChartEmptyLength }, () => null);
const loadMonitorEmptyTime = () => Array.from({ length: monitorChartEmptyLength }, () => '');
const loadMonitorChartData = (data: Array<number | null>) => (data.length === 0 ? loadMonitorEmptyData() : data);
const loadMonitorChartTime = (data: Array<string>) => (data.length === 0 ? loadMonitorEmptyTime() : data);
const loadIOChartOption = () => ({
    xData: loadMonitorChartTime(timeIODatas.value),
    yData: [
        {
            name: i18n.global.t('monitor.read'),
            data: loadMonitorChartData(ioReadBytes.value),
        },
        {
            name: i18n.global.t('monitor.write'),
            data: loadMonitorChartData(ioWriteBytes.value),
        },
    ],
    grid: monitorChartGrid,
    legend: monitorChartLegend,
    formatStr: 'MB',
});
const loadNetworkChartOption = () => ({
    xData: loadMonitorChartTime(timeNetDatas.value),
    yData: [
        {
            name: i18n.global.t('monitor.up'),
            data: loadMonitorChartData(netBytesSents.value),
        },
        {
            name: i18n.global.t('monitor.down'),
            data: loadMonitorChartData(netBytesRecvs.value),
        },
    ],
    grid: monitorChartGrid,
    legend: monitorChartLegend,
    formatStr: 'KB/s',
});

const statusRef = ref();
const appRef = ref();

const isSafety = ref();

const chartOption = ref('network');
const statusOption = ref(localStorage.getItem('dashboard_status_view') === 'gpu' ? 'gpu' : 'system');
let timer: ReturnType<typeof setInterval> | null = null;
let initialSampleTimer: ReturnType<typeof setTimeout> | null = null;
let isInit = ref<boolean>(true);
let isStatusInit = ref<boolean>(true);
let isActive = ref(true);
let isCurrentActive = ref(true);

const showSensitiveInfo = ref(true);
const displaySensitiveInfo = (value: string) => (showSensitiveInfo.value ? value : '****');

const ioReadBytes = ref<Array<number>>([]);
const ioWriteBytes = ref<Array<number>>([]);
const netBytesSents = ref<Array<number>>([]);
const netBytesRecvs = ref<Array<number>>([]);
const timeIODatas = ref<Array<string>>([]);
const timeNetDatas = ref<Array<string>>([]);

const simpleNodes = ref([]);
const ioOptions = ref();
const netOptions = ref<string[]>([]);
let netOptionsRequest = 0;
const ioOptionsFromCache = ref(false);
const hasRefreshedOptionsOnHover = ref(false);

const quickJumpRef = ref();
const quickJumpPermissionMap = Object.fromEntries(
    [
        ['Agent', 'ai_agent_view'],
        ['Website', 'website_view'],
        ['Database', 'database_view'],
        ['Cronjob', 'cronjob_view'],
        ['AppInstalled', 'app_view'],
        ['File', 'host_file_view'],
        ['ModelServices', 'ai_model_view'],
    ].map(([name, permission]) => [name, useCan(permission)]),
) as Record<string, ReturnType<typeof useCan>>;

const checkPermission = (item: string) => {
    return quickJumpPermissionMap[item]?.value ?? true;
};

const searchInfo = reactive({
    ioOption: 'all',
    netOption: '',
});
const activeNetwork = computed(() => {
    const preferred = searchInfo.netOption || defaultNetwork.value;
    return netOptions.value.includes(preferred) ? preferred : 'all';
});
let networkSelectionVersion = 0;

const memoContent = ref('');
const memoEditContent = ref('');
const memoEditing = ref(false);
const memoSaving = ref(false);
type CarouselVisibility = 'Enable' | 'Disable';
const normalizeCarouselVisibility = (value: unknown): CarouselVisibility => (value === 'Enable' ? 'Enable' : 'Disable');
const memoCarouselSetting = ref<CarouselVisibility>('Disable');
const simpleNodeCarouselSetting = ref<CarouselVisibility>('Disable');
const carouselSettingReady = ref(false);

const showMemoCarousel = computed(() => memoCarouselSetting.value === 'Enable');
const carouselItemCount = computed(() => {
    let count = 1;
    if (showMemoCarousel.value) count += 1;
    if (showSimpleNode()) count += 1;
    return count;
});

const baseInfo = ref<Dashboard.BaseInfo>({
    hostname: '',
    os: '',
    platform: '',
    platformFamily: '',
    platformVersion: '',
    prettyDistro: '',
    kernelArch: '',
    kernelVersion: '',
    virtualizationSystem: '',
    ipV4Addr: '',
    httpProxy: '',

    cpuCores: 0,
    cpuLogicalCores: 0,
    cpuModelName: '',
    cpuMhz: 0,
    currentInfo: null,

    quickJump: [],
});
const currentInfo = ref<Dashboard.CurrentInfo>({
    uptime: 0,
    timeSinceUptime: '',
    runningTime: {
        days: 0,
        hours: 0,
        minutes: 0,
        seconds: 0,
    },
    procs: 0,

    load1: 0,
    load5: 0,
    load15: 0,
    loadUsagePercent: 0,

    cpuPercent: [] as Array<number>,
    cpuUsedPercent: 0,
    cpuUsed: 0,
    cpuTotal: 0,
    cpuDetailedPercent: [] as Array<number>,

    memoryTotal: 0,
    memoryAvailable: 0,
    memoryUsed: 0,
    memoryFree: 0,
    memoryShard: 0,
    memoryCache: 0,
    memoryUsedPercent: 0,
    swapMemoryTotal: 0,
    swapMemoryAvailable: 0,
    swapMemoryUsed: 0,
    swapMemoryUsedPercent: 0,

    ioReadBytes: 0,
    ioWriteBytes: 0,
    ioCount: 0,
    ioReadTime: 0,
    ioWriteTime: 0,

    diskData: [],
    gpuData: [],
    npuData: [],
    xpuData: [],

    netBytesSent: 0,
    netBytesRecv: 0,

    topCPUItems: [],
    topMemItems: [],

    shotTime: new Date(),
});
const hasGPU = computed(() =>
    [currentInfo.value.gpuData, currentInfo.value.npuData, currentInfo.value.xpuData].some((items) => items?.length),
);
const statusView = computed({
    get: () => (hasGPU.value && statusOption.value === 'gpu' ? 'gpu' : 'system'),
    set: (value: 'system' | 'gpu') => {
        statusOption.value = value;
        localStorage.setItem('dashboard_status_view', value);
    },
});
const currentChartInfo = reactive({
    ioReadBytes: 0,
    ioWriteBytes: 0,
    ioCount: 0,
    ioTime: 0,

    netBytesSent: 0,
    netBytesRecv: 0,
});
const skipNextCurrentInfoDelta = ref(false);

const chartsOption = ref({
    ioChart: loadIOChartOption(),
    networkChart: loadNetworkChartOption(),
});

const updateCurrentInfo = (data: Dashboard.CurrentInfo) => {
    currentInfo.value = {
        ...data,
        topCPUItems: currentInfo.value.topCPUItems || [],
        topMemItems: currentInfo.value.topMemItems || [],
    };
};

const changeOption = async () => {
    isInit.value = true;
    if (chartOption.value === 'vllm') void loadVllmOptions();
    loadData();
};

const onLoadAgentSettingInfo = async () => {
    await getAgentSettingInfo().then((res) => {
        defaultIO.value = res.data.defaultIO;
        defaultNetwork.value = res.data.defaultNetwork;
    });
};

const onLoadNetworkOptions = async () => {
    const request = ++netOptionsRequest;
    const res = await getNetworkOptions(undefined, { params: { currentOnly: true } }).catch(() => null);
    if (!res || request !== netOptionsRequest) return;
    netOptions.value = res.data;
    if (searchInfo.netOption && !res.data.includes(searchInfo.netOption)) {
        searchInfo.netOption = 'all';
    }
};

const onLoadSimpleNode = async () => {
    if (!isAdmin.value) {
        simpleNodes.value = [];
        return;
    }
    const res = await listAllSimpleNodes();
    simpleNodes.value = res.data || [];
};

const applyDefaultIOOption = async () => {
    if (!ioOptions.value || ioOptions.value.length === 0) return;
    const defaultIOOption = defaultIO.value || ioOptions.value[0];
    if (defaultIOOption && searchInfo.ioOption !== defaultIOOption) {
        searchInfo.ioOption = defaultIOOption;
    }
};

const onLoadIOOptions = async (force?: boolean) => {
    const cache = force ? null : getDashboardCache('ioOptions');
    if (cache !== null) {
        ioOptions.value = cache;
        ioOptionsFromCache.value = true;
        applyDefaultIOOption();
        return;
    }
    const res = await getIOOptions();
    ioOptions.value = res.data;
    ioOptionsFromCache.value = false;
    setDashboardCache('ioOptions', ioOptions.value, DASHBOARD_CACHE_TTL.ioOptions);
    applyDefaultIOOption();
};

const resetNetworkChart = () => {
    skipNextCurrentInfoDelta.value = true;
    netBytesSents.value = [];
    netBytesRecvs.value = [];
    timeNetDatas.value = [];
};

const onLoadBaseInfo = async (isInit: boolean, range: string) => {
    if (range === 'all') resetNetworkChart();
    if (range === 'all' || range === 'io') {
        ioReadBytes.value = [];
        ioWriteBytes.value = [];
        timeIODatas.value = [];
        loadData();
    }
    const version = networkSelectionVersion;
    const res = await loadBaseInfo(searchInfo.ioOption, activeNetwork.value);
    baseInfo.value = res.data;
    if (version === networkSelectionVersion) {
        updateCurrentInfo(res.data.currentInfo);
        skipNextCurrentInfoDelta.value = !isInit;
        if (!isInit) {
            onLoadCurrentInfo();
        }
    }
    isStatusInit.value = false;
    statusRef.value?.acceptParams(currentInfo.value, baseInfo.value);
    appRef.value?.acceptParams();
    if (isInit && isCurrentActive.value) {
        clearTimer();
        const refreshCurrentInfo = async () => {
            try {
                if (!isCurrentActive.value) {
                    throw new Error('jump out');
                }
                if (isActive.value && !isOnRestart.value) {
                    await onLoadCurrentInfo();
                    await onLoadSimpleNode();
                }
            } catch {
                clearTimer();
            }
        };
        initialSampleTimer = setTimeout(refreshCurrentInfo, 500);
        timer = setInterval(refreshCurrentInfo, 3000);
    }
};

const updateQuickDirectoryCount = (count: number) => {
    const item = baseInfo.value.quickJump.find((item) => item.name === 'File');
    if (item) item.detail = String(count);
};

const quickJump = (item: any) => {
    return routerToPath(item.router);
};

const showSimpleNode = () => {
    return simpleNodeCarouselSetting.value === 'Enable' && isXpackOrEE.value && simpleNodes.value?.length !== 0;
};

const toggleSensitiveInfo = () => {
    showSensitiveInfo.value = !showSensitiveInfo.value;
};

const refreshDashboard = async () => {
    clearDashboardCache();
    onLoadBaseInfo(false, '');
    hasRefreshedOptionsOnHover.value = false;
    await Promise.allSettled([onLoadNetworkOptions(), onLoadIOOptions(true), loadSettingInfo(), loadVllmOptions()]);
    MsgSuccess(i18n.global.t('commons.msg.refreshSuccess'));
};

const jumpPanel = (row: any) => {
    let entrance = row.securityEntrance.startsWith('/') ? row.securityEntrance.slice(1) : row.securityEntrance;
    entrance = entrance ? '/' + entrance : '';
    let addr = row.addr.endsWith('/') ? row.addr.slice(0, -1) : row.addr;
    window.open(addr + entrance, '_blank', 'noopener,noreferrer');
};

const onLoadCurrentInfo = async () => {
    const version = networkSelectionVersion;
    const res = await loadCurrentInfo(searchInfo.ioOption, activeNetwork.value).catch((error) => {
        if (version === networkSelectionVersion) throw error;
        return null;
    });
    if (!res || version !== networkSelectionVersion) return;
    const timeInterval =
        (new Date(res.data.shotTime).getTime() - new Date(currentInfo.value.shotTime).getTime()) / 1000;
    if (skipNextCurrentInfoDelta.value || !Number.isFinite(timeInterval) || timeInterval <= 0) {
        skipNextCurrentInfoDelta.value = false;
        currentChartInfo.netBytesSent = 0;
        currentChartInfo.netBytesRecv = 0;
        currentChartInfo.ioReadBytes = 0;
        currentChartInfo.ioWriteBytes = 0;
        currentChartInfo.ioCount = 0;
        currentChartInfo.ioTime = 0;
        updateCurrentInfo(res.data);
        statusRef.value?.acceptParams(currentInfo.value, baseInfo.value);
        return;
    }

    currentInfo.value.timeSinceUptime = res.data.timeSinceUptime;
    currentInfo.value.runningTime = res.data.runningTime;

    currentChartInfo.netBytesSent =
        res.data.netBytesSent - currentInfo.value.netBytesSent > 0
            ? Number(((res.data.netBytesSent - currentInfo.value.netBytesSent) / 1024 / timeInterval).toFixed(2))
            : 0;
    netBytesSents.value.push(currentChartInfo.netBytesSent);
    if (netBytesSents.value.length > 20) {
        netBytesSents.value.splice(0, 1);
    }

    currentChartInfo.netBytesRecv =
        res.data.netBytesRecv - currentInfo.value.netBytesRecv > 0
            ? Number(((res.data.netBytesRecv - currentInfo.value.netBytesRecv) / 1024 / timeInterval).toFixed(2))
            : 0;
    netBytesRecvs.value.push(currentChartInfo.netBytesRecv);
    if (netBytesRecvs.value.length > 20) {
        netBytesRecvs.value.splice(0, 1);
    }

    currentChartInfo.ioReadBytes =
        res.data.ioReadBytes - currentInfo.value.ioReadBytes > 0
            ? Number(((res.data.ioReadBytes - currentInfo.value.ioReadBytes) / 1024 / 1024 / timeInterval).toFixed(2))
            : 0;
    ioReadBytes.value.push(currentChartInfo.ioReadBytes);
    if (ioReadBytes.value.length > 20) {
        ioReadBytes.value.splice(0, 1);
    }

    currentChartInfo.ioWriteBytes =
        res.data.ioWriteBytes - currentInfo.value.ioWriteBytes > 0
            ? Number(((res.data.ioWriteBytes - currentInfo.value.ioWriteBytes) / 1024 / 1024 / timeInterval).toFixed(2))
            : 0;
    ioWriteBytes.value.push(currentChartInfo.ioWriteBytes);
    if (ioWriteBytes.value.length > 20) {
        ioWriteBytes.value.splice(0, 1);
    }
    currentChartInfo.ioCount = Math.round(Number((res.data.ioCount - currentInfo.value.ioCount) / timeInterval));
    let ioReadTime = res.data.ioReadTime - currentInfo.value.ioReadTime;
    let ioWriteTime = res.data.ioWriteTime - currentInfo.value.ioWriteTime;
    let ioChoose = ioReadTime > ioWriteTime ? ioReadTime : ioWriteTime;
    currentChartInfo.ioTime = Math.round(Number(ioChoose / timeInterval));

    timeIODatas.value.push(dateFormatForSecond(res.data.shotTime));
    if (timeIODatas.value.length > 20) {
        timeIODatas.value.splice(0, 1);
    }
    timeNetDatas.value.push(dateFormatForSecond(res.data.shotTime));
    if (timeNetDatas.value.length > 20) {
        timeNetDatas.value.splice(0, 1);
    }
    loadData();
    updateCurrentInfo(res.data);
    statusRef.value?.acceptParams(currentInfo.value, baseInfo.value);
};

const handleCopy = () => {
    let content =
        i18n.global.t('home.hostname') +
        ': ' +
        displaySensitiveInfo(baseInfo.value.hostname) +
        '\n' +
        i18n.global.t('home.platformVersion') +
        ': ' +
        (baseInfo.value.prettyDistro
            ? baseInfo.value.prettyDistro
            : baseInfo.value.platformVersion
              ? baseInfo.value.platform + '-' + baseInfo.value.platformVersion
              : baseInfo.value.platform) +
        '\n' +
        i18n.global.t('home.kernelVersion') +
        ': ' +
        baseInfo.value.kernelVersion +
        '\n' +
        i18n.global.t('home.kernelArch') +
        ': ' +
        baseInfo.value.kernelArch +
        '\n' +
        i18n.global.t('home.ip') +
        ': ' +
        displaySensitiveInfo(baseInfo.value.ipV4Addr) +
        '\n' +
        i18n.global.t('home.uptime') +
        ': ' +
        currentInfo.value.timeSinceUptime +
        '\n' +
        i18n.global.t('home.runningTime') +
        ': ' +
        formatUptime(currentInfo.value.runningTime) +
        '\n';
    copyText(content);
};

const loadMemo = async () => {
    try {
        const res = await getMemo();
        memoContent.value = res.data || '';
    } catch (error) {
        memoContent.value = '';
    }
};

const updateDashboardCarouselSetting = async (key: string, value: CarouselVisibility) => {
    if (!carouselSettingReady.value) {
        return;
    }
    let target;
    if (key === 'DashboardMemoVisible') {
        target = memoCarouselSetting;
        clearDashboardCacheByPrefix(['memoCarouselSetting']);
    } else {
        target = simpleNodeCarouselSetting;
        clearDashboardCacheByPrefix(['simpleNodeCarouselSetting']);
    }
    const previous = value === 'Enable' ? 'Disable' : 'Enable';
    try {
        await updateSetting({ key, value });
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    } catch (error) {
        target.value = previous;
    }
};

const startMemoEdit = () => {
    memoEditContent.value = memoContent.value;
    memoEditing.value = true;
};

const cancelMemoEdit = () => {
    memoEditing.value = false;
    memoEditContent.value = '';
};

const saveMemo = async () => {
    memoSaving.value = true;
    try {
        await updateMemo(memoEditContent.value);
        memoContent.value = memoEditContent.value;
        memoEditing.value = false;
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    } finally {
        memoSaving.value = false;
    }
};

const loadData = async () => {
    if (chartOption.value === 'io') {
        chartsOption.value['ioChart'] = loadIOChartOption();
    } else if (chartOption.value === 'network') {
        chartsOption.value['networkChart'] = loadNetworkChartOption();
    }
};

const hideEntrance = () => {
    showEntranceWarn.value = false;
};

const loadUpgradeStatus = async () => {
    if (!isAdmin.value || isEnterprise.value) {
        return;
    }
    await globalStore.checkForUpgrade();
};

const loadSettingInfo = async () => {
    const safeCache = getDashboardCache('safeStatus');
    const memoCache = getDashboardCache('memoCarouselSetting');
    const simpleNodeCache = getDashboardCache('simpleNodeCarouselSetting');
    if (safeCache === null || memoCache === null || simpleNodeCache === null) {
        const res = await getSettingBaseInfo();
        isSafety.value = res.data.securityEntrance;
        memoCarouselSetting.value = normalizeCarouselVisibility(res.data.dashboardMemoVisible);
        simpleNodeCarouselSetting.value = normalizeCarouselVisibility(res.data.dashboardSimpleNodeVisible);
        setDashboardCache('safeStatus', isSafety.value, DASHBOARD_CACHE_TTL.safeStatus);
        setDashboardCache('memoCarouselSetting', memoCarouselSetting.value, DASHBOARD_CACHE_TTL.safeStatus);
        setDashboardCache('simpleNodeCarouselSetting', simpleNodeCarouselSetting.value, DASHBOARD_CACHE_TTL.safeStatus);
        if (!carouselSettingReady.value) {
            await nextTick();
            carouselSettingReady.value = true;
        }
        return;
    }
    isSafety.value = safeCache;
    memoCarouselSetting.value = normalizeCarouselVisibility(memoCache);
    simpleNodeCarouselSetting.value = normalizeCarouselVisibility(simpleNodeCache);
    if (!carouselSettingReady.value) {
        await nextTick();
        carouselSettingReady.value = true;
    }
};

const loadSource = (row: any) => {
    if (row.status !== 'Healthy') {
        return `- ${i18n.global.t('commons.units.core')} (-%) / - GB (-%)`;
    }
    return (
        row.cpuTotal +
        ' ' +
        i18n.global.t('commons.units.core') +
        ' (' +
        row.cpuUsedPercent?.toFixed(2) +
        '%) / ' +
        computeSize(row.memoryTotal) +
        ' (' +
        row.memoryUsedPercent?.toFixed(2) +
        '%)'
    );
};

const onFocus = () => {
    isActive.value = true;
    skipNextCurrentInfoDelta.value = true;
    void loadVllmOptions();
};
const onBlur = () => {
    isActive.value = false;
};

const refreshOptionsOnHover = async () => {
    void loadVllmOptions();
    if (hasRefreshedOptionsOnHover.value || !ioOptionsFromCache.value) return;
    hasRefreshedOptionsOnHover.value = true;
    await onLoadIOOptions(true);
};

const scheduleDeferredFetch = () => {
    setTimeout(() => {
        onLoadSimpleNode();
        onLoadNetworkOptions();
        onLoadIOOptions();
    }, 600);
};

const fetchData = async () => {
    window.addEventListener('focus', onFocus);
    window.addEventListener('blur', onBlur);
    hasRefreshedOptionsOnHover.value = false;
    loadSettingInfo();
    onLoadAgentSettingInfo();
    onLoadBaseInfo(true, 'all');
    scheduleDeferredFetch();
    setTimeout(() => {
        loadUpgradeStatus();
    }, 2000);
};

onBeforeRouteUpdate((to, from, next) => {
    if (to.name === 'home') {
        clearTimer();
        fetchData();
    }
    next();
});

const clearTimer = () => {
    clearInterval(Number(timer));
    timer = null;
    clearTimeout(Number(initialSampleTimer));
    initialSampleTimer = null;
};

onMounted(() => {
    fetchData();
    loadMemo();
});

watch(activeNetwork, () => {
    networkSelectionVersion++;
    resetNetworkChart();
    loadData();
    return onLoadCurrentInfo();
});

watch(
    [currentNode, isProductPro, canViewVllm],
    () => {
        vllmOptionsVersion++;
        stopVllmMonitor();
        vllmOptions.value = [];
        vllmID.value = undefined;
        if (chartOption.value === 'vllm') chartOption.value = 'network';
        void loadVllmOptions();
    },
    { immediate: true, flush: 'sync' },
);

watch([chartOption, vllmID, isActive], ([, instanceID], [, previousInstanceID]) => {
    stopVllmMonitor(instanceID !== previousInstanceID);
    if (chartOption.value === 'vllm' && hasVllm.value && vllmID.value && isActive.value) {
        void refreshVllmMonitor();
    }
});

onBeforeUnmount(() => {
    vllmOptionsVersion++;
    stopVllmMonitor();
    window.removeEventListener('focus', onFocus);
    window.removeEventListener('blur', onBlur);
    isCurrentActive.value = false;
    clearTimer();
});
</script>

<style lang="scss" scoped>
.dashboard-entrance-alert-title {
    min-width: 0;
    flex-wrap: wrap;
    gap: 4px 8px;

    > span {
        min-width: 0;
        overflow-wrap: anywhere;
    }
}

.dashboard-entrance-alert-link {
    flex: 0 0 auto;
    font-size: 12px;
}

.monitor-chart-content {
    position: relative;
    margin-top: 60px;
}

.mobile-monitor-chart {
    margin-top: 40px;
}

.vllm-monitor-footer {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 12px;
    padding: 0 20px;
    color: var(--el-text-color-secondary);
    font-size: 12px;
}

@media only screen and (max-width: 767px) {
    .dashboard-entrance-alert {
        padding-right: 40px;

        :deep(.el-alert__content),
        :deep(.el-alert__title) {
            width: 100%;
            min-width: 0;
        }
    }

    .dashboard-entrance-alert-title {
        width: 100%;
        align-items: flex-start;

        > span {
            flex: 0 0 100%;
            width: 100%;
            overflow-wrap: break-word;
            text-wrap: balance;
        }
    }
}

@media only screen and (min-width: 992px) {
    .dashboard-right {
        contain: size;
        display: flex;
        flex-direction: column;
        min-height: 0;
    }

    .dashboard-app {
        flex: 1;
        min-height: 0;
    }
}

.h-overview {
    text-align: center;

    .overview-item {
        flex: 1;
        min-width: 0;
    }

    span:first-child {
        font-size: 14px;
        color: var(--el-text-color-regular);
    }

    @media only screen and (max-width: 1300px) {
        span:first-child {
            font-size: 12px;
            color: var(--el-text-color-regular);
        }
    }

    .count {
        margin-top: 10px;

        :deep(.el-button) {
            font-size: 18px;
            line-height: 32px;
        }
    }
}

.h-systemInfo {
    margin-left: 18px;
    height: 306px;
}

@-moz-document url-prefix() {
    .h-systemInfo {
        height: auto;
    }
}

.my-carousel {
    &.no-indicator {
        :deep(.el-carousel__indicators) {
            display: none;
        }
    }

    :deep(.el-carousel__button) {
        margin-bottom: -4px;
        background-color: var(--el-text-color-regular);
    }

    :deep(.el-carousel__indicator.is-active .el-carousel__button) {
        background-color: var(--panel-color-primary);
    }

    :deep(.el-descriptions .el-descriptions__body .el-descriptions__table) {
        border-spacing: 0 5px !important;
    }

    :deep(.h-systemInfo .system-label) {
        font-weight: 400 !important;
        font-size: 14px !important;
        color: var(--panel-text-color);
        border: none !important;
        background: none !important;
        width: fit-content !important;
        white-space: nowrap !important;
    }

    :deep(.h-systemInfo .system-content) {
        font-size: 13px !important;
        border: none !important;
        width: 100% !important;
    }
}

.simple-node {
    padding: 10px 15px 10px 0px;
    margin: -8px 10px 3px 20px;

    &:hover {
        background-color: rgba(0, 94, 235, 0.03);
    }

    .name {
        font-weight: 500 !important;
        font-size: 18px !important;
        line-height: 30px;
        color: var(--panel-text-color);
    }

    .detail {
        font-size: 12px !important;
    }

    .visit {
        margin-bottom: -25px;
    }
}

.h-app-divider {
    margin-top: 3px;
    border: 0;
    border-top: var(--panel-border);
}

.monitor-tags {
    position: absolute;
    top: -30px;
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
}

@media only screen and (max-width: 1024px) {
    .monitor-chart-content {
        margin-top: 20px;
    }

    .monitor-chart-content .monitor-tags {
        position: static;
        display: grid;
        width: 100%;
        grid-template-columns: repeat(2, minmax(0, 1fr));
        gap: 8px;
        margin-bottom: 12px;

        :deep(.el-tag) {
            width: 100%;
            max-width: 100%;
            height: auto;
            min-height: 24px;
            justify-content: center;
            padding-block: 3px;
            line-height: 1.3;
            text-align: center;
            white-space: normal;
            overflow-wrap: anywhere;
        }
    }

    .mobile-monitor-chart {
        margin-top: 0;
    }
}

@media only screen and (min-width: 768px) and (max-width: 1024px) {
    .monitor-chart-content .monitor-tags {
        grid-template-columns: repeat(4, minmax(0, 1fr));
    }
}

.version {
    font-size: 14px;
    color: #858585;
    text-decoration: none;
    letter-spacing: 0.5px;
}

.system-link {
    margin-left: 15px;

    .svg-icon {
        font-size: 7px;
    }

    span {
        line-height: 20px;
    }
}

.chart-card {
    min-height: 383px;
}

.memo-container {
    height: 270px;
}

.memo-card {
    height: 368px;
}

.memo-content {
    min-height: 218px;
    border-radius: 4px;
    overflow-wrap: anywhere;

    :deep(.md-editor) {
        background-color: transparent;
    }

    :deep(.md-editor-content .md-editor-preview) {
        padding: 0;
        font-size: 14px;
        line-height: 1.6;
        word-break: break-word;
        white-space: pre-wrap;
    }

    :deep(.md-editor-preview p),
    :deep(.md-editor-preview li),
    :deep(.md-editor-preview table),
    :deep(.md-editor-preview blockquote),
    :deep(.md-editor-preview code) {
        font-size: 14px;
        line-height: 1.6;
    }

    :deep(.md-editor-preview h1),
    :deep(.md-editor-preview h2),
    :deep(.md-editor-preview h3),
    :deep(.md-editor-preview h4),
    :deep(.md-editor-preview h5),
    :deep(.md-editor-preview h6) {
        margin: 0.5em 0;
        font-size: 12px;
        line-height: 1.4;
    }
}

.memo-empty {
    min-height: 275px;
    padding-top: 15px;
}

.memo-placeholder {
    color: var(--el-text-color-placeholder);
    display: inline-block;
    font-size: 13px;
}

.dashboard-carousel-setting {
    display: flex;
    flex-direction: column;

    .setting-item {
        display: flex;
        align-items: center;
        justify-content: space-between;
    }
}

.dashboard-carousel-popover {
    .el-popover__title {
        padding-bottom: 10px;
        margin-bottom: 8px;
        border-bottom: 1px solid var(--el-border-color);
    }
}
</style>
