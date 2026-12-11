<template>
    <div v-loading="loading">
        <docker-status
            v-model:isActive="isActive"
            v-model:isExist="isExist"
            v-model:loading="loading"
            @search="search(true)"
        />

        <LayoutContent v-if="isExist" :title="$t('container.compose', 2)" :class="{ mask: !isActive }">
            <template #leftToolBar>
                <el-button v-permission type="primary" @click="onOpenDialog()">
                    {{ $t('commons.button.create') }}
                </el-button>
                <el-button v-permission type="primary" plain @click="onImportCompose()">
                    {{ $t('commons.button.import') }}
                </el-button>
            </template>
            <template #rightToolBar>
                <TableSearch @search="search()" v-model:searchName="searchName" />
                <el-select
                    v-model="composeSort"
                    class="!w-40"
                    clearable
                    value-on-clear=""
                    :aria-label="$t('app.sortMode')"
                    :placeholder="$t('app.sortMode')"
                    @change="search()"
                >
                    <template v-for="(label, field) in composeSortFields" :key="field">
                        <el-option :label="$t(label) + ' ↑'" :value="`${field}:ascending`" />
                        <el-option :label="$t(label) + ' ↓'" :value="`${field}:descending`" />
                    </template>
                </el-select>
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
            </template>
            <template #main>
                <el-row v-if="data.length > 0 || isOnCreate" :gutter="20" class="row-box">
                    <el-col :xs="24" :sm="24" :md="8" :lg="8" :xl="6">
                        <el-card>
                            <el-table
                                :max-height="loadTableHeight()"
                                :show-header="false"
                                @row-click="(row) => loadDetail(row)"
                                :data="data"
                            >
                                <el-table-column prop="name">
                                    <template #default="{ row }">
                                        <div
                                            class="compose-item"
                                            :class="{ 'is-active': currentCompose?.name === row.name && !isOnCreate }"
                                        >
                                            <div class="font-medium text-base compose-title">
                                                <span class="compose-title__name">{{ row.name }}</span>
                                                <el-tooltip
                                                    v-if="!row.composeFileExists"
                                                    :content="$t('container.composeFileMissing')"
                                                >
                                                    <el-button link icon="WarningFilled" @click.stop>
                                                        <WarningFilled />
                                                    </el-button>
                                                </el-tooltip>
                                                <el-tooltip
                                                    :content="
                                                        row.isPinned
                                                            ? $t('commons.table.unpin')
                                                            : $t('commons.table.pin')
                                                    "
                                                >
                                                    <el-button
                                                        class="compose-pin-button"
                                                        :class="{ 'is-pinned': row.isPinned }"
                                                        link
                                                        :type="row.isPinned ? 'warning' : 'info'"
                                                        v-permission
                                                        @click.stop="changePinned(row)"
                                                    >
                                                        <svg-icon iconName="p-pushpin" className="compose-pin-icon" />
                                                    </el-button>
                                                </el-tooltip>
                                            </div>
                                            <div class="mb-1">
                                                <el-text class="w-12" link size="small" type="info">
                                                    {{ loadFrom(row) }}
                                                </el-text>
                                                <el-divider direction="vertical" />
                                                <el-text link size="small" type="info" class="ml-2">
                                                    {{ row.createdAt }}
                                                </el-text>
                                                <el-divider direction="vertical" />
                                                <el-text
                                                    link
                                                    v-if="row.containerCount === 0"
                                                    type="danger"
                                                    size="small"
                                                >
                                                    {{ $t('container.exited') }}
                                                </el-text>
                                                <el-text
                                                    link
                                                    v-else
                                                    :type="
                                                        row.containerCount === row.runningCount ? 'success' : 'warning'
                                                    "
                                                    size="small"
                                                >
                                                    {{
                                                        $t('container.running', [row.runningCount, row.containerCount])
                                                    }}
                                                </el-text>
                                            </div>
                                            <div class="compose-actions" @click.stop>
                                                <el-dropdown placement="bottom">
                                                    <Status
                                                        v-permission
                                                        :status="getComposeStatus(row)"
                                                        :operate="true"
                                                    />
                                                    <template #dropdown>
                                                        <el-dropdown-menu>
                                                            <el-dropdown-item
                                                                :disabled="
                                                                    row.containerCount === row.runningCount &&
                                                                    row.runningCount > 0
                                                                "
                                                                @click="handleComposeOperate('up', row)"
                                                            >
                                                                {{ $t('commons.operate.start') }}
                                                            </el-dropdown-item>
                                                            <el-dropdown-item
                                                                :disabled="row.runningCount === 0"
                                                                @click="handleComposeOperate('stop', row)"
                                                            >
                                                                {{ $t('commons.operate.stop') }}
                                                            </el-dropdown-item>
                                                            <el-dropdown-item
                                                                @click="handleComposeOperate('restart', row)"
                                                            >
                                                                {{ $t('commons.button.restart') }}
                                                            </el-dropdown-item>
                                                            <el-dropdown-item
                                                                @click="handleComposeOperate('rebuild', row)"
                                                            >
                                                                {{ $t('commons.operate.rebuild') }}
                                                            </el-dropdown-item>
                                                        </el-dropdown-menu>
                                                    </template>
                                                </el-dropdown>
                                                <el-button
                                                    v-permission:view="'host_file_view'"
                                                    plain
                                                    round
                                                    size="small"
                                                    class="round-btn ml-3"
                                                    :disabled="!row?.workdir"
                                                    @click="openComposeFolder(row)"
                                                >
                                                    {{ $t('home.dir') }}
                                                </el-button>
                                                <el-button
                                                    plain
                                                    round
                                                    size="small"
                                                    class="round-btn"
                                                    v-permission
                                                    @click="onBackupList(row)"
                                                >
                                                    {{ $t('commons.button.backup') }}
                                                </el-button>
                                                <el-button
                                                    plain
                                                    round
                                                    size="small"
                                                    class="round-btn"
                                                    v-permission
                                                    @click="onDelete(row)"
                                                >
                                                    {{ $t('commons.operate.delete') }}
                                                </el-button>
                                            </div>
                                        </div>
                                    </template>
                                </el-table-column>
                            </el-table>
                        </el-card>
                    </el-col>
                    <el-col :xs="24" :sm="24" :md="16" :lg="16" :xl="18">
                        <el-card v-if="currentCompose && !isOnCreate" v-loading="detailLoading">
                            <div class="flex items-center justify-between">
                                <div class="flex items-center gap-2.5">
                                    <span class="text-base font-medium">{{ currentCompose.name }}</span>
                                    <el-tag size="small" effect="plain" round>
                                        {{ loadFrom(currentCompose) }}
                                    </el-tag>
                                    <el-divider direction="vertical" />
                                    <el-text size="small" type="info">{{ currentCompose.createdAt }}</el-text>
                                </div>
                                <el-tag v-if="currentCompose.containerCount === 0" type="danger" effect="light" round>
                                    {{ $t('container.exited') }}
                                </el-tag>
                                <el-tag
                                    v-else
                                    :type="
                                        currentCompose.containerCount === currentCompose.runningCount
                                            ? 'success'
                                            : 'warning'
                                    "
                                    effect="light"
                                    round
                                >
                                    {{
                                        $t('container.running', [
                                            currentCompose.runningCount,
                                            currentCompose.containerCount,
                                        ])
                                    }}
                                </el-tag>
                            </div>

                            <el-divider class="!my-3" />

                            <el-table
                                :tooltip-options="TABLE_OVERFLOW_TOOLTIP_OPTIONS"
                                v-if="composeContainers.length > 0"
                                :data="tableData"
                                size="small"
                                max-height="230"
                                stripe
                                class="compose-container-table"
                            >
                                <el-table-column
                                    :label="$t('commons.table.name')"
                                    prop="name"
                                    show-overflow-tooltip
                                    fixed="left"
                                >
                                    <template #default="{ row }">
                                        <el-text type="primary" class="cursor-pointer" @click="onInspectContainer(row)">
                                            {{ row.name }}
                                        </el-text>
                                    </template>
                                </el-table-column>
                                <el-table-column :label="$t('commons.table.status')" prop="state" width="120">
                                    <template #default="{ row }">
                                        <Status :key="row.state" :status="row.state"></Status>
                                    </template>
                                </el-table-column>
                                <el-table-column :label="$t('container.source')" show-overflow-tooltip prop="resource">
                                    <template #default="{ row }">
                                        <div v-if="row.hasLoad">
                                            <div class="source-font">CPU: {{ row.cpuPercent.toFixed(2) }}%</div>
                                            <div class="float-left source-font">
                                                {{ $t('monitor.memory') }}: {{ row.memoryPercent.toFixed(2) }}%
                                            </div>
                                            <el-popover placement="right" width="500px" class="float-right">
                                                <template #reference>
                                                    <svg-icon
                                                        iconName="p-xiangqing"
                                                        className="resource-detail-icon"
                                                    ></svg-icon>
                                                </template>
                                                <template #default>
                                                    <el-descriptions
                                                        direction="vertical"
                                                        border
                                                        :column="3"
                                                        size="small"
                                                    >
                                                        <el-descriptions-item :label="$t('container.cpuUsage')">
                                                            {{ computeCPU(row.cpuTotalUsage) }}
                                                        </el-descriptions-item>
                                                        <el-descriptions-item :label="$t('container.cpuTotal')">
                                                            {{ computeCPU(row.systemUsage) }}
                                                        </el-descriptions-item>
                                                        <el-descriptions-item :label="$t('container.core')">
                                                            {{ row.percpuUsage }}
                                                        </el-descriptions-item>

                                                        <el-descriptions-item :label="$t('container.memUsage')">
                                                            {{ computeSizeForDocker(row.memoryUsage) }}
                                                        </el-descriptions-item>
                                                        <el-descriptions-item :label="$t('container.memCache')">
                                                            {{ computeSizeForDocker(row.memoryCache) }}
                                                        </el-descriptions-item>
                                                        <el-descriptions-item :label="$t('container.memTotal')">
                                                            {{ computeSizeForDocker(row.memoryLimit) }}
                                                        </el-descriptions-item>
                                                        <el-descriptions-item v-if="row.hasLoadSize">
                                                            <template #label>
                                                                {{ $t('container.sizeRw') }}
                                                                <el-tooltip :content="$t('container.sizeRwHelper')">
                                                                    <el-icon class="icon-item"><InfoFilled /></el-icon>
                                                                </el-tooltip>
                                                            </template>
                                                            {{ computeSize2(row.sizeRw) }}
                                                        </el-descriptions-item>
                                                        <el-descriptions-item
                                                            :label="$t('container.sizeRootFs')"
                                                            v-if="row.hasLoadSize"
                                                        >
                                                            <template #label>
                                                                {{ $t('container.sizeRootFs') }}
                                                                <el-tooltip :content="$t('container.sizeRootFsHelper')">
                                                                    <el-icon class="icon-item"><InfoFilled /></el-icon>
                                                                </el-tooltip>
                                                            </template>
                                                            {{ computeSize2(row.sizeRootFs) }}
                                                        </el-descriptions-item>
                                                    </el-descriptions>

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
                                            </el-popover>
                                        </div>
                                        <div v-if="!row.hasLoad">
                                            <el-button link loading></el-button>
                                        </div>
                                    </template>
                                </el-table-column>
                                <el-table-column :label="$t('commons.table.operate')" width="160">
                                    <template #default="{ row }">
                                        <el-button
                                            type="primary"
                                            link
                                            :disabled="!isAdminOrNodeAdmin"
                                            @click="onOpenTerminal(row)"
                                        >
                                            {{ $t('menu.terminal') }}
                                        </el-button>
                                        <el-button type="primary" link @click="onOpenLog(row)">
                                            {{ $t('commons.button.log') }}
                                        </el-button>
                                    </template>
                                </el-table-column>
                            </el-table>

                            <el-divider v-if="composeContainers.length > 0" class="!my-2" />

                            <div class="flex items-center justify-between mb-2">
                                <el-radio-group v-model="showType">
                                    <el-radio-button value="compose">{{ $t('container.compose') }}</el-radio-button>
                                    <el-radio-button value="log">{{ $t('commons.button.log') }}</el-radio-button>
                                    <el-radio-button value="env">{{ $t('container.env') }}</el-radio-button>
                                </el-radio-group>
                                <el-button
                                    v-if="showType !== 'log' && !(showType === 'env' && isAppStoreCompose)"
                                    v-permission
                                    type="primary"
                                    :disabled="detailLoading || !composeContent"
                                    @click="onSubmitEdit"
                                >
                                    {{ $t('commons.button.save') }}
                                </el-button>
                            </div>
                            <el-select
                                class="p-w-300 mb-2"
                                v-model="currentYamlPath"
                                @change="changeYaml"
                                v-if="currentCompose.path.indexOf(',') !== -1"
                            >
                                <template #prefix>{{ $t('container.composeFile') }}</template>
                                <el-option
                                    v-for="item in currentCompose.path.split(',')"
                                    :key="item"
                                    :value="item"
                                    :label="item.split('/').pop()"
                                />
                            </el-select>
                            <div v-show="showType === 'compose'">
                                <el-alert
                                    v-if="!currentCompose.composeFileExists"
                                    :title="$t('container.composeFileMissing')"
                                    type="warning"
                                    :closable="false"
                                    show-icon
                                />
                                <CodemirrorPro
                                    v-else
                                    v-model="composeContent"
                                    mode="yaml"
                                    :heightDiff="475"
                                    :placeholder="$t('container.composeContentPlaceholder')"
                                />
                            </div>

                            <div v-show="showType === 'log'">
                                <el-alert
                                    v-if="!currentCompose.composeFileExists"
                                    :title="$t('container.composeFileMissing')"
                                    type="warning"
                                    :closable="false"
                                    show-icon
                                />
                                <ContainerLog
                                    v-else
                                    :key="currentCompose.path"
                                    :compose="currentCompose.path"
                                    :resource="currentCompose.name"
                                    :highlightDiff="450"
                                    :defaultFollow="true"
                                />
                            </div>

                            <div v-show="showType === 'env'">
                                <el-input
                                    placeholder="key=value"
                                    type="textarea"
                                    :rows="18"
                                    :readonly="isAppStoreCompose"
                                    v-model="env"
                                />
                                <span v-if="isAppStoreCompose" class="input-help">
                                    {{ $t('container.composeEnvHelper2') }}
                                </span>
                            </div>
                        </el-card>
                        <el-card v-else>
                            <el-form
                                ref="formRef"
                                @submit.prevent
                                label-position="top"
                                :model="form"
                                :rules="rules"
                                v-loading="detailLoading"
                            >
                                <el-form-item :label="$t('app.source')">
                                    <el-radio-group v-model="form.from" @change="onEdit('form')">
                                        <el-radio value="edit">{{ $t('commons.button.edit') }}</el-radio>
                                        <el-radio value="path">{{ $t('container.pathSelect') }}</el-radio>
                                        <el-radio value="template">{{ $t('container.composeTemplate') }}</el-radio>
                                    </el-radio-group>
                                </el-form-item>
                                <el-form-item v-if="form.from === 'path'" prop="path">
                                    <el-input
                                        @change="loadDir(form.path)"
                                        :placeholder="$t('commons.example') + '/tmp/docker-compose.yml'"
                                        v-model="form.path"
                                    >
                                        <template #prepend>
                                            <el-button icon="Folder" @click="fileRef.acceptParams({ dir: false })" />
                                        </template>
                                    </el-input>
                                </el-form-item>
                                <el-form-item v-if="form.from === 'template'" prop="template">
                                    <el-select v-model="form.template" @change="onEdit('template')">
                                        <template #prefix>{{ $t('container.template') }}</template>
                                        <el-option
                                            v-for="item in templateOptions"
                                            :key="item.id"
                                            :value="item.id"
                                            :label="item.name"
                                        />
                                    </el-select>
                                </el-form-item>
                                <el-form-item v-if="form.from === 'edit' || form.from === 'template'" prop="dirName">
                                    <el-input @input="changePath" @change="onEdit('')" v-model.trim="form.dirName">
                                        <template #prefix>
                                            <span style="margin-right: 8px">{{ $t('commons.table.name') }}</span>
                                        </template>
                                    </el-input>
                                    <span class="input-help">
                                        {{ $t('container.composePathHelper', [composeFile, form.dirName]) }}
                                    </span>
                                </el-form-item>
                                <el-form-item v-if="form.from === 'path'" prop="name">
                                    <el-input v-model.trim="form.name">
                                        <template #prefix>
                                            <span style="margin-right: 8px">{{ $t('commons.table.name') }}</span>
                                        </template>
                                    </el-input>
                                    <span class="input-help">
                                        {{ $t('container.composeNamePriorityHelper') }}
                                    </span>
                                </el-form-item>
                                <el-form-item>
                                    <div v-if="form.from === 'edit' || form.from === 'template'" class="w-full">
                                        <CodemirrorPro
                                            v-model="form.file"
                                            :placeholder="$t('container.composeContentPlaceholder')"
                                            mode="yaml"
                                            :heightDiff="400"
                                        ></CodemirrorPro>
                                    </div>
                                </el-form-item>
                                <span class="envTitle">{{ $t('container.env') }}</span>
                                <el-input placeholder="key=value" type="textarea" :rows="3" v-model="form.env" />
                                <span class="envTitle">{{ $t('commons.button.set') }}</span>
                                <el-form-item>
                                    <el-checkbox v-model="form.forcePull" :label="$t('container.forcePull')" />
                                    <span class="input-help">{{ $t('container.forcePullHelper') }}</span>
                                </el-form-item>
                            </el-form>

                            <el-button v-permission type="primary" class="mt-2" @click="onSubmit(formRef)">
                                {{ $t('commons.button.save') }}
                            </el-button>
                        </el-card>
                    </el-col>
                </el-row>
                <el-empty v-else :description="$t('commons.msg.noneData')" />
            </template>
        </LayoutContent>

        <TaskLog ref="taskLogRef" width="70%" @close="search(true)">
            <template #task-footer>
                <el-button @click="handleClose">{{ $t('commons.table.backToList') }}</el-button>
                <el-button type="primary" @click="closeTask">{{ $t('commons.table.keepEdit') }}</el-button>
            </template>
        </TaskLog>
        <DialogPro
            v-model="operateDialogVisible"
            :title="$t('commons.operate.' + pendingOperation)"
            size="small"
            :show-close="!operateLoading"
        >
            <div>
                {{
                    $t('container.composeOperatorHelper', [
                        operateTarget.name,
                        $t('commons.operate.' + pendingOperation),
                    ])
                }}
            </div>
            <div class="mt-4">
                <el-checkbox v-model="operateForcePull" :disabled="operateLoading">
                    {{ $t('container.forcePull') }}
                </el-checkbox>
                <span class="input-help">{{ $t('container.forcePullHelper') }}</span>
            </div>
            <template #footer>
                <el-button :disabled="operateLoading" @click="operateDialogVisible = false">
                    {{ $t('commons.button.cancel') }}
                </el-button>
                <el-button type="primary" :loading="operateLoading" @click="submitComposeOperate">
                    {{ $t('commons.button.confirm') }}
                </el-button>
            </template>
        </DialogPro>
        <FileList ref="fileRef" @choose="loadDir" />
        <DeleteDialog @search="search(true)" ref="dialogDelRef" />
        <ContainerInspectDialog ref="containerInspectRef" />
        <TerminalDialog ref="terminalDialogRef" />
        <ContainerLogDialog ref="containerLogDialogRef" :highlightDiff="210" />
        <Backups ref="dialogBackupRef" @close="search(true)" />
        <Uploads ref="uploadRef" @close="search(true)" />
    </div>
</template>

<script lang="ts" setup>
import { TABLE_OVERFLOW_TOOLTIP_OPTIONS } from '@/components/table/shared';
import { useSearchState } from '@/utils/search-reset';
import { computed, h, ref } from 'vue';
import CodemirrorPro from '@/components/codemirror-pro/index.vue';
import ContainerLog from '@/components/log/container/index.vue';
import TaskLog from '@/components/log/task/index.vue';
import FileList from '@/components/file-list/index.vue';
import ContainerInspectDialog from '@/views/container/container/inspect/index.vue';
import TerminalDialog from '@/views/container/container/terminal/index.vue';
import ContainerLogDialog from '@/components/log/container-drawer/index.vue';
import DeleteDialog from '@/views/container/compose/delete/index.vue';
import Backups from '@/components/backup/index.vue';
import Uploads from '@/components/upload/index.vue';
import {
    composeOperate,
    composePin,
    composeUpdate,
    containerItemStats,
    containerListStats,
    inspect,
    listComposeTemplate,
    loadComposeEnv,
    searchCompose,
    testCompose,
    upCompose,
} from '@/api/modules/container';
import DockerStatus from '@/views/container/docker-status/index.vue';
import i18n from '@/lang';
import { Container } from '@/api/interface/container';
import { routerToFileWithPath } from '@/utils/router';
import { MsgError, MsgSuccess } from '@/utils/message';
import { computeCPU, computeSize2, computeSizeForDocker } from '@/utils/size';
import { newUUID } from '@/utils/id';
import { Rules } from '@/global/form-rules';
import { loadBaseDir } from '@/api/modules/setting';
import { ElCheckbox, ElForm } from 'element-plus';
import { useGlobalStore } from '@/composables/useGlobalStore';

const { currentNode, isAdminOrNodeAdmin } = useGlobalStore();

const data = ref<any[]>([]);
const loading = ref(false);
const detailLoading = ref(false);
const currentCompose = ref<Container.ComposeInfo | null>(null);
const currentYamlPath = ref('');
const composeContainers = ref([]);
const composeContent = ref('');

const dialogDelRef = ref();
const containerInspectRef = ref();
const terminalDialogRef = ref();
const containerLogDialogRef = ref();
const dialogBackupRef = ref();
const uploadRef = ref();

const searchName = ref('');
useSearchState('container/compose/index', { search: searchName }, { onRevisit: () => search() });
const composeSort = ref('');
const composeSortFields = {
    name: 'commons.table.name',
    createdAt: 'commons.table.createdAt',
    state: 'commons.table.status',
};
const includeAppStore = ref(localStorage.getItem('includeAppStore') !== 'false');
const showType = ref('compose');
const containerStats = ref<any[]>([]);
const env = ref();

const isOnCreate = ref();
const oldFrom = ref('edit');
const templateOptions = ref();
const baseDir = ref();
const composeFile = ref();
const taskLogRef = ref();
const fileRef = ref();
type FormInstance = InstanceType<typeof ElForm>;
const formRef = ref<FormInstance>();
const form = reactive({
    taskID: '',
    name: '',
    dirName: '',
    from: 'edit',
    path: '',
    file: '',
    template: null as number,
    env: '',
    forcePull: false,
});
const optionalComposeNameRule = {
    validator: (_rule: unknown, value: string, callback: (error?: Error) => void) => {
        if (!value || /^[a-z0-9][a-z0-9_-]{0,255}$/.test(value)) {
            callback();
            return;
        }
        callback(new Error(i18n.global.t('commons.rule.composeName')));
    },
    trigger: 'blur',
};
const rules = computed(() => ({
    name: [optionalComposeNameRule],
    dirName: [Rules.requiredInput, Rules.composeName],
    path: [Rules.requiredInput],
    template: [Rules.requiredSelect],
}));

const isActive = ref(false);
const isExist = ref(false);
const isAppStoreCompose = computed(() => currentCompose.value?.createdBy === 'Apps');

const tableData = computed(() => {
    return composeContainers.value.map((container) => {
        const stats = containerStats.value.find((s) => s.containerID === container.containerID);
        return {
            ...container,
            hasLoad: container.state !== 'running' || !!stats,
            cpuPercent: stats?.cpuPercent || 0,
            memoryPercent: stats?.memoryPercent || 0,
            cpuTotalUsage: stats?.cpuTotalUsage || 0,
            systemUsage: stats?.systemUsage || 0,
            percpuUsage: stats?.percpuUsage || 0,
            memoryCache: stats?.memoryCache || 0,
            memoryUsage: stats?.memoryUsage || 0,
            memoryLimit: stats?.memoryLimit || 0,
            sizeRw: stats?.sizeRw || 0,
            sizeRootFs: stats?.sizeRootFs || 0,
        };
    });
});

const loadFrom = (row: any) => {
    switch (row.createdBy) {
        case '1Panel':
            return '1Panel';
        case 'Apps':
            return i18n.global.t('menu.apps');
        default:
            return i18n.global.t('commons.table.local');
    }
};

const getComposeStatus = (row: { containerCount: number; runningCount: number }) => {
    if (row.runningCount === 0) {
        return 'exited';
    }
    if (row.containerCount === row.runningCount) {
        return 'running';
    }
    return 'partial';
};

const loadTableHeight = () => {
    if (currentCompose.value?.createdBy === '1Panel') {
        return `calc(100vh - 120px)`;
    } else {
        return `calc(100vh - 240px)`;
    }
};

const composeSearchParams = () => {
    const [orderBy = '', order = ''] = composeSort.value.split(':');
    return {
        info: searchName.value,
        page: 1,
        pageSize: 100,
        excludeAppStore: !includeAppStore.value,
        orderBy,
        order,
    };
};

let listRequestId = 0;
let searching = false;
let refreshing = false;
let detailVersion = 0;
let selectionVersion = 0;
let yamlVersion = 0;
let yamlBaseline = { content: '' };
type DetailRefresh = { selection: number; yaml?: number };
let pendingRefresh: DetailRefresh | undefined;

const applyComposeList = (items: Container.ComposeInfo[], selectFirst = false) => {
    data.value = items;
    const refresh = pendingRefresh;
    pendingRefresh = undefined;
    const refreshCurrent = refresh?.selection === selectionVersion;
    if (!selectFirst && !refreshCurrent) {
        return;
    }
    const row = selectFirst ? items[0] : items.find((item) => item.name === currentCompose.value?.name);
    if (row) {
        loadDetail(row, !selectFirst && refresh?.yaml !== yamlVersion);
    }
};

const refresh = async () => {
    if (!isActive.value || !isExist.value || searching || refreshing) {
        return;
    }
    const requestId = listRequestId;
    refreshing = true;
    try {
        const res = await searchCompose(composeSearchParams());
        if (requestId === listRequestId) {
            applyComposeList(res.data.items || []);
        }
    } finally {
        refreshing = false;
    }
};

const search = async (withRefreshDetail = false, refreshDetail?: DetailRefresh) => {
    if (!isActive.value || !isExist.value) {
        return;
    }
    const requestId = ++listRequestId;
    const version = detailVersion;
    if (refreshDetail?.selection === selectionVersion && currentCompose.value && !isOnCreate.value) {
        if (pendingRefresh?.selection !== selectionVersion || pendingRefresh.yaml === yamlVersion) {
            pendingRefresh = refreshDetail;
        }
    }
    searching = true;
    loading.value = true;
    try {
        localStorage.setItem('includeAppStore', includeAppStore.value ? 'true' : 'false');
        const res = await searchCompose(composeSearchParams());
        if (requestId !== listRequestId) {
            return;
        }
        applyComposeList(res.data.items || [], withRefreshDetail && version === detailVersion);
    } finally {
        if (requestId === listRequestId) {
            searching = false;
            loading.value = false;
        }
    }
};

const searchWithAppShow = (item: boolean) => {
    includeAppStore.value = item;
    search();
};

const changePinned = async (row: Container.ComposeInfo) => {
    await composePin({
        name: row.name,
        isPinned: !row.isPinned,
    });
    await search(true);
    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
};

const loadDetail = async (row: Container.ComposeInfo, protectDraft = false) => {
    const isSelected = !isOnCreate.value && currentCompose.value?.name === row.name;
    if (!isSelected) selectionVersion++;
    form.forcePull = false;
    isOnCreate.value = false;
    detailLoading.value = true;
    currentCompose.value = row;
    const paths = row.path.split(',');
    const keepPath = isSelected && paths.includes(currentYamlPath.value);
    if (!keepPath) {
        currentYamlPath.value = paths[0];
        yamlVersion++;
    }
    env.value = row.env || '';
    composeContainers.value = row.containers || [];
    inspectCompose(row.name, currentYamlPath.value, protectDraft && keepPath && row.composeFileExists);
};

const changeYaml = () => {
    yamlVersion++;
    inspectCompose(currentCompose.value.name, currentYamlPath.value);
};

const inspectCompose = async (name: string, detailPath: string, protectDraft = false) => {
    const version = ++detailVersion;
    if (!protectDraft) {
        composeContent.value = '';
        yamlBaseline = { content: '' };
    }
    if (!currentCompose.value?.composeFileExists || (protectDraft && composeContent.value !== yamlBaseline.content)) {
        loadContainerStats(version);
        detailLoading.value = false;
        return;
    }
    detailLoading.value = true;
    await inspect({ id: name, type: 'compose', detail: detailPath })
        .then((res) => {
            if (version !== detailVersion) {
                return;
            }
            if (!protectDraft || composeContent.value === yamlBaseline.content) {
                composeContent.value = res.data;
            }
            yamlBaseline = { content: res.data };
        })
        .finally(() => {
            if (version !== detailVersion) {
                return;
            }
            loadContainerStats(version);
            detailLoading.value = false;
        });
};

const loadContainerStats = async (version: number) => {
    const ids = composeContainers.value.filter((item) => item.state === 'running').map((item) => item.containerID);
    if (!ids.length) {
        containerStats.value = [];
        return;
    }
    try {
        const res = await containerListStats(undefined, ids);
        if (version === detailVersion) containerStats.value = res.data || [];
    } catch {
        if (version === detailVersion) containerStats.value = [];
    }
};

const onOpenDialog = async () => {
    selectionVersion++;
    detailVersion++;
    detailLoading.value = false;
    isOnCreate.value = true;
    loadTemplates();
    form.name = '';
    form.dirName = '';
    form.from = 'edit';
    form.path = '';
    form.file = '';
    form.template = null;
    form.env = '';
    form.forcePull = false;
    loadPath();
    loadTemplates();
};
const onEdit = (item: string) => {
    if (item === 'template') {
        changeTemplate();
    }
    if (item === 'form') {
        changeFrom();
    }
};
const changeTemplate = () => {
    for (const item of templateOptions.value) {
        if (form.template === item.id) {
            form.file = item.content;
            break;
        }
    }
};
const changeFrom = () => {
    if ((oldFrom.value === 'edit' || oldFrom.value === 'template') && form.file) {
        ElMessageBox.confirm(i18n.global.t('container.fromChangeHelper'), i18n.global.t('app.source'), {
            confirmButtonText: i18n.global.t('commons.button.confirm'),
            cancelButtonText: i18n.global.t('commons.button.cancel'),
            type: 'info',
        })
            .then(() => {
                if (oldFrom.value === 'template') {
                    form.template = null;
                    form.file = '';
                }
                if (oldFrom.value === 'edit') {
                    form.file = '';
                }
                oldFrom.value = form.from;
            })
            .catch(() => {
                form.from = oldFrom.value;
            });
    } else {
        oldFrom.value = form.from;
    }
};
const loadTemplates = async () => {
    const res = await listComposeTemplate();
    templateOptions.value = res.data;
};
const loadPath = async () => {
    const pathRes = await loadBaseDir();
    baseDir.value = pathRes.data;
    changePath();
};
const changePath = async () => {
    composeFile.value = baseDir.value + '/docker/compose/' + form.dirName;
};
const loadDir = async (path: string) => {
    form.path = path;
    await loadComposeEnv(path).then((res) => {
        form.env = res.data || '';
    });
};
const handleClose = () => {
    search(true);
    taskLogRef.value?.handleClose();
};
const closeTask = () => {
    taskLogRef.value?.handleClose();
};

const onDelete = (row: any) => {
    dialogDelRef.value.acceptParams({
        name: row.name,
        path: row.path,
    });
};

const onBackupList = (row: Container.ComposeInfo) => {
    dialogBackupRef.value?.acceptParams({
        type: 'compose',
        name: row.name,
        detailName: '',
        node: currentNode.value,
    });
};

const onImportCompose = () => {
    uploadRef.value?.acceptParams({
        type: 'compose',
        name: '',
        detailName: '',
        remark: '.tar.gz',
        node: currentNode.value,
    });
};

const operateDialogVisible = ref(false);
const operateLoading = ref(false);
const pendingOperation = ref<'up' | 'stop' | 'restart' | 'rebuild'>('rebuild');
const operateTarget = ref({ name: '', path: '' });
const operateForcePull = ref(false);

const handleComposeOperate = (operation: 'up' | 'stop' | 'restart' | 'rebuild', row: any) => {
    if (operateLoading.value) return;
    pendingOperation.value = operation;
    operateTarget.value = { name: row.name, path: row.path };
    operateForcePull.value = false;
    if (operation === 'rebuild') {
        operateDialogVisible.value = true;
        return;
    }
    ElMessageBox.confirm(
        i18n.global.t('container.composeOperatorHelper', [row.name, i18n.global.t('commons.operate.' + operation)]),
        i18n.global.t('commons.operate.' + operation),
        {
            confirmButtonText: i18n.global.t('commons.button.confirm'),
            cancelButtonText: i18n.global.t('commons.button.cancel'),
            type: 'info',
        },
    )
        .then(() => submitComposeOperate())
        .catch(() => {});
};

const submitComposeOperate = async () => {
    if (operateLoading.value) return;
    operateLoading.value = true;
    const refreshDetail = { selection: selectionVersion, yaml: yamlVersion };
    const taskID = pendingOperation.value === 'rebuild' && operateForcePull.value ? newUUID() : undefined;
    try {
        await composeOperate({
            taskID,
            name: operateTarget.value.name,
            path: operateTarget.value.path,
            operation: pendingOperation.value,
            withFile: false,
            force: false,
            forcePull: pendingOperation.value === 'rebuild' && operateForcePull.value,
        });
        operateDialogVisible.value = false;
        if (taskID) {
            openTaskLog(taskID);
            return;
        }
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        await search(false, refreshDetail);
    } finally {
        operateLoading.value = false;
    }
};

const loadSize = async (row: any) => {
    containerItemStats(row.containerID).then((res) => {
        row.sizeRw = res.data.sizeRw || 0;
        row.sizeRootFs = res.data.sizeRootFs || 0;
        row.hasLoadSize = true;
    });
};

const onSubmitEdit = async () => {
    const forcePull = ref(false);
    try {
        await ElMessageBox({
            title: i18n.global.t('commons.button.save'),
            message: h('div', { class: 'w-full' }, [
                h(
                    ElCheckbox,
                    {
                        onChange: (value: string | number | boolean) => {
                            forcePull.value = Boolean(value);
                        },
                    },
                    {
                        default: () => i18n.global.t('container.forcePull'),
                    },
                ),
                h('div', { class: 'input-help mt-1' }, i18n.global.t('container.forcePullHelper')),
                h('div', { class: 'mt-2 leading-6' }, i18n.global.t('container.updateHelper4')),
            ]),
            showCancelButton: true,
            confirmButtonText: i18n.global.t('commons.button.confirm'),
            cancelButtonText: i18n.global.t('commons.button.cancel'),
            closeOnClickModal: false,
        });
    } catch {
        return;
    }

    const taskID = newUUID();
    const param = {
        taskID: taskID,
        name: currentCompose.value.name,
        path: currentCompose.value.path,
        detailPath: currentYamlPath.value,
        content: composeContent.value,
        createdBy: currentCompose.value.createdBy,
        env: env.value || '',
        forcePull: forcePull.value,
    };
    const refreshDetail = { selection: selectionVersion };
    const baselineAtSubmit = yamlBaseline;
    loading.value = true;
    await composeUpdate(param)
        .then(async () => {
            if (refreshDetail.selection === selectionVersion && baselineAtSubmit === yamlBaseline) {
                yamlBaseline = { content: param.content };
            }
            MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
            openTaskLog(taskID);
            await search(false, refreshDetail);
        })
        .finally(() => {
            loading.value = false;
        });
};

const onSubmit = async (formEl: FormInstance | undefined) => {
    if (!formEl) return;
    formEl.validate(async (valid) => {
        if (!valid) return;
        if ((form.from === 'edit' || form.from === 'template') && form.file.length === 0) {
            MsgError(i18n.global.t('container.contentEmpty'));
            return;
        }
        loading.value = true;
        await testCompose(form)
            .then(async (res) => {
                loading.value = false;
                if (res.data) {
                    form.taskID = newUUID();
                    await upCompose(form);
                    openTaskLog(form.taskID);
                    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
                }
            })
            .catch(() => {
                loading.value = false;
            });
    });
};
const openTaskLog = (taskID: string) => {
    taskLogRef.value.openWithTaskID(taskID);
};

const openComposeFolder = (row: any) => {
    if (row?.workdir) {
        routerToFileWithPath(row.workdir);
    }
};
const onInspectContainer = async (item: any) => {
    if (!item.containerID) {
        return;
    }
    const res = await inspect({ id: item.containerID, type: 'container', detail: '' });
    containerInspectRef.value!.acceptParams({ data: res.data, ports: item.ports || [] });
};
const onOpenTerminal = (row: any) => {
    if (!row.containerID) {
        return;
    }
    const title = i18n.global.t('menu.container') + ' ' + row.name;
    terminalDialogRef.value?.acceptParams({ containerID: row.containerID, title });
};
const onOpenLog = (row: any) => {
    containerLogDialogRef.value?.acceptParams({ container: row.name });
};
</script>

<style scoped lang="scss">
.compose-item {
    cursor: pointer;
}

.compose-title {
    display: flex;
    align-items: center;
    gap: 4px;
    transition: color 0.15s;
}

.compose-title__name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.compose-pin-button {
    flex-shrink: 0;
    margin-left: auto;
    opacity: 0.72;
    transition: opacity 0.2s;

    &:hover,
    &:focus-visible,
    &.is-pinned {
        opacity: 1;
    }

    :deep(.compose-pin-icon) {
        width: 1em;
        height: 1em;
        padding: 0;
        vertical-align: middle;
    }
}

.compose-item.is-active .compose-title {
    color: var(--el-color-primary);
}

.compose-actions {
    opacity: 0;
    max-height: 0;
    overflow: hidden;
    transition:
        opacity 0.2s,
        max-height 0.2s;
}

.compose-item:hover .compose-actions,
.compose-item.is-active .compose-actions {
    opacity: 1;
    max-height: 40px;
}

.resource-detail-icon {
    margin-top: -3px;
    font-size: 6px;
    cursor: pointer;
}
.envTitle {
    font-size: 14px;
    font-weight: 500;
    color: var(--el-text-color-primary);
    margin-top: 12px;
    margin-bottom: 4px;
    display: block;
}
.round-btn {
    padding: 4px 8px;
}
</style>
