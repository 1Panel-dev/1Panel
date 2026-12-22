<template>
    <div v-loading="loading">
        <docker-status
            v-model:isActive="isActive"
            v-model:isExist="isExist"
            v-model:loading="loading"
            @search="search"
        />

        <LayoutContent v-if="isExist" :title="$t('container.volume', 2)" :class="{ mask: !isActive }">
            <template #leftToolBar>
                <el-button v-permission type="primary" @click="onCreate()">
                    {{ $t('commons.button.create') }}
                </el-button>
                <el-button v-permission type="primary" plain @click="onClean()">
                    {{ $t('container.volumePrune') }}
                </el-button>
                <el-button v-permission :disabled="selects.length === 0" @click="batchDelete(null)">
                    {{ $t('commons.button.delete') }}
                </el-button>
            </template>
            <template #rightToolBar>
                <TableSearch @search="search()" v-model:searchName="searchName" />
                <TableRefresh @search="search()" />
                <TableSetting title="volume-refresh" @search="search()" />
            </template>
            <template #main>
                <ComplexTable
                    :selection-context="() => [searchName]"
                    row-key="name"
                    :cache-pagination="false"
                    :pagination-config="paginationConfig"
                    v-model:selects="selects"
                    :data="data"
                    @sort-change="changeSort"
                    @search="search"
                    :heightDiff="300"
                >
                    <el-table-column type="selection" fix />
                    <el-table-column
                        :label="$t('commons.table.name')"
                        min-width="100"
                        :width="isMobile ? 220 : 'auto'"
                        prop="name"
                        sortable="custom"
                        fix
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <el-text type="primary" class="cursor-pointer" @click="onInspect(row.name)">
                                {{ row.name }}
                            </el-text>
                        </template>
                    </el-table-column>
                    <el-table-column label="Options" min-width="160">
                        <template #default="{ row }">
                            <div v-for="(item, index) in row.options" :key="index">
                                <div v-if="row.expand || (!row.expand && index < 3)">
                                    <el-button
                                        v-if="item.key === 'device'"
                                        @click="jumpTo(item.value)"
                                        class="mt-0.5"
                                        icon="Position"
                                        plain
                                        size="small"
                                    >
                                        {{ item.key + ': ' + item.value }}
                                    </el-button>
                                    <el-button v-else class="mt-0.5" plain size="small">
                                        {{ item.key + ': ' + item.value }}
                                    </el-button>
                                </div>
                            </div>
                            <div v-if="!row.expand && row.options?.length > 3">
                                <el-button type="primary" link @click="row.expand = true">
                                    {{ $t('commons.button.expand') }}...
                                </el-button>
                            </div>
                            <div v-if="row.expand && row.options?.length > 3">
                                <el-button type="primary" link @click="row.expand = false">
                                    {{ $t('commons.button.collapse') }}
                                </el-button>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('container.mountpoint')"
                        show-overflow-tooltip
                        min-width="120"
                        prop="mountpoint"
                    >
                        <template #default="{ row }">
                            <el-tooltip :content="row.mountpoint" v-bind="TABLE_TOOLTIP_OPTIONS">
                                <el-button
                                    v-permission:view="'host_file_view'"
                                    type="primary"
                                    icon="FolderOpened"
                                    link
                                    @click="routerToFileWithPath(row.mountpoint)"
                                />
                            </el-tooltip>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('container.driver')"
                        show-overflow-tooltip
                        min-width="80"
                        prop="driver"
                        sortable="custom"
                    />
                    <el-table-column
                        prop="createdAt"
                        sortable="custom"
                        min-width="90"
                        :label="$t('commons.table.date')"
                        :formatter="dateFormat"
                    />
                    <fu-table-operations :buttons="buttons" :label="$t('commons.table.operate')" fix />
                </ComplexTable>
            </template>
        </LayoutContent>

        <OpDialog ref="opRef" @search="search" />

        <CodemirrorDrawer ref="myDetail" />
        <CreateDialog @search="search" ref="dialogCreateRef" />
        <TaskLog ref="taskLogRef" width="70%" @close="search" />
    </div>
</template>

<script lang="ts" setup>
import { TABLE_TOOLTIP_OPTIONS } from '@/components/table/shared';
import { useSearchState } from '@/utils/search-reset';
import CreateDialog from '@/views/container/volume/create/index.vue';
import CodemirrorDrawer from '@/components/codemirror-pro/drawer.vue';
import DockerStatus from '@/views/container/docker-status/index.vue';
import { toRef, reactive, ref } from 'vue';
import { dateFormat } from '@/utils/date';
import { newUUID } from '@/utils/id';
import { deleteVolume, searchVolume, inspect, containerPrune } from '@/api/modules/container';
import { Container } from '@/api/interface/container';
import TaskLog from '@/components/log/task/index.vue';
import i18n from '@/lang';
import { ElMessageBox } from 'element-plus';
import { routerToFileWithPath } from '@/utils/router';
import { checkFile } from '@/api/modules/files';
import { MsgError } from '@/utils/message';
import { useGlobalStore } from '@/composables/useGlobalStore';

const { isMobile } = useGlobalStore();
const taskLogRef = ref();

const loading = ref();
const myDetail = ref();

const opRef = ref();

const data = ref();
const selects = ref<any>([]);
const defaultSort = { prop: 'createdAt', order: 'descending' };
const paginationConfig = reactive({
    currentPage: 1,
    pageSize: 20,
    total: 0,
    orderBy: defaultSort.prop,
    order: defaultSort.order,
});
const searchName = ref();
useSearchState(
    'container/volume/index',
    {
        search: searchName,
        page: toRef(paginationConfig, 'currentPage'),
        pageSize: toRef(paginationConfig, 'pageSize'),
        orderBy: toRef(paginationConfig, 'orderBy'),
        order: toRef(paginationConfig, 'order'),
    },
    { onRevisit: () => search() },
);
const isActive = ref(false);
const isExist = ref(false);

const dialogCreateRef = ref<DialogExpose>();

interface DialogExpose {
    acceptParams: () => void;
}
const onCreate = async () => {
    dialogCreateRef.value!.acceptParams();
};

const changeSort = ({ prop, order }: { prop: string; order: string | null }) => {
    paginationConfig.orderBy = order ? prop : defaultSort.prop;
    paginationConfig.order = order || defaultSort.order;
    search();
};

let listRequestId = 0;
const search = async () => {
    if (!isActive.value || !isExist.value) {
        return;
    }
    const requestId = ++listRequestId;
    const params = {
        info: searchName.value,
        page: paginationConfig.currentPage,
        pageSize: paginationConfig.pageSize,
        orderBy: paginationConfig.orderBy,
        order: paginationConfig.order,
    };
    loading.value = true;
    await searchVolume(params)
        .then((res) => {
            if (requestId !== listRequestId) {
                return;
            }
            loading.value = false;
            data.value = res.data.items || [];
            paginationConfig.total = res.data.total;
        })
        .catch(() => {
            if (requestId === listRequestId) {
                loading.value = false;
            }
        });
};

const onInspect = async (id: string) => {
    const res = await inspect({ id: id, type: 'volume', detail: '' });
    let detailInfo = JSON.stringify(JSON.parse(res.data), null, 2);
    let param = {
        header: i18n.global.t('commons.button.view'),
        detailInfo: detailInfo,
        mode: 'json',
    };
    myDetail.value!.acceptParams(param);
};

const onClean = () => {
    ElMessageBox.confirm(i18n.global.t('container.volumePruneHelper'), i18n.global.t('container.volumePrune'), {
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
        type: 'info',
    }).then(async () => {
        loading.value = true;
        let params = {
            taskID: newUUID(),
            pruneType: 'volume',
            withTagAll: false,
        };
        await containerPrune(params)
            .then(() => {
                loading.value = false;
                openTaskLog(params.taskID);
            })
            .catch(() => {
                loading.value = false;
            });
    });
};
const openTaskLog = (taskID: string) => {
    taskLogRef.value.openWithTaskID(taskID);
};

const jumpTo = async (path: any) => {
    await checkFile(path, false).then((res) => {
        if (res.data) {
            routerToFileWithPath(path);
        } else {
            MsgError(i18n.global.t('file.noSuchFile'));
        }
    });
};

const batchDelete = async (row: Container.VolumeInfo | null) => {
    let names = [];
    if (row) {
        names.push(row.name);
    } else {
        selects.value.forEach((item: Container.VolumeInfo) => {
            names.push(item.name);
        });
    }
    opRef.value.acceptParams({
        title: i18n.global.t('commons.button.delete'),
        names: names,
        msg: i18n.global.t('commons.msg.operatorHelper', [
            i18n.global.t('container.volume'),
            i18n.global.t('commons.button.delete'),
        ]),
        api: deleteVolume,
        params: { names: names },
    });
};

const buttons = [
    {
        label: i18n.global.t('commons.button.delete'),
        permission: true,
        click: (row: Container.VolumeInfo) => {
            batchDelete(row);
        },
    },
];
</script>
