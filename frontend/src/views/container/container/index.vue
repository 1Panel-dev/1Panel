<template>
    <div v-loading="loading">
        <docker-status v-model:isActive="isActive" v-model:isExist="isExist" @search="search" />

        <LayoutContent :title="$t('menu.container', 2)" v-if="isExist" :class="{ mask: !isActive }">
            <template #search v-if="tags.length !== 0">
                <div class="card-interval" v-if="isExist && isActive">
                    <div v-for="item in tags" :key="item.key" class="inline">
                        <el-button
                            v-if="item.count"
                            class="tag-button"
                            :class="activeTag === item.key ? '' : 'no-active'"
                            @click="searchWithStatus(item.key)"
                            :type="activeTag === item.key ? 'primary' : ''"
                            :plain="activeTag !== item.key"
                        >
                            {{ item.key === 'all' ? $t('commons.table.all') : $t('commons.status.' + item.key) }} *
                            {{ item.count }}
                        </el-button>
                    </div>
                </div>
            </template>

            <template #leftToolBar>
                <el-button v-permission type="primary" @click="onContainerOperate('')">
                    {{ $t('commons.button.create') }}
                </el-button>
                <el-button v-permission type="primary" plain @click="onImportCreate()">
                    {{ $t('commons.button.import') }}
                </el-button>
                <el-button v-permission type="primary" plain @click="onClean()">
                    {{ $t('container.containerPrune') }}
                </el-button>
                <el-dropdown v-permission trigger="click" @command="onImageCheckUpdateCommand">
                    <el-button type="primary" plain :loading="imageCheckUpdateBusy">
                        {{ $t('container.imageCheckUpdates') }}
                        <el-icon class="el-icon--right"><ArrowDown /></el-icon>
                    </el-button>
                    <template #dropdown>
                        <el-dropdown-menu>
                            <el-dropdown-item
                                command="check"
                                :disabled="imageCheckUpdateBusy || imageCheckUpdateStatus?.running"
                            >
                                {{ $t('container.imageCheckUpdateNow') }}
                            </el-dropdown-item>
                            <el-dropdown-item
                                command="schedule"
                                :disabled="imageCheckUpdateBusy || !imageCheckUpdateStatus"
                            >
                                {{
                                    $t(
                                        imageCheckUpdateStatus?.enabled
                                            ? 'container.imageCheckUpdateDisable'
                                            : 'container.imageCheckUpdateSchedule',
                                    )
                                }}
                            </el-dropdown-item>
                        </el-dropdown-menu>
                    </template>
                </el-dropdown>
            </template>
            <template #rightToolBar>
                <TableViewSwitch v-model="viewMode" storage-key="container" />
                <TableSearch
                    v-model:searchName="searchName"
                    :placeholder="
                        $t('commons.table.name') +
                        ' / ' +
                        $t('container.image') +
                        ' / ' +
                        $t('commons.table.description')
                    "
                    @search="search"
                />
                <el-tooltip
                    :content="includeAppStore ? $t('container.includeAppstore') : $t('container.excludeAppstore')"
                >
                    <el-button
                        :type="includeAppStore ? '' : 'primary'"
                        @click="searchWithAppShow(!includeAppStore)"
                        :icon="includeAppStore ? 'View' : 'Hide'"
                    />
                </el-tooltip>
                <TableRefresh @search="search()" />
                <TableSetting title="container-refresh" @search="refresh()" />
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
                    :selection-context="() => [searchName, activeTag, includeAppStore, props.filters]"
                    :cache-pagination="false"
                    :pagination-config="paginationConfig"
                    v-model:view-mode="viewMode"
                    v-model:selects="selects"
                    :data="data"
                    row-key="containerID"
                    @sort-change="changeSort"
                    @search="search"
                    :row-style="{ height: '65px' }"
                    style="width: 100%"
                    :columns="columns"
                    localKey="containerColumn"
                    :heightDiff="300"
                >
                    <el-table-column type="selection" width="32" />
                    <el-table-column
                        :label="$t('commons.table.name')"
                        min-width="250"
                        prop="name"
                        sortable="custom"
                        card-type="name"
                        fix
                        :fixed="isMobile ? false : 'left'"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <el-text type="primary" class="cursor-pointer" @click="onInspect(row)">
                                {{ row.name }}
                            </el-text>

                            <div class="float-right">
                                <el-tooltip
                                    :content="row.isPinned ? $t('commons.table.unpin') : $t('commons.table.pin')"
                                >
                                    <el-button
                                        class="container-pin-button"
                                        :class="{ 'is-pinned': row.isPinned }"
                                        link
                                        size="large"
                                        :type="row.isPinned ? 'warning' : 'info'"
                                        v-permission
                                        @click="changePinned(row, true)"
                                    >
                                        <svg-icon iconName="p-pushpin" className="container-pin-icon" />
                                    </el-button>
                                </el-tooltip>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('container.image')"
                        card-type="description"
                        show-overflow-tooltip
                        min-width="180"
                        prop="imageName"
                        sortable="custom"
                    >
                        <template #default="{ row }">
                            {{ row.sourceImage || row.imageName }}
                            <template v-if="row.checkStatus === 'current_tag'">
                                <br />
                                <el-text size="small" :type="row.hasUpdate ? 'warning' : 'info'">
                                    {{
                                        row.hasUpdate
                                            ? $t('container.currentTagChanged')
                                            : $t('container.currentTagUnchanged')
                                    }}
                                </el-text>
                            </template>
                            <template
                                v-else-if="row.checkStatus === 'mirror_differs' || row.checkStatus === 'mirror_matches'"
                            >
                                <br />
                                <el-text size="small" type="info">
                                    {{
                                        row.checkStatus === 'mirror_differs'
                                            ? $t('container.imageMirrorDiffers')
                                            : $t('container.imageMirrorMatches')
                                    }}
                                </el-text>
                            </template>
                            <template v-else-if="row.checkStatus === 'failed'">
                                <br />
                                <el-text size="small" type="info">{{ $t('container.imageUpdateUnknown') }}</el-text>
                            </template>
                        </template>
                    </el-table-column>
                    <el-table-column
                        card-type="status"
                        :label="$t('commons.table.status')"
                        min-width="150"
                        prop="state"
                        sortable="custom"
                    >
                        <template #default="{ row }">
                            <el-dropdown
                                placement="bottom"
                                @visible-change="
                                    (visible) => handleStatusDropdownVisibleChange(row.containerID, visible)
                                "
                            >
                                <Status v-permission :status="row.state" :operate="true" />
                                <template #dropdown>
                                    <el-dropdown-menu v-if="activeDropdownContainerId === row.containerID">
                                        <el-dropdown-item
                                            :disabled="checkStatus('start', row)"
                                            @click="onOperate('start', row)"
                                        >
                                            {{ $t('commons.operate.start') }}
                                        </el-dropdown-item>
                                        <el-dropdown-item
                                            :disabled="checkStatus('stop', row)"
                                            @click="onOperate('stop', row)"
                                        >
                                            {{ $t('commons.operate.stop') }}
                                        </el-dropdown-item>
                                        <el-dropdown-item
                                            :disabled="checkStatus('restart', row)"
                                            @click="onOperate('restart', row)"
                                        >
                                            {{ $t('commons.button.restart') }}
                                        </el-dropdown-item>
                                        <el-dropdown-item
                                            :disabled="checkStatus('kill', row)"
                                            @click="onOperate('kill', row)"
                                        >
                                            {{ $t('container.kill') }}
                                        </el-dropdown-item>
                                        <el-dropdown-item
                                            :disabled="checkStatus('pause', row)"
                                            @click="onOperate('pause', row)"
                                        >
                                            {{ $t('container.pause') }}
                                        </el-dropdown-item>
                                        <el-dropdown-item
                                            :disabled="checkStatus('unpause', row)"
                                            @click="onOperate('unpause', row)"
                                        >
                                            {{ $t('container.unpause') }}
                                        </el-dropdown-item>
                                    </el-dropdown-menu>
                                </template>
                            </el-dropdown>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('container.source')"
                        card-type="content"
                        show-overflow-tooltip
                        prop="resource"
                        min-width="120"
                    >
                        <template #default="{ row }">
                            <span v-if="row.state !== 'running'">—</span>
                            <ContainerResource v-else-if="row.hasLoad" :stats="row">
                                <el-descriptions-item v-if="row.hasLoadSize">
                                    <template #label>
                                        {{ $t('container.sizeRw') }}
                                        <el-tooltip :content="$t('container.sizeRwHelper')">
                                            <el-icon class="icon-item"><InfoFilled /></el-icon>
                                        </el-tooltip>
                                    </template>
                                    {{ computeSize2(row.sizeRw) }}
                                </el-descriptions-item>
                                <el-descriptions-item :label="$t('container.sizeRootFs')" v-if="row.hasLoadSize">
                                    <template #label>
                                        {{ $t('container.sizeRootFs') }}
                                        <el-tooltip :content="$t('container.sizeRootFsHelper')">
                                            <el-icon class="icon-item"><InfoFilled /></el-icon>
                                        </el-tooltip>
                                    </template>
                                    {{ computeSize2(row.sizeRootFs) }}
                                </el-descriptions-item>
                                <template #footer>
                                    <el-button
                                        class="mt-2"
                                        v-if="!row.hasLoadSize"
                                        size="small"
                                        link
                                        type="primary"
                                        @click="loadSize(row)"
                                    >
                                        {{ $t('container.loadSize') }}
                                    </el-button>
                                </template>
                            </ContainerResource>
                            <div v-else>
                                <el-button link loading></el-button>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('container.ip')"
                        :width="isMobile ? 120 : 'auto'"
                        card-type="content"
                        min-width="120"
                        prop="network"
                    >
                        <template #default="{ row }">
                            <div v-if="getNetworkItems(row).length">
                                <div v-for="(item, index) in getNetworkItems(row)" :key="index">{{ item }}</div>
                            </div>
                            <span v-else>-</span>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('container.related')"
                        card-type="description"
                        show-overflow-tooltip
                        min-width="210"
                        prop="appName"
                    >
                        <template #default="{ row }">
                            <el-button
                                v-if="row.appName || row.composeName || row.websites?.length"
                                link
                                icon="Position"
                            />
                            <el-text
                                v-if="row.appName"
                                link
                                class="cursor-pointer"
                                size="small"
                                @click="routerToName('AppInstalled')"
                            >
                                {{ $t('app.app') }}: {{ row.appName }} [{{ row.appInstallName }}]
                            </el-text>
                            <el-text
                                v-else-if="row.composeName"
                                link
                                class="cursor-pointer"
                                size="small"
                                @click="routerToNameWithQuery('Compose', { name: row.composeName })"
                            >
                                {{ $t('container.compose', 1) }}: {{ row.composeName }}
                            </el-text>
                            <el-text
                                v-if="row.websites?.length"
                                link
                                class="cursor-pointer"
                                size="small"
                                @click="routerToName('Website')"
                            >
                                {{ $t('menu.website') }}:
                                {{ row.websites.join(',') }}
                            </el-text>
                            <span v-if="!row.appName && !row.composeName && !row.websites?.length">-</span>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('commons.table.port')"
                        :width="isMobile ? 260 : 'auto'"
                        align="left"
                        card-type="content-full"
                        min-width="200"
                        prop="ports"
                    >
                        <template #default="{ row, viewMode: columnViewMode }">
                            <div
                                v-if="row.ports"
                                class="container-port-list"
                                :class="{ 'is-card': columnViewMode === 'card' }"
                            >
                                <el-tooltip
                                    v-for="item in row.ports.slice(0, 2)"
                                    :key="item"
                                    :hide-after="20"
                                    :content="item"
                                    v-bind="TABLE_TOOLTIP_OPTIONS"
                                >
                                    <el-button
                                        v-if="item.indexOf('->') !== -1"
                                        @click="goDashboard(item)"
                                        icon="Position"
                                        plain
                                        size="small"
                                    >
                                        {{ item }}
                                    </el-button>
                                    <el-button v-else plain size="small">{{ item }}</el-button>
                                </el-tooltip>
                                <el-button v-if="row.ports.length > 2" plain size="small" @click="openPorts(row)">
                                    +{{ row.ports.length - 2 }}
                                </el-button>
                            </div>
                            <div v-else class="container-port-empty"></div>
                        </template>
                    </el-table-column>
                    <el-table-column
                        min-width="200"
                        :label="$t('commons.table.description')"
                        card-type="description"
                        prop="description"
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <fu-input-rw-switch
                                v-model="row.description"
                                v-permission
                                @enter="changePinned(row, false)"
                                @blur="changePinned(row, false)"
                            />
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('container.upTime')"
                        card-type="description"
                        min-width="200"
                        show-overflow-tooltip
                        prop="runTime"
                    />
                    <!-- The API sorts by createdAt; the row field is named createTime. -->
                    <el-table-column
                        :label="$t('commons.table.createdAt')"
                        card-type="description"
                        min-width="180"
                        show-overflow-tooltip
                        prop="createdAt"
                        sortable="custom"
                        :sort-orders="['descending', 'ascending', null]"
                    >
                        <template #default="{ row }">
                            {{ row.createTime }}
                        </template>
                    </el-table-column>
                    <fu-table-operations
                        card-type="button"
                        fix
                        width="220px"
                        :ellipsis="2"
                        :buttons="buttons"
                        :label="$t('commons.table.operate')"
                        :fixed="isMobile ? false : 'right'"
                        prop="operate"
                    />
                    <template #footerLeft="{ selected, toggleSelection }">
                        <div class="footer-left-button" v-permission>
                            <el-select class="p-w-200" v-model="batchOperation">
                                <template #prefix>
                                    <el-checkbox
                                        :model-value="selected"
                                        @click.stop
                                        @change="toggleSelection"
                                    ></el-checkbox>
                                </template>
                                <el-option :label="$t('commons.button.upgrade')" value="upgrade" />
                                <el-option
                                    :label="$t('container.start')"
                                    value="start"
                                    :disabled="checkStatus('start', null)"
                                />
                                <el-option
                                    :label="$t('container.stop')"
                                    value="stop"
                                    :disabled="checkStatus('stop', null)"
                                />
                                <el-option
                                    :label="$t('container.restart')"
                                    value="restart"
                                    :disabled="checkStatus('restart', null)"
                                />
                                <el-option
                                    :label="$t('container.kill')"
                                    value="kill"
                                    :disabled="checkStatus('kill', null)"
                                />
                                <el-option
                                    :label="$t('container.pause')"
                                    value="pause"
                                    :disabled="checkStatus('pause', null)"
                                />
                                <el-option
                                    :label="$t('container.unpause')"
                                    value="unpause"
                                    :disabled="checkStatus('unpause', null)"
                                />
                                <el-option
                                    :label="$t('container.remove')"
                                    value="remove"
                                    :disabled="checkStatus('remove', null)"
                                />
                            </el-select>
                            <el-button
                                type="primary"
                                :disabled="
                                    selects.length === 0 || batchOperation === '' || checkStatus(batchOperation, null)
                                "
                                @click="onOperate(batchOperation, null)"
                            >
                                {{ $t('website.batchOperate') }}
                                <span class="ml-1" v-if="selects.length > 0">({{ selects.length }})</span>
                            </el-button>
                        </div>
                    </template>
                </ComplexTable>
            </template>

            <DialogPro
                v-model="portsDialogVisible"
                :title="`${$t('commons.table.port')} - ${portsDialogContainer}`"
                size="small"
            >
                <template #content>
                    <div class="container-port-dialog-filters">
                        <el-input v-model="portFilter" clearable :placeholder="$t('commons.button.search')" />
                        <el-checkbox border v-model="showIPv6Ports">IPv6</el-checkbox>
                    </div>
                    <div v-if="filteredPorts.length" class="container-port-dialog">
                        <el-tooltip
                            v-for="item in filteredPorts"
                            :key="item"
                            :content="item"
                            v-bind="TABLE_TOOLTIP_OPTIONS"
                        >
                            <el-button
                                :icon="item.indexOf('->') !== -1 ? 'Position' : undefined"
                                plain
                                size="small"
                                @click="item.indexOf('->') !== -1 && goDashboard(item)"
                            >
                                {{ item }}
                            </el-button>
                        </el-tooltip>
                    </div>
                    <el-empty v-else :image-size="80" />
                </template>
            </DialogPro>
        </LayoutContent>

        <OpDialog ref="opRef" @search="search" @submit="onSubmitOperate" />

        <ContainerInspectDialog ref="containerInspectRef" />
        <PruneDialog @search="search" ref="dialogPruneRef" />

        <RenameDialog @search="search" ref="dialogRenameRef" />
        <ContainerLogDialog ref="dialogContainerLogRef" :highlightDiff="210" />
        <UpgradeDialog @search="search" ref="dialogUpgradeRef" />
        <CommitDialog @search="search" ref="dialogCommitRef" />
        <MonitorDialog ref="dialogMonitorRef" />
        <TerminalDialog ref="dialogTerminalRef" />
        <ContainerFileDrawer ref="dialogFileBrowserRef" />

        <PortJumpDialog ref="dialogPortJumpRef" />
        <Backups ref="dialogBackupRef" />
        <Uploads ref="uploadRef" @close="search" />
        <TaskLog ref="taskLogRef" width="70%" @close="search" />
    </div>
</template>

<script lang="ts" setup>
import { TABLE_TOOLTIP_OPTIONS } from '@/components/table/shared';
import { useSearchState } from '@/utils/search-reset';
import PruneDialog from '@/views/container/container/prune/index.vue';
import RenameDialog from '@/views/container/container/rename/index.vue';
import UpgradeDialog from '@/views/container/container/upgrade/index.vue';
import CommitDialog from '@/views/container/container/commit/index.vue';
import MonitorDialog from '@/views/container/container/monitor/index.vue';
import TerminalDialog from '@/views/container/container/terminal/index.vue';
import ContainerFileDrawer from '@/views/container/container/file-browser/index.vue';
import ContainerInspectDialog from '@/views/container/container/inspect/index.vue';
import PortJumpDialog from '@/components/port-jump/index.vue';
import TaskLog from '@/components/log/task/index.vue';
import Backups from '@/components/backup/index.vue';
import Uploads from '@/components/upload/index.vue';
import DockerStatus from '@/views/container/docker-status/index.vue';
import ContainerLogDialog from '@/components/log/container-drawer/index.vue';
import Status from '@/components/status/index.vue';
import { toRef, computed, onMounted, onActivated, onBeforeUnmount, onDeactivated, reactive, ref, watch } from 'vue';
import { ArrowDown } from '@element-plus/icons-vue';
import {
    getContainerImageCheckUpdateStatus,
    runContainerImageCheckUpdate,
    setContainerImageCheckUpdateSchedule,
    type ContainerImageCheckUpdateStatus,
    containerItemStats,
    containerListStats,
    containerOperator,
    inspect,
    loadContainerStatus,
    searchContainer,
} from '@/api/modules/container';
import { Container } from '@/api/interface/container';
import i18n from '@/lang';
import { MsgSuccess, MsgWarning } from '@/utils/message';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { routerToName, routerToNameWithQuery } from '@/utils/router';
import router from '@/routers';
import { computeSize2 } from '@/utils/size';
import ContainerResource from '@/components/container-resource/index.vue';
import { newUUID } from '@/utils/id';
import { updateCommonDescription } from '@/api/modules/setting';

const { currentNode, isAdminOrNodeAdmin, isMobile } = useGlobalStore();

const isActive = ref(false);
const isExist = ref(false);

const loading = ref(false);
const viewMode = ref<'table' | 'card'>('table');
const data = ref<any[]>([]);
const networkItemsByRow = computed(
    () => new Map(data.value.map((row) => [row, (row.network || []).filter((item: string) => item?.trim())])),
);
const portsDialogVisible = ref(false);
const selectedPorts = ref<string[]>([]);
const portsDialogContainer = ref('');
const portFilter = ref('');
const showIPv6Ports = ref(true);
const selects = ref<any>([]);
const defaultSort = { prop: 'name', order: 'ascending' };
const paginationConfig = reactive({
    currentPage: 1,
    pageSize: 20,
    total: 0,
    state: 'all',
    orderBy: defaultSort.prop,
    order: defaultSort.order,
});
const searchName = ref();
const dialogUpgradeRef = ref();
const dialogCommitRef = ref();
const dialogPortJumpRef = ref();
const dialogBackupRef = ref();
const opRef = ref();
const includeAppStore = ref(localStorage.getItem('includeAppStore') !== 'false');
const columns = ref([]);

const batchNames = ref();
const batchOp = ref();
const batchOperation = ref('');
const taskLogRef = ref();

const tags = ref([]);
const activeTag = ref('all');
useSearchState(
    'container/container/index',
    {
        search: searchName,
        page: toRef(paginationConfig, 'currentPage'),
        pageSize: toRef(paginationConfig, 'pageSize'),
        state: toRef(paginationConfig, 'state'),
        activeTag,
        orderBy: toRef(paginationConfig, 'orderBy'),
        order: toRef(paginationConfig, 'order'),
    },
    { onRevisit: () => search() },
);

const activeDropdownContainerId = ref('');
const statFields = [
    'cpuTotalUsage',
    'systemUsage',
    'cpuPercent',
    'percpuUsage',
    'memoryCache',
    'memoryUsage',
    'memoryLimit',
    'memoryPercent',
] as const;

const assignFields = (target: Record<string, any>, source: Record<string, any>, skipKeys: string[] = []) => {
    const skipSet = new Set(skipKeys);
    for (const [key, value] of Object.entries(source)) {
        if (skipSet.has(key)) {
            continue;
        }
        if (target[key] !== value) {
            target[key] = value;
        }
    }
};

const syncContainerRows = (containers: Record<string, any>[]) => {
    const currentMap = new Map(data.value.map((item) => [item.containerID, item]));
    data.value = containers.map((container) => {
        const current = currentMap.get(container.containerID);
        if (!current) {
            return container;
        }
        assignFields(current, container);
        return current;
    });
};

const applyStatsToRows = (stats: Record<string, any>[]) => {
    if (stats.length === 0 || data.value.length === 0) {
        return;
    }
    const statsMap = new Map(stats.map((item) => [item.containerID, item]));
    for (const container of data.value) {
        const stat = statsMap.get(container.containerID);
        if (!stat) {
            continue;
        }
        if (!container.hasLoad) {
            container.hasLoad = true;
        }
        for (const field of statFields) {
            if (container[field] !== stat[field]) {
                container[field] = stat[field];
            }
        }
    }
};

const updateTags = (status: Record<string, any>) => {
    const nextTags = [];
    if (status.containerCount) {
        nextTags.push({ key: 'all', count: status.containerCount });
    }
    if (status.running) {
        nextTags.push({ key: 'running', count: status.running });
    }
    if (status.paused) {
        nextTags.push({ key: 'paused', count: status.paused });
    }
    if (status.restarting) {
        nextTags.push({ key: 'restarting', count: status.restarting });
    }
    if (status.removing) {
        nextTags.push({ key: 'removing', count: status.removing });
    }
    if (status.created) {
        nextTags.push({ key: 'created', count: status.created });
    }
    if (status.dead) {
        nextTags.push({ key: 'dead', count: status.dead });
    }
    if (status.exited) {
        nextTags.push({ key: 'exited', count: status.exited });
    }
    tags.value = nextTags;
};

const handleStatusDropdownVisibleChange = (containerID: string, visible: boolean) => {
    if (visible) {
        activeDropdownContainerId.value = containerID;
        return;
    }
    if (activeDropdownContainerId.value === containerID) {
        activeDropdownContainerId.value = '';
    }
};

const goDashboard = async (port: any) => {
    if (port.indexOf('127.0.0.1') !== -1) {
        MsgWarning(i18n.global.t('container.unExposedPort'));
        return;
    }
    if (port.indexOf(':') === -1) {
        MsgWarning(i18n.global.t('commons.msg.errPort'));
        return;
    }
    let portEx = port.match(/:(\d+)/)[1];

    let matches = port.match(new RegExp(':', 'g'));
    let ip = matches && matches.length > 1 ? 'ipv6' : 'ipv4';
    dialogPortJumpRef.value.acceptParams({ port: portEx, ip: ip });
};

const openPorts = (row: Container.ContainerInfo) => {
    selectedPorts.value = row.ports || [];
    portsDialogContainer.value = row.name;
    portFilter.value = '';
    showIPv6Ports.value = true;
    portsDialogVisible.value = true;
};

const isIPv6Port = (port: string) => {
    const address = port.split('->')[0] || port;
    return address.includes('[') || (address.match(/:/g)?.length || 0) > 1;
};

const getNetworkItems = (row: Container.ContainerInfo) => networkItemsByRow.value.get(row) || [];

const filteredPorts = computed(() => {
    const keyword = portFilter.value.trim().toLowerCase();
    return selectedPorts.value.filter((port) => {
        if (!showIPv6Ports.value && isIPv6Port(port)) {
            return false;
        }
        return !keyword || port.toLowerCase().includes(keyword);
    });
});

interface Filters {
    filters?: string;
}
const props = withDefaults(defineProps<Filters>(), {
    filters: '',
});

const containerInspectRef = ref();

const dialogContainerLogRef = ref();
const dialogRenameRef = ref();
const dialogPruneRef = ref();

let requestController: AbortController | undefined;

const cancelRequests = () => {
    requestController?.abort();
    requestController = undefined;
    loading.value = false;
};
onBeforeUnmount(cancelRequests);
onDeactivated(cancelRequests);

const loadContainers = async (background = false) => {
    if (!isActive.value || !isExist.value || (background && requestController)) {
        return;
    }
    requestController?.abort();
    const controller = new AbortController();
    requestController = controller;
    loading.value = !background;
    localStorage.setItem('includeAppStore', includeAppStore.value ? 'true' : 'false');
    const params = {
        name: searchName.value,
        state: paginationConfig.state || 'all',
        page: paginationConfig.currentPage,
        pageSize: paginationConfig.pageSize,
        filters: props.filters || (router.currentRoute.value.query?.filters as string) || '',
        orderBy: paginationConfig.orderBy,
        order: paginationConfig.order,
        excludeAppStore: !includeAppStore.value,
    };
    const statusRequest = loadContainerStatus(undefined, true, controller.signal)
        .then((res) => {
            if (!controller.signal.aborted) {
                updateTags(res.data || {});
            }
        })
        .catch(() => {}); // Request errors are reported by the HTTP layer.
    try {
        const res = await searchContainer(params, undefined, controller.signal);
        if (controller.signal.aborted) {
            return;
        }
        const containers = res.data.items || [];
        syncContainerRows(containers);
        paginationConfig.total = res.data.total;
        loading.value = false;
        // Stopped containers no longer produce samples; discard their previous usage.
        for (const row of data.value) {
            if (row.state !== 'running') {
                for (const field of statFields) {
                    row[field] = 0;
                }
            }
        }
        const ids = containers.filter((item) => item.state === 'running').map((item) => item.containerID);
        if (ids.length > 0) {
            const stats = await containerListStats(undefined, ids, { signal: controller.signal });
            if (!controller.signal.aborted) {
                applyStatsToRows(stats.data || []);
            }
        }
    } catch {
        // Preserve the last successful rows; the HTTP layer reports the failure.
    } finally {
        if (!controller.signal.aborted) {
            loading.value = false;
        }
        await statusRequest;
        if (requestController === controller) {
            requestController = undefined;
        }
    }
};

const search = () => loadContainers();
const changeSort = ({ prop, order }: { prop: string; order: string | null }) => {
    paginationConfig.orderBy = order ? prop : defaultSort.prop;
    paginationConfig.order = order || defaultSort.order;
    search();
};
const imageCheckUpdateStatus = ref<ContainerImageCheckUpdateStatus>();
const imageCheckUpdateBusy = ref(false);
let imageCheckUpdateTimer: ReturnType<typeof setTimeout> | undefined;
let imageCheckUpdateGeneration = 0;
let imageCheckUpdateActive = false;
let imageCheckUpdateController: AbortController | undefined;
const pauseImageCheckUpdatePolling = () => {
    imageCheckUpdateGeneration++;
    clearTimeout(imageCheckUpdateTimer);
    imageCheckUpdateController?.abort();
    imageCheckUpdateController = undefined;
};
const stopImageCheckUpdatePolling = () => {
    imageCheckUpdateActive = false;
    pauseImageCheckUpdatePolling();
};
const refreshImageCheckUpdateStatus = async (generation: number) => {
    if (!imageCheckUpdateActive || document.hidden || generation !== imageCheckUpdateGeneration) return;
    const node = currentNode.value;
    const controller = new AbortController();
    imageCheckUpdateController = controller;
    try {
        const res = await getContainerImageCheckUpdateStatus(node, controller.signal);
        if (generation !== imageCheckUpdateGeneration || node !== currentNode.value) return;
        const previous = imageCheckUpdateStatus.value;
        imageCheckUpdateStatus.value = res.data;
        if (previous && res.data.finishedAt && previous.finishedAt !== res.data.finishedAt) {
            await loadContainers();
        }
    } catch {
        // The HTTP layer displays errors. Retry on the next status poll.
    } finally {
        if (imageCheckUpdateController === controller) imageCheckUpdateController = undefined;
        if (generation === imageCheckUpdateGeneration && imageCheckUpdateActive && !document.hidden) {
            const interval = imageCheckUpdateStatus.value?.running ? 10000 : 60000;
            imageCheckUpdateTimer = setTimeout(() => refreshImageCheckUpdateStatus(generation), interval);
        }
    }
};
const restartImageCheckUpdatePolling = () => {
    pauseImageCheckUpdatePolling();
    if (imageCheckUpdateActive && !document.hidden) void refreshImageCheckUpdateStatus(imageCheckUpdateGeneration);
};
const startImageCheckUpdatePolling = () => {
    if (imageCheckUpdateActive) return;
    imageCheckUpdateActive = true;
    restartImageCheckUpdatePolling();
};
const onImageCheckUpdateCommand = async (command: string) => {
    const node = currentNode.value;
    const generation = imageCheckUpdateGeneration;
    imageCheckUpdateBusy.value = true;
    try {
        const status = await getContainerImageCheckUpdateStatus(node);
        if (generation !== imageCheckUpdateGeneration || node !== currentNode.value) return;
        imageCheckUpdateStatus.value = status.data;
        const res =
            command === 'check'
                ? await runContainerImageCheckUpdate(node)
                : await setContainerImageCheckUpdateSchedule(!imageCheckUpdateStatus.value?.enabled, node);
        if (generation !== imageCheckUpdateGeneration || node !== currentNode.value) return;
        imageCheckUpdateStatus.value = res.data;
        if (command === 'check') {
            if (res.data.taskID) openTaskLog(res.data.taskID);
            if (!res.data.running) await loadContainers();
        } else {
            MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        }
        if (generation === imageCheckUpdateGeneration && node === currentNode.value) restartImageCheckUpdatePolling();
    } catch {
        // The HTTP layer reports failures; keep the last confirmed schedule state.
    } finally {
        if (node === currentNode.value) imageCheckUpdateBusy.value = false;
    }
};
onMounted(startImageCheckUpdatePolling);
onMounted(() => document.addEventListener('visibilitychange', restartImageCheckUpdatePolling));
onBeforeUnmount(() => document.removeEventListener('visibilitychange', restartImageCheckUpdatePolling));
onActivated(startImageCheckUpdatePolling);
onBeforeUnmount(stopImageCheckUpdatePolling);
onDeactivated(stopImageCheckUpdatePolling);
watch(currentNode, () => {
    imageCheckUpdateStatus.value = undefined;
    imageCheckUpdateBusy.value = false;
    restartImageCheckUpdatePolling();
});

const searchWithStatus = (item: string) => {
    activeTag.value = item;
    paginationConfig.state = activeTag.value;
    search();
};

const searchWithAppShow = (item: any) => {
    includeAppStore.value = item;
    search();
};

const changePinned = (row: any, isPinned: boolean) => {
    let params = {
        id: row.containerID,
        type: 'container',
        detailType: '',
        isPinned: row.isPinned,
        description: row.description || '',
    };
    if (isPinned) {
        params.isPinned = !row.isPinned;
    }
    updateCommonDescription(params).then(() => {
        search();
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    });
};

const refresh = () => loadContainers(true);

const loadSize = async (row: any) => {
    containerItemStats(row.containerID).then((res) => {
        row.sizeRw = res.data.sizeRw || 0;
        row.sizeRootFs = res.data.sizeRootFs || 0;
        row.hasLoadSize = true;
    });
};

const onContainerOperate = async (container: string) => {
    routerToNameWithQuery('ContainerCreate', { name: container });
};

const onBackup = (row: Container.ContainerInfo) => {
    dialogBackupRef.value!.acceptParams({
        type: 'container',
        name: row.name,
        detailName: '',
    });
};

const uploadRef = ref();
const onImportCreate = () => {
    uploadRef.value!.acceptParams({
        type: 'container',
        name: '',
        detailName: '',
        remark: '.tar.gz',
        node: currentNode.value,
    });
};

const dialogMonitorRef = ref();
const onMonitor = (row: any) => {
    dialogMonitorRef.value!.acceptParams({ containerID: row.containerID, container: row.name });
};

const dialogTerminalRef = ref();
const onTerminal = (row: any) => {
    const title = i18n.global.t('menu.container') + ' ' + row.name;
    dialogTerminalRef.value!.acceptParams({ containerID: row.containerID, title: title });
};
const dialogFileBrowserRef = ref();
const onOpenFileBrowser = async (row: any) => {
    const title = i18n.global.t('menu.container') + ' ' + row.name;
    let workingDir = '/';
    try {
        const res = await inspect({ id: row.containerID, type: 'container', detail: '' });
        const data = typeof res.data === 'string' ? JSON.parse(res.data) : res.data;
        if (data?.Config?.WorkingDir) {
            workingDir = data.Config.WorkingDir;
        }
    } catch (e) {
        /* fallback to root */
    }
    dialogFileBrowserRef.value!.acceptParams({ containerID: row.containerID, title: title, workingDir: workingDir });
};

const onInspect = async (row: any) => {
    const res = await inspect({ id: row.containerID, type: 'container', detail: '' });
    containerInspectRef.value!.acceptParams({ data: res.data, ports: row.ports });
};

const onClean = () => {
    dialogPruneRef.value!.acceptParams();
};

const checkStatus = (operation: string, row: Container.ContainerInfo | null) => {
    let opList = row ? [row] : selects.value;
    if (opList.length < 1) {
        return true;
    }
    switch (operation) {
        case 'start':
            for (const item of opList) {
                if (item.state === 'running') {
                    return true;
                }
            }
            return false;
        case 'stop':
            for (const item of opList) {
                if (item.state === 'stopped' || item.state === 'exited') {
                    return true;
                }
            }
            return false;
        case 'pause':
            for (const item of opList) {
                if (item.state === 'paused' || item.state === 'exited') {
                    return true;
                }
            }
            return false;
        case 'unpause':
            for (const item of opList) {
                if (item.state !== 'paused') {
                    return true;
                }
            }
            return false;
    }
};

const onOperate = async (op: string, row: Container.ContainerInfo | null) => {
    if (op === 'upgrade') {
        dialogUpgradeRef.value.acceptParams(selects.value);
        return;
    }
    let opList = row ? [row] : selects.value;
    let msg = i18n.global.t('container.operatorHelper', [i18n.global.t('container.' + op)]);
    batchNames.value = [];
    batchOp.value = op;
    for (const item of opList) {
        batchNames.value.push(item.name);
        if (item.isFromApp) {
            msg =
                op == 'remove'
                    ? i18n.global.t('container.containerDeleteHelper', [i18n.global.t('container.' + op)])
                    : i18n.global.t('container.operatorAppHelper', [i18n.global.t('container.' + op)]);
        }
    }
    const successMsg = `${i18n.global.t('container.' + op)}${i18n.global.t('commons.status.success')}`;
    opRef.value.acceptParams({
        title: i18n.global.t('container.' + op),
        names: batchNames.value,
        msg: msg,
        api: null,
        params: null,
        successMsg,
    });
};

const onSubmitOperate = async () => {
    loading.value = true;
    let taskID = newUUID();
    await containerOperator({ names: batchNames.value, operation: batchOp.value, taskID: taskID })
        .then(() => {
            loading.value = false;
            search();
            openTaskLog(taskID);
            MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        })
        .catch(() => {
            loading.value = false;
        });
};

const openTaskLog = (taskID: string) => {
    taskLogRef.value.openWithTaskID(taskID);
};

const buttons = [
    {
        label: i18n.global.t('menu.terminal'),
        disabled: (row: Container.ContainerInfo) => {
            return row.state !== 'running' || !isAdminOrNodeAdmin.value;
        },
        click: (row: Container.ContainerInfo) => {
            onTerminal(row);
        },
    },
    {
        label: i18n.global.t('commons.button.log'),
        click: (row: Container.ContainerInfo) => {
            dialogContainerLogRef.value!.acceptParams({ containerID: row.containerID, container: row.name });
        },
    },
    {
        label: i18n.global.t('home.dir'),
        permission: true,
        disabled: (row: Container.ContainerInfo) => {
            return row.state !== 'running';
        },
        click: (row: Container.ContainerInfo) => {
            onOpenFileBrowser(row);
        },
    },
    {
        label: i18n.global.t('commons.button.edit'),
        permission: true,
        click: (row: Container.ContainerInfo) => {
            onContainerOperate(row.name);
        },
    },
    {
        label: i18n.global.t('commons.button.upgrade'),
        permission: true,
        dot: (row: Container.ContainerInfo) => Boolean(row.hasUpdate),
        click: (row: Container.ContainerInfo) => {
            dialogUpgradeRef.value!.acceptParams(row);
        },
    },
    {
        label: i18n.global.t('commons.button.backup'),
        permission: true,
        click: (row: Container.ContainerInfo) => {
            onBackup(row);
        },
    },
    {
        label: i18n.global.t('menu.monitor'),
        disabled: (row: Container.ContainerInfo) => {
            return row.state !== 'running';
        },
        click: (row: Container.ContainerInfo) => {
            onMonitor(row);
        },
    },
    {
        label: i18n.global.t('container.rename'),
        permission: true,
        click: (row: Container.ContainerInfo) => {
            dialogRenameRef.value!.acceptParams({ container: row.name });
        },
        disabled: (row: any) => {
            return row.isFromCompose;
        },
    },
    {
        label: i18n.global.t('container.makeImage'),
        permission: true,
        click: (row: Container.ContainerInfo) => {
            dialogCommitRef.value!.acceptParams({ containerID: row.containerID, containerName: row.name });
        },
        disabled: (row: any) => {
            return checkStatus('commit', row);
        },
    },
    {
        label: i18n.global.t('commons.button.delete'),
        permission: true,
        click: (row: Container.ContainerInfo) => {
            onOperate('remove', row);
        },
        disabled: (row: any) => {
            return checkStatus('remove', row);
        },
    },
];
</script>

<style scoped lang="scss">
.tagMargin {
    margin-top: 2px;
}
.container-port-list,
.container-port-dialog {
    display: flex;
    justify-content: flex-start;
    gap: 6px;
    flex-wrap: wrap;
}
.container-port-empty {
    min-height: 24px;
}
.container-port-list {
    width: 100%;
    text-align: left;

    :deep(.el-button) {
        max-width: calc(50% - 3px);
        min-width: 0;
    }

    :deep(.el-button > span) {
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }

    :deep(.el-button + .el-button) {
        margin-left: 0;
    }

    &:not(.is-card) {
        flex-direction: column;
        align-items: flex-start;

        :deep(.el-button) {
            max-width: 100%;
        }
    }
}
.container-port-dialog-filters {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 12px;

    .el-input {
        flex: 1;
    }
}
.container-port-dialog {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;
    text-align: left;

    :deep(.el-button) {
        width: 100%;
        margin-left: 0;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }
}
.tag-button {
    margin-top: -5px;
    margin-right: 10px;
    &.no-active {
        background: none;
        border: none;
    }
}
.button-cell {
    width: 100%;
    max-width: 150px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}
.container-pin-button {
    opacity: 0.72;
    transition: opacity 0.2s;

    &:hover,
    &:focus-visible {
        opacity: 1;
    }

    &.is-pinned {
        opacity: 1;
    }

    :deep(.container-pin-icon) {
        width: 1em;
        height: 1em;
        padding: 0;
        vertical-align: middle;
    }
}
</style>
