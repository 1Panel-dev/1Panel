<template>
    <div>
        <RouterButton :buttons="routerButton" />
        <LayoutContent :title="$t('website.ssl', 2)">
            <template #leftToolBar>
                <el-button v-permission type="primary" @click="openSSL()">
                    {{ $t('ssl.create') }}
                </el-button>
                <el-button v-permission type="primary" @click="openUpload()">
                    {{ $t('ssl.upload') }}
                </el-button>
                <el-button v-permission type="primary" plain @click="openCA()">
                    {{ $t('ssl.selfSigned') }}
                </el-button>
                <el-button v-permission type="primary" plain @click="openAcmeAccount()">
                    {{ $t('website.acmeAccountManage') }}
                </el-button>
                <el-button v-permission type="primary" plain @click="openDnsAccount()">
                    {{ $t('website.dnsAccountManage') }}
                </el-button>
                <el-button v-permission plain @click="deletessl(null)" :disabled="selects.length === 0">
                    {{ $t('commons.button.delete') }}
                </el-button>
            </template>
            <template #rightToolBar>
                <TableSearch
                    :placeholder="$t('website.domain') + ' / ' + $t('website.remark')"
                    @search="searchByDomain"
                    v-model:searchName="req.domain"
                />
                <TableRefresh @search="search()" />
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
                    :data="data"
                    :cache-pagination="false"
                    :selection-context="() => [req.domain]"
                    :pagination-config="paginationConfig"
                    @search="search()"
                    v-model:selects="selects"
                    v-loading="loading"
                    :columns="columns"
                    localKey="sslColumn"
                    :height-diff="260"
                    @sort-change="changeSort"
                >
                    <el-table-column type="selection" width="30" />
                    <el-table-column label="ID" prop="id" width="50px" />
                    <el-table-column
                        :label="$t('website.domain')"
                        show-overflow-tooltip
                        prop="primaryDomain"
                        min-width="150px"
                    >
                        <template #default="{ row }">
                            <span>{{ row.primaryDomain }}</span>
                            <el-tooltip
                                v-if="row.dnsAccount && row.dnsAccount.type === 'DnsPod'"
                                :content="$t('ssl.dnsPodRemovedSSLTip')"
                                v-bind="TABLE_TOOLTIP_OPTIONS"
                            >
                                <el-tag type="danger" size="small" class="ml-2">
                                    DnsPod {{ $t('ssl.dnsPodRemoved') }}
                                </el-tag>
                            </el-tooltip>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('website.otherDomains')"
                        show-overflow-tooltip
                        prop="domains"
                        min-width="90px"
                    ></el-table-column>
                    <el-table-column :label="$t('ssl.applyType')" show-overflow-tooltip prop="provider" width="200px">
                        <template #default="{ row }">{{ getProvider(row.provider) }}</template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('ssl.acmeAccount')"
                        show-overflow-tooltip
                        prop="acmeAccount.email"
                        width="150px"
                    ></el-table-column>
                    <el-table-column
                        :label="$t('commons.table.status')"
                        show-overflow-tooltip
                        prop="status"
                        width="110px"
                    >
                        <template #default="{ row }">
                            <el-popover
                                v-if="
                                    row.status === 'error' ||
                                    row.status === 'applyError' ||
                                    row.status === 'systemRestart'
                                "
                                placement="bottom"
                                :width="400"
                                trigger="hover"
                            >
                                <template #reference>
                                    <Status :key="row.status" :status="row.status"></Status>
                                </template>
                                <div class="max-h-96 overflow-auto">
                                    <span>{{ row.message }}</span>
                                </div>
                            </el-popover>
                            <div v-else>
                                <Status :key="row.status" :status="row.status"></Status>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('commons.button.log')" prop="log" width="80px">
                        <template #default="{ row }">
                            <el-button
                                @click="openSSLLog(row)"
                                link
                                type="primary"
                                v-if="row.provider != 'manual' && row.provider !== 'fromMaster'"
                            >
                                {{ $t('website.check') }}
                            </el-button>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('website.brand')"
                        show-overflow-tooltip
                        prop="organization"
                        width="150px"
                    ></el-table-column>
                    <el-table-column :label="$t('website.remark')" prop="description" width="100px">
                        <template #default="{ row }">
                            <fu-read-write-switch v-permission>
                                <template #read>
                                    <MsgInfo :info="row.description" width="200" />
                                </template>
                                <template #default="{ read }">
                                    <el-input v-model="row.description" @blur="updateDesc(row, read)" />
                                </template>
                            </fu-read-write-switch>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('ssl.autoRenew')" prop="autoRenew" width="200px">
                        <template #default="{ row }">
                            <el-switch
                                v-permission
                                :disabled="
                                    (row.execShell && !canRunShell) ||
                                    row.provider === 'dnsManual' ||
                                    row.provider === 'manual' ||
                                    row.provider === 'fromMaster'
                                "
                                v-model="row.autoRenew"
                                @change="updateConfig(row)"
                            />
                        </template>
                    </el-table-column>
                    <el-table-column
                        prop="expireDate"
                        :label="$t('website.expireDate')"
                        :formatter="dateFormat"
                        show-overflow-tooltip
                        width="180px"
                        sortable
                    />
                    <fu-table-operations
                        :ellipsis="3"
                        :buttons="buttons"
                        :label="$t('commons.table.operate')"
                        :fixed="isMobile ? false : 'right'"
                        width="320px"
                        fix
                    />
                </ComplexTable>
            </template>
            <Create ref="sslCreateRef" @close="search()" @submit="openLog" />
            <Detail ref="detailRef" />
            <SSLUpload ref="sslUploadRef" @close="search()" />
            <Apply ref="applyRef" @search="search" @submit="openLog" />
            <OpDialog ref="opRef" @search="search" @cancel="search" />
            <Log ref="logRef" @close="search()" :heightDiff="220" />
            <Obtain ref="obtainRef" @close="search()" @submit="openLog" />
            <DrawerPro v-model="pushOpen" :header="$t('commons.button.sync')" size="large" @close="handlePushClose">
                <el-form
                    ref="pushFormRef"
                    label-position="top"
                    :model="pushForm"
                    :rules="pushRules"
                    v-loading="pushLoading"
                >
                    <el-form-item :label="$t('ssl.syncDir')" prop="syncDir">
                        <el-input v-model="pushForm.syncDir" clearable :placeholder="$t('ssl.syncDirHelp')" />
                    </el-form-item>
                    <PushToNode
                        v-if="isMaster && isXpackOrEE"
                        :push-node="pushForm.pushNode"
                        :nodes="pushForm.pushNodes"
                        type="ssl"
                        @update:push-node="pushForm.pushNode = $event"
                        @update:nodes="pushForm.pushNodes = $event"
                    />
                </el-form>
                <template #footer>
                    <span class="dialog-footer">
                        <el-button @click="handlePushClose" :disabled="pushLoading">
                            {{ $t('commons.button.cancel') }}
                        </el-button>
                        <el-button
                            v-permission="'website_cert_manage'"
                            type="primary"
                            @click="submitPush"
                            :disabled="pushLoading"
                        >
                            {{ $t('commons.button.confirm') }}
                        </el-button>
                    </span>
                </template>
            </DrawerPro>
            <el-dialog
                v-model="executeOpen"
                @closed="executeTarget = undefined"
                :title="$t('ssl.reExecute')"
                width="500px"
                class="max-w-full"
                :close-on-click-modal="false"
                :show-close="!executing"
                :close-on-press-escape="!executing"
            >
                <template v-if="executeTarget">
                    <p class="mb-2 break-all">{{ executeTarget.primaryDomain }}</p>
                    <el-alert type="info" :closable="false" :title="$t('ssl.reExecuteHelp')" />
                    <div v-if="executeTarget.pushDir" class="mt-2">
                        <el-checkbox v-model="actions.pushDir" :label="$t('ssl.pushDir')" />
                        <div class="whitespace-pre-line break-all text-xs">{{ executeTarget.dir }}</div>
                    </div>
                    <div v-if="executeTarget.execShell && canRunShell" class="mt-2">
                        <el-checkbox v-model="actions.execShell" :label="$t('cronjob.library.executeScript')" />
                    </div>
                </template>
                <template #footer>
                    <el-button :disabled="executing" @click="executeOpen = false">
                        {{ $t('commons.button.cancel') }}
                    </el-button>
                    <el-button
                        v-permission="'website_cert_manage'"
                        type="primary"
                        :loading="executing"
                        :disabled="!canExecute"
                        @click="submitExecute"
                    >
                        {{ $t('commons.button.confirm') }}
                    </el-button>
                </template>
            </el-dialog>
            <TaskLog ref="taskLogRef" @close="search()" />
        </LayoutContent>
    </div>
</template>

<script lang="ts" setup>
import { TABLE_TOOLTIP_OPTIONS } from '@/components/table/shared';
import { useSearchState } from '@/utils/search-reset';
import { computed, toRef, defineAsyncComponent, onMounted, reactive, ref } from 'vue';
import { deleteSSL, downloadFile, executeSSL, pushSSLToNode, searchSSL, updateSSL } from '@/api/modules/website';
import { routerToNameWithQuery } from '@/utils/router';
import Create from './create/index.vue';
import Detail from './detail/index.vue';
import { dateFormat } from '@/utils/date';
import { getProvider } from '@/utils/ssl';
import i18n from '@/lang';
import { Website } from '@/api/interface/website';
import { MsgError, MsgSuccess } from '@/utils/message';
import SSLUpload from './upload/index.vue';
import Apply from './apply/index.vue';
import Log from '@/components/log/file-drawer/index.vue';
import Obtain from './obtain/index.vue';
import MsgInfo from '@/components/msg-info/index.vue';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { useOperateNodeContext } from '@/composables/useOperateNodeContext';
import TaskLog from '@/components/log/task/index.vue';
import { newUUID } from '@/utils/id';
import { Rules } from '@/global/form-rules';
import { FormInstance } from 'element-plus';

const { currentNode, isMobile, isMaster, isXpackOrEE, isEnterprise, isAdminOrNodeAdmin } = useGlobalStore();
const canRunShell = computed(() => !isEnterprise.value || isAdminOrNodeAdmin.value);
useOperateNodeContext(currentNode);

const PushToNode = defineAsyncComponent(async () => {
    const modules = import.meta.glob('@/xpack/views/ssl/index.vue');
    const loader = modules['/src/xpack/views/ssl/index.vue'];
    if (loader) {
        return ((await loader()) as any).default;
    }
    return { template: '<div></div>' };
});

const paginationConfig = reactive({
    currentPage: 1,
    pageSize: 20,
    total: 0,
});
const sslCreateRef = ref();
const detailRef = ref();
const data = ref();
const loading = ref(false);
const opRef = ref();
const sslUploadRef = ref();
const applyRef = ref();
const logRef = ref();
const taskLogRef = ref();
const obtainRef = ref();
const pushFormRef = ref<FormInstance>();
const pushOpen = ref(false);
const pushLoading = ref(false);
let selects = ref<any>([]);
const columns = ref([]);
const req = reactive({
    domain: '',
    orderBy: 'updated_at',
    order: 'descending',
});
useSearchState(
    'website/ssl/index',
    {
        search: toRef(req, 'domain'),
        page: toRef(paginationConfig, 'currentPage'),
        pageSize: toRef(paginationConfig, 'pageSize'),
    },
    { onRevisit: () => search() },
);
const pushForm = ref({
    id: 0,
    pushNode: true,
    pushNodes: [] as string[],
    syncDir: '',
});
const pushRules = ref({
    pushNodes: [Rules.requiredSelect],
});

const routerButton = [
    {
        label: i18n.global.t('website.ssl', 2),
        path: '/websites/ssl',
    },
];

const shouldRevokeSSL = (row: Website.SSLDTO) => ['dnsAccount', 'dnsManual', 'http'].includes(row.provider);

const buttons = [
    {
        label: i18n.global.t('ssl.detail'),
        disabled: function (row: Website.SSLDTO) {
            return row.status === 'init' || row.status === 'error';
        },
        click: function (row: Website.SSLDTO) {
            openDetail(row.id);
        },
    },
    {
        label: i18n.global.t('ssl.apply'),
        permission: true,
        disabled: function (row: Website.SSLDTO) {
            return (
                (row.execShell && !canRunShell.value) ||
                row.status === 'applying' ||
                row.provider === 'manual' ||
                row.provider === 'fromMaster'
            );
        },
        click: function (row: Website.SSLDTO) {
            if (row.provider === 'dnsManual') {
                applyRef.value.acceptParams({ ssl: row });
            } else {
                applySSL(row);
            }
        },
        show: function (row: Website.SSLDTO) {
            return row.provider != 'manual';
        },
    },
    {
        label: i18n.global.t('commons.button.update'),
        permission: true,
        click: function (row: Website.SSLDTO) {
            sslUploadRef.value.acceptParams(row);
        },
        show: function (row: Website.SSLDTO) {
            return row.provider == 'manual';
        },
    },
    {
        label: i18n.global.t('commons.button.edit'),
        permission: true,
        disabled: function (row: Website.SSLDTO) {
            return row.provider === 'fromMaster' || (row.execShell && !canRunShell.value);
        },
        click: function (row: Website.SSLDTO) {
            onEdit(row);
        },
        show: function (row: Website.SSLDTO) {
            return row.provider != 'manual';
        },
    },
    {
        label: i18n.global.t('ssl.reExecute'),
        permission: true,
        show: (row: Website.SSLDTO) =>
            row.provider !== 'manual' &&
            row.provider !== 'fromMaster' &&
            (row.pushDir || (row.execShell && canRunShell.value)),
        disabled: (row: Website.SSLDTO) => row.status !== 'ready',
        click: (row: Website.SSLDTO) => {
            executeTarget.value = row;
            actions.pushDir = row.pushDir;
            actions.execShell = row.execShell && canRunShell.value;
            executeOpen.value = true;
        },
    },
    {
        label: i18n.global.t('commons.button.sync'),
        permission: true,
        disabled: function (row: Website.SSLDTO) {
            return row.status !== 'ready';
        },
        click: function (row: Website.SSLDTO) {
            openPush(row);
        },
        show: function (row: Website.SSLDTO) {
            return isMaster.value && isXpackOrEE.value && row.provider !== 'fromMaster';
        },
    },
    {
        label: i18n.global.t('commons.button.download'),
        click: function (row: Website.SSLDTO) {
            onDownload(row);
        },
    },
    {
        label: i18n.global.t('commons.button.delete'),
        permission: true,
        click: function (row: Website.SSLDTO) {
            deletessl(row);
        },
        show: (row: Website.SSLDTO) => !shouldRevokeSSL(row),
    },
    {
        label: i18n.global.t('ssl.deleteAndRevoke'),
        permission: true,
        click: function (row: Website.SSLDTO) {
            deletessl(row);
        },
        show: shouldRevokeSSL,
    },
];

const onDownload = (ssl: Website.SSLDTO) => {
    loading.value = true;
    downloadFile({ id: ssl.id })
        .then((res) => {
            const downloadUrl = window.URL.createObjectURL(new Blob([res]));
            const a = document.createElement('a');
            a.style.display = 'none';
            a.href = downloadUrl;
            a.download = ssl.primaryDomain + '.zip';
            const event = new MouseEvent('click');
            a.dispatchEvent(event);
        })
        .finally(() => {
            loading.value = false;
        });
};

const changeSort = ({ order }) => {
    req.orderBy = order ? 'expire_date' : 'updated_at';
    req.order = order || 'descending';
    search();
};

const search = () => {
    const request = {
        page: paginationConfig.currentPage,
        pageSize: paginationConfig.pageSize,
        domain: req.domain,
        orderBy: req.orderBy,
        order: req.order || 'descending',
    };
    loading.value = true;
    searchSSL(request)
        .then((res) => {
            data.value = res.data.items || [];
            paginationConfig.total = res.data.total;
        })
        .finally(() => {
            loading.value = false;
        });
};

const searchByDomain = () => {
    paginationConfig.currentPage = 1;
    search();
};

const updateDesc = (row: Website.SSLDTO, bulr: Function) => {
    bulr();
    if (row.description && row.description.length > 128) {
        MsgError(i18n.global.t('commons.rule.length128Err'));
        return;
    }
    updateConfig(row);
};

const updateConfig = (row: Website.SSLDTO) => {
    loading.value = true;
    row.otherDomains = row.domains?.replace(/,/g, '\n');
    updateSSL(row)
        .then(() => {
            MsgSuccess(i18n.global.t('commons.msg.updateSuccess'));
            search();
        })
        .finally(() => {
            loading.value = false;
        });
};

const openAcmeAccount = () => {
    routerToNameWithQuery('SSL-ACME', { uncached: 'true' });
};
const openDnsAccount = () => {
    routerToNameWithQuery('SSL-DNS', { uncached: 'true' });
};
const openSSL = () => {
    sslCreateRef.value.acceptParams('create');
};
const onEdit = (row: Website.SSL) => {
    sslCreateRef.value.acceptParams('edit', row);
};

const openUpload = () => {
    sslUploadRef.value.acceptParams();
};
const openDetail = (id: number) => {
    detailRef.value.acceptParams(id);
};
const openLog = (id: number) => {
    logRef.value.acceptParams({ id: id, type: 'ssl', tail: true });
};
const openSSLLog = (row: Website.SSL) => {
    logRef.value.acceptParams({ id: row.id, type: 'ssl', tail: row.status === 'applying' });
};

const parsePushNodes = (nodes: string) => {
    return nodes
        ? nodes
              .split(',')
              .map((item) => item.trim())
              .filter((item) => item !== '')
        : [];
};

const executeTarget = ref<Website.SSLDTO>();
const executeOpen = ref(false);
const executing = ref(false);
const actions = reactive({ pushDir: false, execShell: false });

const canExecute = computed(() => !executing.value && (actions.pushDir || actions.execShell));

const submitExecute = async () => {
    if (!executeTarget.value?.updatedAt || !canExecute.value) return;
    executing.value = true;
    try {
        const { data: taskID } = await executeSSL({
            id: executeTarget.value.id,
            updatedAt: executeTarget.value.updatedAt,
            ...actions,
        });
        executeOpen.value = false;
        taskLogRef.value.openWithTaskID(taskID);
    } finally {
        executing.value = false;
    }
};

const openPush = (row: Website.SSLDTO) => {
    pushForm.value = {
        id: row.id,
        pushNode: true,
        pushNodes: parsePushNodes(row.nodes),
        syncDir: row.syncDir || '',
    };
    pushOpen.value = true;
};

const handlePushClose = () => {
    pushOpen.value = false;
    pushFormRef.value?.resetFields();
    pushForm.value = {
        id: 0,
        pushNode: true,
        pushNodes: [],
        syncDir: '',
    };
};

const submitPush = async () => {
    if (!pushForm.value.pushNode || pushForm.value.pushNodes.length === 0) {
        MsgError(i18n.global.t('commons.rule.requiredSelect'));
        return;
    }
    if (pushForm.value.syncDir.trim() && !pushForm.value.syncDir.trim().startsWith('/')) {
        MsgError(i18n.global.t('ssl.syncDirAbsolute'));
        return;
    }
    await pushFormRef.value?.validate();
    const taskID = newUUID();
    pushLoading.value = true;
    pushSSLToNode({
        id: pushForm.value.id,
        pushNode: pushForm.value.pushNode,
        nodes: pushForm.value.pushNodes.join(','),
        syncDir: pushForm.value.syncDir.trim(),
        taskID,
    })
        .then(() => {
            handlePushClose();
            taskLogRef.value.openWithTaskID(taskID);
            search();
        })
        .finally(() => {
            pushLoading.value = false;
        });
};

const openCA = () => {
    routerToNameWithQuery('SSL-CA', { uncached: 'true' });
};

const applySSL = (row: Website.SSLDTO) => {
    obtainRef.value.acceptParams({ ssl: row });
};

const deletessl = async (row: any) => {
    const isBatch = row == null;
    const deleteLabel = i18n.global.t(
        !isBatch && shouldRevokeSSL(row) ? 'ssl.deleteAndRevoke' : 'commons.button.delete',
    );
    let names = [];
    let params = {};
    if (isBatch) {
        names = selects.value.map((item: Website.SSLDTO) => item.primaryDomain);
        params = { ids: selects.value.map((item: Website.SSLDTO) => item.id) };
    } else {
        names = [row.primaryDomain];
        params = { ids: [row.id] };
    }

    opRef.value.acceptParams({
        title: deleteLabel,
        names: names,
        msg: isBatch
            ? i18n.global.t('ssl.deleteConfirm')
            : i18n.global.t('commons.msg.operatorHelper', [i18n.global.t('website.ssl'), deleteLabel]),
        api: deleteSSL,
        params: params,
    });
    search();
};

onMounted(() => {
    search();
});
</script>
