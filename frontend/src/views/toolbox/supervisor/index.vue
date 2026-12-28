<template>
    <div>
        <el-card v-if="showStopped" class="mask-prompt">
            <span>{{ $t('tool.supervisor.notStartWarn') }}</span>
        </el-card>
        <LayoutContent :title="$t('tool.supervisor.list', 2)" v-loading="loading">
            <template #prompt>
                <el-alert type="info" :closable="false">
                    <template #title>
                        {{ $t('toolbox.common.toolboxHelper') }}
                        <el-link class="ml-1 text-xs" @click="toDoc()" type="primary">
                            {{ $t('commons.button.helpDoc') }}
                        </el-link>
                    </template>
                </el-alert>
            </template>
            <template #app>
                <SuperVisorStatus
                    @setting="setting"
                    v-model:loading="loading"
                    @get-status="getStatus"
                    v-model:mask-show="maskShow"
                />
            </template>
            <template v-if="showTable" #leftToolBar>
                <el-button v-permission v-node-admin type="primary" @click="openCreate" :disabled="showStopped">
                    {{ $t('commons.button.create') }}
                </el-button>
            </template>
            <template v-if="showTable" #rightToolBar>
                <TableRefresh @search="search()" />
            </template>
            <template #main v-if="showTable">
                <ComplexTable :data="data" :class="{ mask: !supervisorStatus.isRunning }" v-loading="dataLoading">
                    <el-table-column
                        :label="$t('commons.table.name')"
                        fix
                        prop="name"
                        min-width="80px"
                        show-overflow-tooltip
                    ></el-table-column>
                    <el-table-column
                        :label="$t('tool.supervisor.command')"
                        prop="command"
                        min-width="100px"
                        fix
                        show-overflow-tooltip
                    ></el-table-column>
                    <el-table-column
                        :label="$t('tool.supervisor.dir')"
                        prop="dir"
                        min-width="100px"
                        fix
                        show-overflow-tooltip
                    >
                        <template #default="{ row }">
                            <el-button link type="primary" @click="routerToFileWithPath(row.dir)">
                                {{ row.dir }}
                            </el-button>
                        </template>
                    </el-table-column>
                    <el-table-column
                        :label="$t('tool.supervisor.user')"
                        prop="user"
                        show-overflow-tooltip
                        min-width="50px"
                    ></el-table-column>
                    <el-table-column
                        :label="$t('tool.supervisor.numprocs')"
                        prop="numprocs"
                        min-width="60px"
                    ></el-table-column>
                    <el-table-column :label="$t('tool.supervisor.manage')" min-width="80px">
                        <template #default="{ row }">
                            <div v-if="row.status && row.status.length > 0 && row.hasLoad">
                                <Status
                                    v-permission
                                    v-node-admin
                                    v-if="checkStatus(row.status) === 'RUNNING'"
                                    status="running"
                                    @click="operate('stop', row.name)"
                                />
                                <Status
                                    v-permission
                                    v-node-admin
                                    v-else-if="checkStatus(row.status) === 'WARNING'"
                                    status="unhealthy"
                                    @click="operate('restart', row.name)"
                                />
                                <Status
                                    v-else
                                    v-permission
                                    v-node-admin
                                    status="stopped"
                                    @click="operate('start', row.name)"
                                />
                            </div>
                            <div v-if="!row.hasLoad">
                                <el-button link loading></el-button>
                            </div>
                        </template>
                    </el-table-column>
                    <el-table-column :label="$t('commons.table.status')" min-width="60px">
                        <template #default="{ row }">
                            <div v-if="row.hasLoad">
                                <el-popover placement="bottom" :width="700" trigger="hover">
                                    <template #reference>
                                        <el-button type="primary" link v-if="row.status.length > 1">
                                            {{ $t('website.check') }}
                                        </el-button>
                                        <el-button type="primary" link v-else>
                                            <span>{{ $t('tool.supervisor.' + row.status[0].status) }}</span>
                                        </el-button>
                                    </template>
                                    <el-table :data="row.status" :tooltip-options="TABLE_OVERFLOW_TOOLTIP_OPTIONS">
                                        <el-table-column
                                            property="name"
                                            :label="$t('commons.table.name')"
                                            show-overflow-tooltip
                                        />
                                        <el-table-column
                                            property="status"
                                            :label="$t('tool.supervisor.statusCode')"
                                            width="100px"
                                        />
                                        <el-table-column property="PID" label="PID" width="120px">
                                            <template #default="scope">
                                                <el-button
                                                    link
                                                    type="primary"
                                                    v-if="scope.row.PID != ''"
                                                    @click="processDetailRef.acceptParams(scope.row.PID)"
                                                >
                                                    {{ scope.row.PID }}
                                                </el-button>
                                            </template>
                                        </el-table-column>
                                        <el-table-column
                                            property="uptime"
                                            :label="$t('tool.supervisor.uptime')"
                                            width="100px"
                                        />
                                        <el-table-column
                                            property="msg"
                                            :label="$t('commons.table.message')"
                                            show-overflow-tooltip
                                        />
                                    </el-table>
                                </el-popover>
                            </div>
                            <div v-if="!row.hasLoad">
                                <el-button link loading></el-button>
                            </div>
                        </template>
                    </el-table-column>
                    <fu-table-operations
                        :ellipsis="6"
                        :buttons="buttons"
                        :label="$t('commons.table.operate')"
                        :fixed="isMobile ? false : 'right'"
                        width="330px"
                        fix
                    />
                </ComplexTable>
            </template>
            <ConfigSuperVisor v-if="setSuperVisor" />
        </LayoutContent>
        <Create ref="createRef" @close="search"></Create>
        <File ref="fileRef" @search="search"></File>
        <Log ref="logRef" @close="search" />
        <ProcessDetail ref="processDetailRef" />
    </div>
</template>

<script setup lang="ts">
import { TABLE_OVERFLOW_TOOLTIP_OPTIONS } from '@/components/table/shared';
import Log from './log/index.vue';

import SuperVisorStatus from './status/index.vue';
import { ref } from 'vue';
import ConfigSuperVisor from './config/index.vue';
import { computed, onMounted } from 'vue';
import Create from './create/index.vue';
import File from './file/index.vue';
import ProcessDetail from '@/views/host/process/process/detail/index.vue';
import { getSupervisorProcess, operateSupervisorProcess } from '@/api/modules/host-tool';
import { useGlobalStore } from '@/composables/useGlobalStore';
import i18n from '@/lang';
import { getSupervisorAction } from '@/utils/supervisor';
import { HostTool } from '@/api/interface/host-tool';
import { MsgSuccess } from '@/utils/message';
import { routerToFileWithPath } from '@/utils/router';

const { docsUrl, isMobile } = useGlobalStore();

const loading = ref(false);
const setSuperVisor = ref(false);
const createRef = ref();
const fileRef = ref();
const logRef = ref();
const processDetailRef = ref();
const data = ref();
const maskShow = ref(true);
const supervisorStatus = ref({
    maskShow: true,
    isExist: false,
    isRunning: false,
    init: true,
});
const dataLoading = ref(false);

const setting = () => {
    setSuperVisor.value = true;
};

const getStatus = (status: any) => {
    supervisorStatus.value = status;
    search();
};

const showStopped = computed((): boolean => {
    if (supervisorStatus.value.init || setSuperVisor.value) {
        return false;
    }
    if (supervisorStatus.value.isExist && !supervisorStatus.value.isRunning && maskShow.value) {
        return true;
    }
    return false;
});

const showTable = computed((): boolean => {
    if (supervisorStatus.value.init || setSuperVisor.value || !supervisorStatus.value.isExist) {
        return false;
    }
    if (supervisorStatus.value.isExist && !setSuperVisor.value) {
        return true;
    }
    return true;
});

const openCreate = () => {
    createRef.value.acceptParams();
};

const search = async () => {
    if (!supervisorStatus.value.isExist) {
        return;
    }

    let needLoadStatus = false;
    dataLoading.value = true;
    try {
        const res = await getSupervisorProcess();
        data.value = res.data;
        for (const process of data.value) {
            if (process.status && process.status.length > 0) {
                process.hasLoad = true;
            } else {
                process.hasLoad = false;
                needLoadStatus = true;
            }
        }
        if (supervisorStatus.value.isRunning && needLoadStatus) {
            setTimeout(loadStatus, 1000);
        }
    } catch (error) {
    } finally {
        dataLoading.value = false;
    }
};

const loadStatus = async () => {
    let needLoadStatus = false;
    try {
        const res = await getSupervisorProcess();
        const stats = res.data || [];
        for (const process of data.value) {
            for (const item of stats) {
                if (process.name === item.name) {
                    if (item.status && item.status.length > 0) {
                        process.status = item.status;
                        process.hasLoad = true;
                    } else {
                        needLoadStatus = true;
                    }
                }
            }
        }
        if (supervisorStatus.value.isRunning && needLoadStatus) {
            setTimeout(loadStatus, 2000);
        }
    } catch (error) {}
};

const checkStatus = (status: HostTool.ProcessStatus[]): string => {
    if (!status || status.length === 0) return 'STOPPED';

    const statusCounts = status.reduce(
        (acc, curr) => {
            acc[curr.status] = (acc[curr.status] || 0) + 1;
            return acc;
        },
        {} as Record<string, number>,
    );

    if (statusCounts['STARTING']) return 'STARTING';
    if (statusCounts['RUNNING'] === status.length) return 'RUNNING';
    if (statusCounts['RUNNING'] > 0) return 'WARNING';
    return 'STOPPED';
};

const operate = async (operation: string, name: string) => {
    try {
        ElMessageBox.confirm(
            i18n.global.t('tool.supervisor.operatorHelper', [name, i18n.global.t('commons.operate.' + operation)]),
            i18n.global.t('commons.operate.' + operation),
            {
                confirmButtonText: i18n.global.t('commons.button.confirm'),
                cancelButtonText: i18n.global.t('commons.button.cancel'),
                type: 'info',
            },
        )
            .then(() => {
                loading.value = true;
                operateSupervisorProcess({ operate: operation, name: name })
                    .then(() => {
                        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
                        search();
                    })
                    .catch(() => {})
                    .finally(() => {
                        loading.value = false;
                    });
            })
            .catch(() => {});
    } catch (error) {}
};

const getFile = (name: string, file: string) => {
    fileRef.value.acceptParams(name, file, 'get');
};

const openLog = (name: string) => {
    logRef.value.acceptParams(name);
};

const edit = (row: HostTool.SupervisorProcess) => {
    createRef.value.acceptParams('update', row);
};

const buttons = [
    {
        label: i18n.global.t('commons.button.edit'),
        permission: true,
        nodeAdmin: true,
        click: function (row: HostTool.SupervisorProcess) {
            edit(row);
        },
    },
    {
        label: i18n.global.t('website.sourceFile'),
        permission: true,
        nodeAdmin: true,
        click: function (row: HostTool.SupervisorProcess) {
            getFile(row.name, 'config');
        },
    },
    {
        label: i18n.global.t('commons.button.log'),
        click: function (row: HostTool.SupervisorProcess) {
            openLog(row.name);
        },
    },
    ...['start', 'stop'].map((action) => ({
        label: i18n.global.t('commons.operate.' + action),
        permission: true as const,
        nodeAdmin: true,
        show: (row: HostTool.SupervisorProcess) => getSupervisorAction(row.status) === action,
        click: (row: HostTool.SupervisorProcess) => operate(action, row.name),
    })),
    {
        label: i18n.global.t('commons.button.restart'),
        permission: true,
        nodeAdmin: true,
        click: function (row: HostTool.SupervisorProcess) {
            operate('restart', row.name);
        },
    },
    {
        label: i18n.global.t('commons.button.delete'),
        permission: true,
        nodeAdmin: true,
        click: function (row: HostTool.SupervisorProcess) {
            operate('delete', row.name);
        },
    },
];

const toDoc = () => {
    window.open(docsUrl.value + '/user_manual/toolbox/supervisor/', '_blank', 'noopener,noreferrer');
};

onMounted(() => {
    search();
});
</script>
