<template>
    <div>
        <NoSuchService v-if="backendUnavailable" :name="backendName">
            <i18n-t keypath="firewall.selectedBackendNotInstalled" tag="span">
                <template #backend>{{ backendName }}</template>
                <template #library>
                    <button type="button" class="firewall-backend-link" @click="goToScriptLibrary">
                        {{ $t('cronjob.library.library') }}
                    </button>
                </template>
                <template #settings>
                    <button type="button" class="firewall-backend-link" @click="goToFirewallSetting">
                        {{ $t('commons.button.set') }}
                    </button>
                </template>
            </i18n-t>
        </NoSuchService>
        <div class="app-status card-interval" v-else-if="baseInfo.isExist">
            <el-card>
                <div class="flex w-full flex-col gap-4 md:flex-row">
                    <div class="flex flex-wrap gap-4 ml-3">
                        <el-tag effect="dark" type="success">{{ baseInfo.name }}</el-tag>
                        <Status
                            v-if="isServiceBackend"
                            class="mt-0.5"
                            :status="baseInfo.isActive ? 'enable' : 'disable'"
                        />
                        <el-tag>{{ $t('app.version') }}: {{ baseInfo.version }}</el-tag>
                        <FamilyIssues
                            :subsystem="isDirectForward ? 'forwarding' : 'system'"
                            :backend="backendName as Firewall.Provider"
                            :issues="familyActions"
                            :disabled="lifecycleBusy"
                            @complete="loadBaseInfo"
                        />
                    </div>
                    <div class="mt-0.5">
                        <template v-if="isServiceBackend">
                            <el-button
                                v-permission
                                v-node-admin
                                type="primary"
                                v-if="baseInfo.isActive"
                                :disabled="lifecycleBusy"
                                @click="onOperate('stop')"
                                link
                            >
                                {{ $t('commons.button.stop') }}
                            </el-button>
                            <el-tooltip
                                v-if="!baseInfo.isActive"
                                :content="$t('firewall.firewallNotStart')"
                                placement="bottom"
                            >
                                <el-button
                                    v-permission
                                    v-node-admin
                                    type="primary"
                                    :disabled="lifecycleBusy"
                                    @click="onInit"
                                    link
                                >
                                    {{ $t('commons.button.start') }}
                                </el-button>
                            </el-tooltip>
                            <el-divider direction="vertical" />
                            <el-button
                                v-permission
                                v-node-admin
                                type="primary"
                                :disabled="lifecycleBusy"
                                @click="onOperate('restart')"
                                link
                            >
                                {{ $t('commons.button.restart') }}
                            </el-button>
                            <template v-if="baseInfo.lifecycleTaskID">
                                <el-divider direction="vertical" />
                                <el-button type="primary" link @click="openLifecycleTask">
                                    {{ $t('commons.status.executing') }}
                                    <el-icon class="ml-1"><Document /></el-icon>
                                </el-button>
                            </template>
                        </template>
                        <template v-if="isDirectManaged">
                            <el-divider
                                v-if="
                                    isDirectBase
                                        ? anyFamilyBound || allAvailableFamiliesInitialized || !anyFamilyInitialized
                                        : !anyFamilyBound
                                "
                                direction="vertical"
                            />
                            <template v-if="isDirectBase">
                                <el-button
                                    v-if="anyFamilyBound"
                                    v-permission
                                    v-node-admin
                                    type="primary"
                                    link
                                    @click="onUnBind"
                                >
                                    {{ $t('commons.button.unbind') }}
                                </el-button>
                                <el-button
                                    v-else-if="allAvailableFamiliesInitialized"
                                    v-permission
                                    v-node-admin
                                    type="primary"
                                    link
                                    @click="onBind"
                                >
                                    {{ $t('commons.button.bind') }}
                                </el-button>
                                <el-tooltip
                                    v-else-if="!anyFamilyInitialized"
                                    :content="initActionHelper"
                                    placement="bottom"
                                >
                                    <el-button v-permission v-node-admin type="primary" link @click="onInit">
                                        {{ $t('commons.button.init') }}
                                    </el-button>
                                </el-tooltip>
                            </template>
                            <el-tooltip
                                v-else-if="isDirectForward && !anyFamilyBound"
                                :content="initActionHelper"
                                placement="bottom"
                            >
                                <el-button v-permission v-node-admin type="primary" link @click="onInit">
                                    {{ $t('commons.button.init') }}
                                </el-button>
                            </el-tooltip>
                        </template>
                        <slot name="actions" />
                    </div>
                </div>
            </el-card>
            <el-alert
                v-if="props.currentTab === 'base' && baseInfo.conflictBackend"
                class="mt-3"
                type="warning"
                show-icon
                :closable="false"
                :title="$t('firewall.directBackendConflictWarning', [backendName, baseInfo.conflictBackend])"
            />
        </div>
        <DialogPro
            v-model="operationVisible"
            class="firewall-rule-dialog firewall-lifecycle-dialog"
            :title="$t('firewall.firewallHelper', [$t('commons.button.' + operation)])"
        >
            <template #content>
                <el-form class="firewall-rule-dialog__docker" label-position="top" @submit.prevent>
                    <el-form-item :label="$t('firewall.dockerRestart')">
                        <el-radio-group v-model="withDockerRestart">
                            <el-radio :value="true">{{ $t('setting.restartNow') }}</el-radio>
                            <el-radio :value="false">{{ $t('setting.restartLater') }}</el-radio>
                        </el-radio-group>
                        <p class="firewall-rule-dialog__docker-helper">
                            {{ $t(withDockerRestart ? 'xpack.node.syncProxyHelper1' : 'xpack.node.syncProxyHelper2') }}
                        </p>
                    </el-form-item>
                </el-form>
            </template>
            <template #footer>
                <div class="firewall-rule-dialog__confirmation">
                    <span>{{ $t('firewall.' + operation + 'FirewallHelper') }}</span>
                </div>
                <el-button @click="operationVisible = false">{{ $t('commons.button.cancel') }}</el-button>
                <el-button type="primary" @click="onSubmit">{{ $t('commons.button.confirm') }}</el-button>
            </template>
        </DialogPro>
        <TaskLog ref="taskLogRef" @close="handleInitializationTaskClose" />
        <RuleInitialize
            ref="initializeRef"
            @initialize="initializeOnly"
            @restore="onOperate('start', $event)"
            @complete="loadBaseInfo"
        >
            <template v-if="isServiceBackend && dockerStatus" #before-options>
                <el-form class="firewall-rule-dialog__docker" label-position="top" @submit.prevent>
                    <el-form-item :label="$t('firewall.dockerRestart')">
                        <el-radio-group v-model="withDockerRestart">
                            <el-radio :value="true">{{ $t('setting.restartNow') }}</el-radio>
                            <el-radio :value="false">{{ $t('setting.restartLater') }}</el-radio>
                        </el-radio-group>
                        <p class="firewall-rule-dialog__docker-helper">
                            {{ $t(withDockerRestart ? 'xpack.node.syncProxyHelper1' : 'xpack.node.syncProxyHelper2') }}
                        </p>
                    </el-form-item>
                </el-form>
            </template>
            <template v-if="isServiceBackend" #confirmation>
                <div class="firewall-rule-dialog__confirmation">
                    <span>{{ $t('firewall.startFirewallHelper') }}</span>
                </div>
            </template>
        </RuleInitialize>
    </div>
</template>

<script lang="ts" setup>
import { Firewall } from '@/api/interface/firewall';
import {
    enableForwarding,
    loadFireBaseInfo,
    loadForwardBaseInfo,
    operateFilterChain,
    operateFire,
} from '@/api/modules/firewall';
import i18n from '@/lang';
import NoSuchService from '@/components/layout-content/no-such-service.vue';
import DialogPro from '@/components/dialog-pro/index.vue';
import { MsgSuccess } from '@/utils/message';
import { ElMessageBox } from 'element-plus';
import { computed, nextTick, onBeforeUnmount, ref } from 'vue';
import { loadDockerStatus } from '@/api/modules/container';
import { Document } from '@element-plus/icons-vue';
import { routerToName, routerToNameWithQuery } from '@/utils/router';
import TaskLog from '@/components/log/task/index.vue';
import FamilyIssues from '@/views/host/firewall/components/family-issues.vue';
import RuleInitialize from '@/views/host/firewall/components/rule-initialize.vue';
import { newUUID } from '@/utils/id';
import { useGlobalStore } from '@/composables/useGlobalStore';

const props = defineProps({
    currentTab: String,
});
const { docsUrl, isIntl } = useGlobalStore();

const goToFirewallSetting = () => routerToName('FirewallSetting');
const goToScriptLibrary = () => routerToNameWithQuery('Library', { uncached: 'true' });

const baseInfo = ref<Firewall.FirewallBase>({
    isActive: false,
    isExist: true,
    isInit: false,
    isBind: false,
    name: '',
    backend: '',
    conflictBackend: '',
    version: '',
    pingStatus: '',
    reason: '',
    ipv4: { available: false, initialized: false, bound: false },
    ipv6: { available: false, initialized: false, bound: false },
});
const operationVisible = ref(false);
const operation = ref('restart');
const restoreBackupFile = ref('');
const dockerStatus = ref();
const withDockerRestart = ref(false);
const taskLogRef = ref();
const lifecycleSubmitting = ref(false);
const lifecycleBusy = computed(() => lifecycleSubmitting.value || !!baseInfo.value.lifecycleTaskID);
let disposed = false;
let baseInfoRequestID = 0;
const backendName = computed(() => baseInfo.value.backend || baseInfo.value.name);
const backendUnavailable = computed(() => baseInfo.value.reason === 'backend_not_installed' || !baseInfo.value.isExist);
const isServiceBackend = computed(() => backendName.value === 'firewalld' || backendName.value === 'ufw');
const isDirectBase = computed(
    () => props.currentTab === 'base' && (backendName.value === 'iptables' || backendName.value === 'nftables'),
);
const isDirectForward = computed(
    () => props.currentTab === 'forward' && (backendName.value === 'iptables' || backendName.value === 'nftables'),
);
const isDirectManaged = computed(() => isDirectBase.value || isDirectForward.value);
const familyStatuses = computed(() =>
    (
        [
            { family: 'IPv4', status: baseInfo.value.ipv4 },
            { family: 'IPv6', status: baseInfo.value.ipv6 },
        ] as const
    ).filter((item) => item.family === 'IPv4' || baseInfo.value.ipv6Enabled !== false),
);
const availableFamilies = computed(() => familyStatuses.value.filter((item) => item.status.available));
const anyFamilyInitialized = computed(() => availableFamilies.value.some((item) => item.status.initialized));
const allAvailableFamiliesInitialized = computed(
    () => availableFamilies.value.length > 0 && availableFamilies.value.every((item) => item.status.initialized),
);
const anyFamilyBound = computed(() => availableFamilies.value.some((item) => item.status.bound));
interface FamilyIssue extends Firewall.BackendFamilyStatus {
    family: 'IPv4' | 'IPv6';
}
const managedChainName = computed(() => (props.currentTab === 'forward' ? '1PANEL_FORWARD' : '1PANEL_BASIC'));
const familyIssues = computed<FamilyIssue[]>(() => {
    if (!isDirectManaged.value) return [];
    if (!anyFamilyInitialized.value && !familyStatuses.value.some((item) => item.status.partial)) return [];
    if (isDirectForward.value) {
        if (familyStatuses.value.every((item) => item.status.bound && !item.status.reason)) return [];
        return familyStatuses.value
            .filter(
                (item) =>
                    !item.status.available || !item.status.initialized || !item.status.bound || item.status.reason,
            )
            .map((item) => ({ family: item.family, ...item.status }));
    }
    return familyStatuses.value
        .filter((item) => !item.status.available || !item.status.initialized || !item.status.bound)
        .map((item) => ({
            family: item.family,
            available: item.status.available,
            initialized: item.status.initialized,
            partial: item.status.partial,
            bound: item.status.bound,
        }));
});
const familyActions = computed(() =>
    familyIssues.value.map((issue) => {
        let action: 'initialize' | 'repair' | 'bind' | undefined;
        if (issue.available && (!issue.reason || issue.reason === 'ipv6_forwarding_not_enabled') && !issue.bound) {
            action = issue.partial ? 'repair' : !issue.initialized ? 'initialize' : 'bind';
        }
        return {
            family: issue.family === 'IPv6' ? ('ipv6' as const) : ('ipv4' as const),
            message: familyIssueText(issue),
            helpUrl:
                issue.available && issue.reason === 'ipv6_ra_required'
                    ? `${docsUrl.value}/user_manual/${isIntl.value ? 'system' : 'hosts'}/firewall`
                    : undefined,
            action,
        };
    }),
);
const familyIssueText = (issue: FamilyIssue) => {
    if (!issue.available) return i18n.global.t('firewall.familyUnsupported', [issue.family]);
    if (issue.reason === 'ipv6_ra_required') {
        return i18n.global.t('firewall.ipv6RARisk');
    }
    if (issue.reason === 'ipv6_ra_check_failed') return i18n.global.t('firewall.ipv6RACheckFailed');
    if (issue.partial) return i18n.global.t('firewall.familyIncomplete', [issue.family]);
    if (issue.reason === 'ipv6_forwarding_not_enabled') return i18n.global.t('firewall.ipv6ForwardingOnDemand');
    const status = i18n.global.t(
        !issue.initialized ? 'firewall.notInitialized' : issue.bound ? 'commons.status.bound' : 'commons.status.unbind',
    );
    return i18n.global.t('firewall.familyChainIssue', [issue.family, managedChainName.value, status]);
};
const initActionHelper = computed(() => {
    if (props.currentTab === 'forward' && baseInfo.value.isInit && !baseInfo.value.isBind) {
        return `${baseInfo.value.name || backendName.value}: ${i18n.global.t('commons.status.unbind')}`;
    }
    return `${baseInfo.value.name || backendName.value}: ${i18n.global.t('firewall.notInitialized')}`;
});

const acceptParams = (): void => {
    loadBaseInfo();
    loadDocker();
};
const emit = defineEmits([
    'search',
    'update:is-active',
    'update:is-bind',
    'update:is-init',
    'update:loading',
    'update:name',
    'update:version',
    'update:ipv6-enabled',
]);

const loadBaseInfo = async () => {
    if (disposed) return;
    const requestID = ++baseInfoRequestID;
    try {
        const res = await (props.currentTab === 'forward' ? loadForwardBaseInfo() : loadFireBaseInfo(props.currentTab));
        if (disposed || requestID !== baseInfoRequestID) return;
        baseInfo.value = {
            ...res.data,
            ipv4: res.data.ipv4 || { available: true, initialized: res.data.isInit, bound: res.data.isBind },
            ipv6: res.data.ipv6 || { available: false, initialized: false, bound: false },
        };
        if (backendUnavailable.value) {
            emit('update:name', '-');
            emit('update:is-active', false);
            emit('update:is-init', false);
            emit('update:is-bind', false);
            emit('update:version', '');
            emit('update:loading', false);
            return;
        }
        emit('update:name', backendName.value);
        emit('update:is-active', baseInfo.value.isActive);
        emit('update:is-init', isDirectManaged.value ? anyFamilyInitialized.value : baseInfo.value.isInit);
        emit('update:is-bind', isDirectManaged.value ? anyFamilyBound.value : baseInfo.value.isBind);
        emit('update:version', baseInfo.value.version);
        emit('update:ipv6-enabled', baseInfo.value.ipv6Enabled !== false);

        if (!baseInfo.value.lifecycleTaskID) {
            await nextTick();
            emit('search');
        } else {
            emit('update:loading', false);
        }
    } catch {
        if (disposed || requestID !== baseInfoRequestID) return;
        emit('update:loading', false);
        emit('update:is-init', false);
        emit('update:name', '-');
        emit('update:version', '');
    }
};

const loadDocker = async () => {
    const res = await loadDockerStatus();
    dockerStatus.value = res.data.isActive;
};

const initializeRef = ref<InstanceType<typeof RuleInitialize>>();

const onInit = async () => {
    if (lifecycleBusy.value) return;
    if (isServiceBackend.value) withDockerRestart.value = !!dockerStatus.value;
    const name = baseInfo.value.name || backendName.value;
    const message = isServiceBackend.value
        ? i18n.global.t('firewall.startWithBackupHelper')
        : props.currentTab === 'base' && baseInfo.value.conflictBackend
          ? i18n.global.t('firewall.initDirectBackendConflictMsg', [name, baseInfo.value.conflictBackend])
          : i18n.global.t('firewall.initMsg', [name]);
    await initializeRef.value?.acceptParams(
        message,
        true,
        props.currentTab === 'forward' ? 'forwarding' : 'system',
        isServiceBackend.value,
    );
};

const initializeOnly = async () => {
    if (props.currentTab === 'base' && !isDirectBase.value) {
        await onOperate('start');
        return;
    }
    const result =
        props.currentTab === 'base'
            ? (await operateFilterChain('1PANEL_BASIC', 'init-base', newUUID())).data
            : (await enableForwarding(newUUID())).data;
    if (result.queued && result.taskID) {
        taskLogRef.value?.openWithTaskID(result.taskID, true);
        return;
    }
    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    await loadBaseInfo();
};

const handleInitializationTaskClose = () => {
    loadBaseInfo();
};

const onBind = async () => {
    try {
        await ElMessageBox.confirm(i18n.global.t('firewall.bindHelper'), i18n.global.t('commons.button.bind'), {
            confirmButtonText: i18n.global.t('commons.button.confirm'),
            cancelButtonText: i18n.global.t('commons.button.cancel'),
        });
    } catch {
        return;
    }
    await operateFilterChain('1PANEL_BASIC', 'bind-base');
    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    await loadBaseInfo();
};

const onUnBind = async () => {
    try {
        await ElMessageBox.confirm(i18n.global.t('firewall.unbindHelper'), i18n.global.t('commons.button.unbind'), {
            confirmButtonText: i18n.global.t('commons.button.confirm'),
            cancelButtonText: i18n.global.t('commons.button.cancel'),
        });
    } catch {
        return;
    }
    await operateFilterChain('1PANEL_BASIC', 'unbind-base');
    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    await loadBaseInfo();
};

const onOperate = async (op: string, backupFile = '') => {
    if (lifecycleBusy.value) return;
    operation.value = op;
    restoreBackupFile.value = backupFile;
    if (op === 'start') {
        await submitLifecycleOperation(!!dockerStatus.value && withDockerRestart.value);
    } else if (backendName.value === 'iptables' || backendName.value === 'nftables' || !dockerStatus.value) {
        await submitLifecycleOperation(false);
    } else {
        withDockerRestart.value = true;
        operationVisible.value = true;
    }
};

const onSubmit = async () => {
    operationVisible.value = false;
    await submitLifecycleOperation(withDockerRestart.value);
};

const openLifecycleTask = () => {
    if (baseInfo.value.lifecycleTaskID) {
        taskLogRef.value?.openWithTaskID(baseInfo.value.lifecycleTaskID, true);
    }
};

const submitLifecycleOperation = async (restartDocker: boolean) => {
    if (lifecycleBusy.value) return;
    lifecycleSubmitting.value = true;
    emit('update:loading', true);
    try {
        const result = (await operateFire(operation.value, restartDocker, restoreBackupFile.value || undefined)).data;
        if (disposed) return;
        if (result?.queued && result.taskID) {
            baseInfo.value.lifecycleTaskID = result.taskID;
            emit('update:loading', false);
            openLifecycleTask();
            return;
        }
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        await loadBaseInfo();
    } catch {
        if (!disposed) await loadBaseInfo();
    } finally {
        lifecycleSubmitting.value = false;
    }
};

onBeforeUnmount(() => {
    disposed = true;
});

defineExpose({
    acceptParams,
    openInitialization: onInit,
});
</script>
