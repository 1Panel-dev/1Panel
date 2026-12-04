<template>
    <div>
        <RouterButton
            :buttons="[
                {
                    label: i18n.global.t('menu.website', 2),
                    path: '/websites',
                },
            ]"
        />
        <LayoutContent :title="$t('menu.website', 2)" v-loading="loading">
            <template #app>
                <AppStatus
                    :app-key="'openresty'"
                    @setting="setting"
                    v-model:mask-show="maskShow"
                    v-model:loading="loading"
                    @is-exist="checkExist"
                    ref="appStatusRef"
                ></AppStatus>
            </template>
            <template v-if="!openNginxConfig" #leftToolBar>
                <template v-if="!sortMode">
                    <el-button v-permission type="primary" @click="openCreate" :disabled="disabledConfig">
                        {{ $t('commons.button.create') }}
                    </el-button>
                    <el-button v-permission type="primary" plain @click="enterSortMode" :disabled="disabledConfig">
                        {{ $t('app.sortMode') }}
                    </el-button>
                    <el-button v-permission type="primary" plain @click="openGroup" :disabled="disabledConfig">
                        {{ $t('commons.table.group') }}
                    </el-button>
                    <el-button v-permission type="primary" plain @click="openDefault" :disabled="disabledConfig">
                        {{ $t('website.advancedSettings') }}
                    </el-button>
                </template>
                <template v-else>
                    <el-button type="primary" :loading="sortSaving" :disabled="loading" @click="saveSort">
                        {{ $t('commons.button.save') }}
                    </el-button>
                    <el-button plain :disabled="sortSaving || loading" @click="cancelSort">
                        {{ $t('commons.button.cancel') }}
                    </el-button>
                </template>
            </template>
            <template v-if="!openNginxConfig && !sortMode" #rightToolBar>
                <TableViewSwitch v-model="viewMode" storage-key="website" />
                <el-cascader
                    class="p-w-200"
                    v-model="websiteTypeFilter"
                    :options="websiteTypeOptions"
                    :props="{ checkStrictly: true }"
                    :disabled="disabledConfig"
                    @change="
                        paginationConfig.currentPage = 1;
                        search();
                    "
                />
                <el-select v-model="req.websiteGroupId" @change="search()" class="p-w-200" :disabled="disabledConfig">
                    <template #prefix>{{ $t('commons.table.group') }}</template>
                    <el-option :label="$t('commons.table.all')" :value="0"></el-option>
                    <el-option v-for="item in groups" :key="item.id" :label="item.name" :value="item.id" />
                </el-select>
                <TableSearch @search="search()" v-model:searchName="req.name" :disabled="disabledConfig" />
                <TableRefresh @search="search()" :disabled="disabledConfig" />
                <fu-table-column-select
                    :columns="columns"
                    trigger="hover"
                    :title="$t('commons.table.selectColumn')"
                    popper-class="popper-class"
                    :only-icon="true"
                />
            </template>
            <template v-if="!openNginxConfig" #main>
                <ComplexTable
                    ref="complexTableRef"
                    :selection-context="() => [req.name, req.type, req.runtimeType, req.websiteGroupId]"
                    row-key="id"
                    :cache-pagination="false"
                    :pagination-config="sortMode ? undefined : paginationConfig"
                    :default-sort="tableSort.order ? tableSort : undefined"
                    v-model:view-mode="viewMode"
                    :data="data"
                    @sort-change="changeSort"
                    @search="search()"
                    :class="{ mask: disabledConfig, 'website-card-sort-mode': sortMode }"
                    :heightDiff="310"
                    :columns="columns"
                    localKey="websiteColumn"
                    v-model:selects="selects"
                >
                    <el-table-column type="selection" width="32" :selectable="() => !sortMode" />
                    <el-table-column
                        :label="$t('commons.table.name')"
                        fix
                        prop="primaryDomain"
                        min-width="250px"
                        :sortable="!sortMode"
                        card-type="name"
                    >
                        <template #default="{ row, viewMode: columnViewMode }">
                            <div v-if="columnViewMode === 'card'" class="website-card-domain">
                                <el-text
                                    type="primary"
                                    class="website-card-domain__name cursor-pointer"
                                    @click="openConfig(row.id)"
                                >
                                    {{ row.primaryDomain }}
                                </el-text>
                                <el-tooltip
                                    v-if="row.sslDomainMismatch"
                                    :content="$t('website.sslDomainMismatchWebsite')"
                                    placement="top"
                                >
                                    <el-icon class="ml-1" color="var(--el-color-warning)"><WarningFilled /></el-icon>
                                </el-tooltip>
                                <Domain
                                    class="website-card-domain__actions"
                                    :row="row"
                                    :defaultHttpPort="appStatusRef?.getHttpPort?.() || 0"
                                    :defaultHttpsPort="appStatusRef?.getHttpsPort?.() || 0"
                                    :hide-name="true"
                                    :show-favorite="true"
                                    :favorite-disabled="sortMode"
                                    :hide-edit="sortMode"
                                    @favorite-change="favoriteWebsite"
                                    @domain-edit="handleDomainEdit"
                                />
                            </div>
                            <Domain
                                v-else
                                :row="row"
                                :defaultHttpPort="appStatusRef?.getHttpPort?.() || 0"
                                :defaultHttpsPort="appStatusRef?.getHttpsPort?.() || 0"
                                :favorite-disabled="sortMode"
                                @favorite-change="favoriteWebsite"
                                @domain-edit="handleDomainEdit"
                            />
                        </template>
                    </el-table-column>
                    <el-table-column
                        width="180px"
                        :label="$t('commons.table.type')"
                        fix
                        show-overflow-tooltip
                        prop="type"
                        :sortable="!sortMode"
                        card-type="content"
                    >
                        <template #default="{ row }">
                            <div v-if="row.type">
                                {{ $t('website.' + row.type) }}
                                <span v-if="row.type === 'deployment'">[{{ row.appName }}]</span>
                                <span v-if="row.type === 'runtime'">[{{ row.runtimeName }}]</span>
                                <span v-if="row.type === 'subsite'">[{{ row.parentSite }}]</span>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column
                        v-if="!sortMode"
                        :label="$t('website.sitePath')"
                        prop="sitePath"
                        width="90px"
                        card-type="content"
                    >
                        <template #default="{ row }">
                            <el-button
                                v-permission:view="'host_file_view'"
                                type="primary"
                                link
                                @click="routerToFileWithPath(row.sitePath + '/index')"
                            >
                                <el-icon>
                                    <FolderOpened />
                                </el-icon>
                            </el-button>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('commons.table.status')"
                        prop="status"
                        width="120px"
                        :sortable="!sortMode"
                        align="center"
                        card-type="status"
                    >
                        <template #default="{ row }">
                            <span v-if="row.type === 'stream'">
                                <el-text type="success">
                                    {{ $t('commons.status.' + row.status.toLocaleLowerCase()) }}
                                </el-text>
                            </span>
                            <span v-else>
                                <Status
                                    v-if="row.status === 'Running'"
                                    v-permission
                                    :operate="true"
                                    :status="row.status"
                                    @click="operateWebsite('stop', row)"
                                />
                                <Status
                                    v-else
                                    :status="row.status"
                                    v-permission
                                    :operate="true"
                                    @click="operateWebsite('start', row)"
                                />
                            </span>
                        </template>
                    </el-table-column>

                    <el-table-column
                        :label="$t('commons.table.protocol')"
                        prop="protocol"
                        width="90px"
                        card-type="content"
                    ></el-table-column>
                    <el-table-column
                        v-if="!sortMode"
                        :label="$t('website.expireDate')"
                        prop="expireDate"
                        :sortable="sortMode ? false : 'custom'"
                        width="150px"
                        card-type="description"
                    >
                        <template #default="{ row }">
                            <div v-if="row.showdate">
                                <el-date-picker
                                    :key="row.id"
                                    class="p-w-100"
                                    v-model="row.expireDate"
                                    type="date"
                                    :disabled-date="checkDate"
                                    :shortcuts="shortcuts"
                                    :clearable="false"
                                    @change="updateWebsitConfig(row)"
                                    :ref="(el) => setdateRefs(el)"
                                    @visible-change="(visibility: boolean) => pickerVisibility(visibility, row)"
                                    size="small"
                                    :mounted="initDatePicker(row)"
                                ></el-date-picker>
                            </div>
                            <div v-else>
                                <el-link
                                    v-permission
                                    type="primary"
                                    underline="never"
                                    @click.stop="openDatePicker(row)"
                                >
                                    <span v-if="isEver(row.expireDate)">
                                        {{ $t('website.neverExpire') }}
                                    </span>
                                    <span v-else>
                                        {{ dateFormatSimple(row.expireDate) }}
                                    </span>
                                </el-link>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column
                        v-if="!sortMode"
                        :label="$t('website.sslExpireDate')"
                        prop="sslExpireDate"
                        width="160px"
                        card-type="description"
                    >
                        <template #default="{ row }">
                            <el-tag v-if="row.protocol == 'HTTPS'" :type="row.sslStatus">
                                {{ dateFormatSimple(row.sslExpireDate) }}
                            </el-tag>
                            <span v-else></span>
                        </template>
                    </el-table-column>
                    <el-table-column
                        v-if="!sortMode"
                        :label="$t('website.remark')"
                        prop="remark"
                        min-width="150px"
                        card-type="description"
                    >
                        <template #default="{ row }">
                            <fu-read-write-switch v-permission>
                                <template #read>
                                    <MsgInfo :info="row.remark" :width="'150'" />
                                </template>
                                <template #default="{ read }">
                                    <el-input v-model="row.remark" @blur="updateRemark(row, read)" />
                                </template>
                            </fu-read-write-switch>
                        </template>
                    </el-table-column>
                    <fu-table-operations
                        v-if="!sortMode"
                        :ellipsis="1"
                        width="180px"
                        :buttons="buttons"
                        :label="$t('commons.table.operate')"
                        :fixed="isMobile ? false : 'right'"
                        fix
                        card-type="button"
                    />
                    <template v-if="!sortMode" #footerLeft="{ selected, toggleSelection }">
                        <div class="footer-left-button" v-permission>
                            <el-select class="p-w-200" v-model="batchReq.operate">
                                <el-option :label="$t('website.batchPHP')" value="changePHP" />
                                <template #prefix>
                                    <el-checkbox
                                        :model-value="selected"
                                        @click.stop
                                        @change="toggleSelection"
                                    ></el-checkbox>
                                </template>
                                <el-option
                                    :label="$t('commons.button.start') + $t('menu.website')"
                                    value="start"
                                ></el-option>
                                <el-option
                                    :label="$t('commons.button.stop') + $t('menu.website')"
                                    value="stop"
                                ></el-option>
                                <el-option
                                    :label="$t('commons.button.delete') + $t('menu.website')"
                                    value="delete"
                                ></el-option>
                                <el-option
                                    :label="$t('commons.button.set') + $t('commons.table.group')"
                                    value="group"
                                ></el-option>
                                <el-option
                                    :label="$t('commons.button.set') + $t('website.ssl')"
                                    value="setHttps"
                                ></el-option>
                                <el-option :label="$t('nginx.clearProxyCache')" value="clearProxyCache" />
                            </el-select>
                            <el-button
                                type="primary"
                                :disabled="selects.length == 0 || batchReq.operate == ''"
                                @click="batchOp"
                            >
                                {{ $t('website.batchOperate') }}
                                <span class="ml-1" v-if="selects.length > 0">({{ selects.length }})</span>
                            </el-button>
                        </div>
                    </template>
                </ComplexTable>
                <el-card width="30%" v-if="disabledConfig && maskShow" class="mask-prompt">
                    <span v-if="nginxIsExist">
                        {{ $t('commons.service.serviceNotStarted', ['OpenResty']) }}
                        <el-button type="primary" link @click="routerToFileWithPath(websiteDir)" icon="FolderOpened">
                            {{ $t('website.toWebsiteDir') }}
                        </el-button>
                    </span>
                    <span v-else>
                        {{ $t('app.checkInstalledWarn', ['OpenResty']) }}
                        <el-button @click="goRouter('openresty')" link icon="Position" type="primary">
                            {{ $t('database.goInstall') }}
                        </el-button>
                    </span>
                </el-card>
            </template>
        </LayoutContent>
        <CreateWebSite ref="createRef" @close="search" />
        <DeleteWebsite ref="deleteRef" @close="search" />
        <UploadDialog ref="uploadRef" />
        <Backups ref="dialogBackupRef" />
        <DefaultServer ref="defaultRef" />
        <GroupDialog @search="listGroup" ref="groupRef" />
        <NginxConfig v-if="openNginxConfig" v-loading="loading" :containerName="containerName" :status="nginxStatus" />
        <TaskLog ref="taskLogRef" @close="search" />
        <OpDialog ref="opRef" @search="openTaskLog" />
        <BatchPHP ref="batchPHPRef" @updated="search" />
        <BatchSetGroup ref="batchSetGroupRef" @close="search" />
        <BatchSetHttps ref="batchSetHttpsRef" @open-task="openTaskLog" />
    </div>
</template>

<script lang="ts" setup>
import { WarningFilled } from '@element-plus/icons-vue';
import { useSearchState } from '@/utils/search-reset';
import Backups from '@/components/backup/index.vue';
import UploadDialog from '@/components/upload/index.vue';
import DefaultServer from '@/views/website/website/default/index.vue';
import CreateWebSite from '@/views/website/website/create/index.vue';
import DeleteWebsite from '@/views/website/website/delete/index.vue';
import NginxConfig from '@/views/website/website/nginx/index.vue';
import GroupDialog from '@/components/agent-group/index.vue';
import AppStatus from '@/components/app-status/index.vue';
import TaskLog from '@/components/log/task/index.vue';
import Domain from '@/views/website/website/domain/index.vue';
import BatchPHP from '@/views/website/website/batch-op/php.vue';
import BatchSetGroup from '@/views/website/website/batch-op/group.vue';
import BatchSetHttps from '@/views/website/website/batch-op/https.vue';

import i18n from '@/lang';
import { toRef, onMounted, reactive, ref, computed, nextTick, onBeforeUnmount } from 'vue';
import {
    batchOperate,
    opWebsite,
    searchWebsites,
    updateWebsite,
    updateWebsiteFavorite,
    updateWebsiteSort,
} from '@/api/modules/website';
import { Website } from '@/api/interface/website';
import { App } from '@/api/interface/app';
import { ElMessageBox } from 'element-plus';
import { dateFormatSimple } from '@/utils/date';
import { newUUID } from '@/utils/id';
import { MsgError, MsgSuccess } from '@/utils/message';
import { useI18n } from 'vue-i18n';
import { getAgentGroupList } from '@/api/modules/group';
import { Group } from '@/api/interface/group';
import { getWebsiteTypes } from '@/global/mimetype';
import { routerToFileWithPath, routerToNameWithParams, routerToNameWithQuery } from '@/utils/router';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { useOperateNodeContext } from '@/composables/useOperateNodeContext';
import { usePageState } from '@/composables/usePageState';
import Sortable from 'sortablejs';

const { currentNode, isMobile } = useGlobalStore();
useOperateNodeContext(currentNode);
const shortcuts = [
    {
        text: useI18n().t('website.ever'),
        value: () => {
            return new Date('2006-01-02');
        },
    },
    {
        text: i18n.global.t('website.nextYear'),
        value: () => {
            const now = new Date();
            now.setFullYear(now.getFullYear() + 1);
            return now;
        },
    },
];
const websiteTypeOptions = computed(() => [
    { label: i18n.global.t('commons.table.all'), value: '' },
    ...getWebsiteTypes().map((item) => ({
        ...item,
        ...(item.value === 'runtime'
            ? {
                  children: [
                      { label: 'PHP', value: 'php' },
                      { label: 'Node.js', value: 'node' },
                      { label: 'Java', value: 'java' },
                      { label: 'Go', value: 'go' },
                      { label: 'Python', value: 'python' },
                      { label: '.NET', value: 'dotnet' },
                  ],
              }
            : {}),
    })),
]);
const loading = ref(false);
const viewMode = ref<'table' | 'card'>('table');
const maskShow = ref(false);
const createRef = ref();
const deleteRef = ref();
const groupRef = ref();
const openNginxConfig = ref(false);
const nginxIsExist = ref(false);
const containerName = ref('');
const nginxStatus = ref('');
const uploadRef = ref();
const dialogBackupRef = ref();
const defaultRef = ref();
const data = ref();
let groups = ref<Group.GroupInfo[]>([]);
const dataRef = ref();
const columns = ref([]);
const websiteDir = ref();
const selects = ref([]);
const batchReq = reactive({
    operate: '',
    ids: [] as number[],
    taskID: '',
});
const taskLogRef = ref();
const opRef = ref();
const batchSetGroupRef = ref();
const batchPHPRef = ref();
const batchSetHttpsRef = ref();
const nginxVersion = ref();
const appStatusRef = ref();
const complexTableRef = ref();
const sortMode = ref(false);
const sortSaving = ref(false);
const sortSnapshot = ref<{
    viewMode: 'table' | 'card';
}>();
let sortableInstance: Sortable | null = null;

const pageState = usePageState(() => ({
    paginationConfig: {
        currentPage: 1,
        pageSize: 20,
        total: 0,
    },
    req: {
        name: '',
        page: 1,
        pageSize: 10,
        orderBy: 'sort_order',
        order: 'ascending',
        websiteGroupId: 0,
        type: '',
        runtimeType: '',
    },
    tableSort: {
        prop: '',
        order: null as 'ascending' | 'descending' | null,
    },
}));
const paginationConfig = pageState.paginationConfig;
const req = pageState.req;
const websiteTypeFilter = computed<string[]>({
    get: () => (req.type === 'runtime' && req.runtimeType ? [req.type, req.runtimeType] : [req.type]),
    set: (value) => {
        req.type = value?.[0] || '';
        req.runtimeType = req.type === 'runtime' ? value?.[1] || '' : '';
    },
});
useSearchState(
    'website/website/index',
    {
        search: toRef(req, 'name'),
        page: toRef(paginationConfig, 'currentPage'),
        pageSize: toRef(paginationConfig, 'pageSize'),
    },
    { onRevisit: () => search() },
);
const tableSort = pageState.tableSort;

const goRouter = async (key: string) => {
    routerToNameWithQuery('AppAll', { install: key });
};

const destroySortable = () => {
    sortableInstance?.destroy();
    sortableInstance = null;
};

const initSortable = async () => {
    destroySortable();
    await nextTick();
    const cardGrid = complexTableRef.value?.getCardGridElement?.();
    if (!cardGrid || !data.value?.length) {
        return;
    }
    const favoriteCount = data.value.filter((item: Website.WebsiteRes) => item.favorite).length;
    sortableInstance = Sortable.create(cardGrid, {
        animation: 150,
        draggable: '.complex-table__card',
        ghostClass: 'website-sort-ghost',
        onMove: (event: any) => {
            const from = Number((event.dragged as HTMLElement).dataset.cardIndex);
            const to = Number((event.related as HTMLElement).dataset.cardIndex);
            const fromFavorite = from < favoriteCount;
            const toFavorite = to < favoriteCount;
            return fromFavorite === toFavorite;
        },
        onEnd: (event) => {
            const container = event.from;
            container.removeChild(event.item);
            container.insertBefore(event.item, container.children[event.oldIndex] || null);

            const from = event.oldIndex;
            const to = event.newIndex;
            if (from === undefined || to === undefined || from === to) {
                return;
            }
            const nextData = [...(data.value || [])];
            const [moved] = nextData.splice(from, 1);
            nextData.splice(to, 0, moved);
            data.value = nextData;
            void initSortable();
        },
    });
};

const resetSortQuery = () => {
    req.name = '';
    req.websiteGroupId = 0;
    req.type = '';
    req.runtimeType = '';
    req.page = 1;
    req.pageSize = 1000;
    req.orderBy = 'sort_order';
    req.order = 'ascending';
    paginationConfig.currentPage = 1;
    tableSort.prop = '';
    tableSort.order = null;
};

const exitSortMode = async () => {
    destroySortable();
    sortMode.value = false;
    const snapshot = sortSnapshot.value;
    if (snapshot) {
        viewMode.value = snapshot.viewMode;
    }
    sortSnapshot.value = undefined;
    req.page = 1;
    req.orderBy = 'sort_order';
    req.order = 'ascending';
    tableSort.prop = '';
    tableSort.order = null;
    await nextTick();
    await search();
};

const enterSortMode = async () => {
    if (sortMode.value) {
        return;
    }
    sortSnapshot.value = {
        viewMode: viewMode.value,
    };
    selects.value = [];
    complexTableRef.value?.clearSelects?.();
    batchReq.operate = '';
    batchReq.ids = [];
    sortMode.value = true;
    viewMode.value = 'card';
    resetSortQuery();
    await nextTick();
    complexTableRef.value?.clearSort?.();
    await search();
};

const saveSort = async () => {
    sortSaving.value = true;
    try {
        await updateWebsiteSort({ ids: (data.value || []).map((item: Website.WebsiteRes) => item.id) });
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        await exitSortMode();
    } finally {
        sortSaving.value = false;
    }
};

const cancelSort = async () => {
    await exitSortMode();
};

const favoriteWebsite = (row: Website.Website) => {
    if (sortMode.value) {
        return;
    }
    const favorite = !row.favorite;
    row.favorite = favorite;
    updateWebsiteFavorite({ id: row.id, favorite })
        .then(() => {
            MsgSuccess(i18n.global.t('commons.msg.updateSuccess'));
            search();
        })
        .catch(() => {
            row.favorite = !favorite;
        });
};

const handleDomainEdit = (row: Website.Website, domain: string) => {
    row.primaryDomain = domain;
    updateWebsitConfig(row);
};

const disabledConfig = computed(() => {
    return nginxStatus.value != 'Running';
});

const changeSort = ({ prop, order }) => {
    if (sortMode.value) {
        return;
    }
    tableSort.prop = prop || '';
    tableSort.order = order || null;
    if (order) {
        switch (prop) {
            case 'primaryDomain':
                prop = 'primary_domain';
                break;
            case 'expireDate':
                prop = 'expire_date';
                break;
            default:
                break;
        }
        req.orderBy = prop;
        req.order = order;
    } else {
        req.orderBy = 'sort_order';
        req.order = 'ascending';
    }
    search();
};

let searchVersion = 0;
const search = async () => {
    const version = ++searchVersion;
    if (sortMode.value) {
        resetSortQuery();
    } else {
        req.page = paginationConfig.currentPage;
        req.pageSize = paginationConfig.pageSize;
    }

    loading.value = true;
    await searchWebsites({ ...req })
        .then((res) => {
            if (version !== searchVersion) return;
            data.value = res.data.items;
            paginationConfig.total = res.data.total;
        })
        .finally(() => {
            if (version === searchVersion) loading.value = false;
        });
    if (sortMode.value && version === searchVersion) {
        await initSortable();
    }
};

const listGroup = async (searchOnReset = true) => {
    const res = await getAgentGroupList('website');
    groups.value = res.data;
    if (req.websiteGroupId !== 0 && !groups.value.some((group) => group.id === req.websiteGroupId)) {
        req.websiteGroupId = 0;
        paginationConfig.currentPage = 1;
        if (searchOnReset) {
            search();
        }
    }
};

const setting = () => {
    openNginxConfig.value = true;
};

const openConfig = (id: number) => {
    routerToNameWithParams('WebsiteConfig', { id: id, tab: 'basic' });
};

const isEver = (time: string) => {
    const expireDate = new Date(time);
    return expireDate > new Date('9999-12-30');
};

const isBeforeNow = (time: string) => {
    return new Date() > new Date(time);
};

const refreshData = () => {
    for (let i = 0; i < data.value.length; i++) {
        if (data.value[i].showdate) {
            data.value[i].showdate = false;
            if (data.value[i].oldExpireDate) {
                data.value[i].expireDate = data.value[i].oldExpireDate;
                data.value[i].oldExpireDate = undefined;
            }
        }
    }
    if (dataRef.value) {
        dataRef.value.handleClose();
        dataRef.value = undefined;
    }
};

const openDatePicker = (row: any) => {
    if (row.type === 'stream') {
        return;
    }
    refreshData();
    row.showdate = true;
};

const setdateRefs = (ref: any) => {
    dataRef.value = ref;
    if (dataRef.value != undefined) {
        dataRef.value.handleOpen();
    }
};

const initDatePicker = (row: any) => {
    if (
        (dataRef.value == undefined && row.oldExpireDate == undefined && isBeforeNow(row.expireDate)) ||
        isEver(row.expireDate)
    ) {
        row.oldExpireDate = row.expireDate;
        const date = new Date().toLocaleDateString();
        row.expireDate = date;
        return;
    }
};

const pickerVisibility = (visibility: boolean, row: any) => {
    if (!visibility) {
        dataRef.value = undefined;
        if (row.oldExpireDate) {
            row.expireDate = row.oldExpireDate;
            row.oldExpireDate = undefined;
        }
        row.showdate = false;
    }
};

const updateWebsitConfig = (row: any) => {
    let reqDate = dateFormatSimple(row.expireDate);
    if (reqDate == '2006-01-02') {
        reqDate = '9999-12-31';
    }
    const req = {
        id: row.id,
        primaryDomain: row.primaryDomain,
        remark: row.remark,
        webSiteGroupId: row.webSiteGroupId,
        expireDate: reqDate,
        IPV6: row.IPV6,
    };

    updateWebsite(req).then(() => {
        MsgSuccess(i18n.global.t('commons.msg.updateSuccess'));
        search();
    });
};

const buttons = computed(() => [
    {
        label: i18n.global.t('menu.config'),
        permission: true,
        disabled: () => sortMode.value,
        click: function (row: Website.Website) {
            openConfig(row.id);
        },
    },
    {
        label: i18n.global.t('database.backupList'),
        permission: true,
        disabled: () => sortMode.value,
        click: (row: Website.Website) => {
            let params = {
                type: 'website',
                name: row.alias,
                detailName: row.alias,
            };
            dialogBackupRef.value!.acceptParams(params);
        },
    },
    {
        label: i18n.global.t('database.loadBackup'),
        permission: true,
        disabled: () => sortMode.value,
        click: (row: Website.Website) => {
            let params = {
                type: 'website',
                name: row.primaryDomain,
                detailName: row.alias,
            };
            uploadRef.value!.acceptParams(params);
        },
    },
    {
        label: i18n.global.t('commons.button.delete'),
        permission: true,
        disabled: () => sortMode.value,
        click: function (row: Website.Website) {
            openDelete(row);
        },
    },
]);

const openDelete = (website: Website.Website) => {
    deleteRef.value.acceptParams(website);
};

const openCreate = () => {
    createRef.value.acceptParams(nginxVersion.value);
};

const openGroup = () => {
    groupRef.value.acceptParams({ type: 'website' });
};

const openDefault = () => {
    defaultRef.value.acceptParams();
};

const checkExist = (data: App.CheckInstalled) => {
    nginxIsExist.value = data.isExist;
    containerName.value = data.containerName;
    nginxStatus.value = data.status;
    websiteDir.value = data.websiteDir;
    nginxVersion.value = data.version;
};

const checkDate = (date: Date) => {
    const now = new Date();
    return date.getTime() < now.getTime();
};

const operateWebsite = (op: string, row: Website.Website) => {
    if (row.type === 'stream') {
        return;
    }
    ElMessageBox.confirm(i18n.global.t('website.' + op + 'Helper'), i18n.global.t('cronjob.changeStatus'), {
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
    }).then(async () => {
        await opWebsite({ id: row.id, operate: op });
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        search();
    });
};

const updateRemark = (row: Website.Website, bulr: Function) => {
    bulr();
    if (row.remark && row.remark.length > 128) {
        MsgError(i18n.global.t('commons.rule.length128Err'));
        return;
    }
    updateWebsitConfig(row);
};

const openTaskLog = () => {
    selects.value = [];
    batchReq.operate = '';
    taskLogRef.value.openWithTaskID(batchReq.taskID);
};

const batchOp = () => {
    switch (batchReq.operate) {
        case 'changePHP':
            batchPHPRef.value.acceptParams(selects.value);
            break;
        case 'setHttps':
            const tID = newUUID();
            batchReq.taskID = tID;
            batchSetHttpsRef.value.acceptParams(
                selects.value.map((item) => item.id),
                tID,
            );
            break;
        case 'group':
            batchSetGroupRef.value.acceptParams(selects.value.map((item) => item.id));
            break;
        default:
            const names = selects.value.map((item) => item.primaryDomain);
            batchReq.ids = selects.value.map((item) => item.id);
            const taskID = newUUID();
            batchReq.taskID = taskID;
            const clearCache = batchReq.operate === 'clearProxyCache';
            opRef.value.acceptParams({
                names: names,
                nameLimit: clearCache ? 5 : 0,
                confirmText: clearCache ? i18n.global.t('nginx.clearProxyCache') : undefined,
                title: i18n.global.t(clearCache ? 'nginx.clearProxyCache' : 'website.batchOperate'),
                api: batchOperate,
                msg: clearCache
                    ? i18n.global.t('nginx.batchClearProxyCacheWarn', [names.length])
                    : i18n.global.t('website.batchOperateHelper', [
                          i18n.global.t('commons.button.' + batchReq.operate),
                      ]),
                params: batchReq,
                noMsg: true,
            });
            return;
    }
};

onBeforeUnmount(destroySortable);

onMounted(async () => {
    try {
        await listGroup(false);
    } catch {
        // The request interceptor already reports the error; website loading should continue.
    }
    search();
});
</script>

<style scoped>
.website-card-domain {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
}

.website-card-domain__name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

:deep(.website-card-domain__actions) {
    position: absolute;
    bottom: 16px;
    left: 16px;
    z-index: 1;
    width: auto;
}

:deep(.website-card-domain__actions > div:last-child) {
    display: flex;
    align-items: center;
}

.website-card-sort-mode :deep(.website-sort-ghost) {
    opacity: 0.4;
}

.website-card-sort-mode.complex-table :deep(.complex-table__body > .complex-table__card-grid) {
    grid-template-columns: repeat(4, minmax(0, 1fr));
}

.website-card-sort-mode.complex-table :deep(.complex-table__card-grid > .complex-table__card .el-card__body) {
    min-height: 150px;
}

.website-card-sort-mode.complex-table
    :deep(.complex-table__card-content > .complex-table__card-item[data-card-column-prop='type']) {
    grid-column: span 2;
}

@media (max-width: 1200px) {
    .website-card-sort-mode.complex-table :deep(.complex-table__body > .complex-table__card-grid) {
        grid-template-columns: repeat(2, minmax(0, 1fr));
    }
}

@media (max-width: 640px) {
    .website-card-sort-mode.complex-table :deep(.complex-table__body > .complex-table__card-grid) {
        grid-template-columns: 1fr;
    }

    .website-card-sort-mode.complex-table
        :deep(.complex-table__card-content > .complex-table__card-item[data-card-column-prop='type']) {
        grid-column: span 1;
    }
}
</style>
