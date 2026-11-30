<template>
    <DrawerPro
        v-model="open"
        :header="$t('commons.button.' + operateReq.operate)"
        :resource="resourceName"
        @close="handleClose"
    >
        <div v-loading="loading || loadingVersions">
            <el-descriptions direction="vertical">
                <el-descriptions-item>
                    <el-link @click="toLink(app.website)">
                        <el-icon><OfficeBuilding /></el-icon>
                        <span>{{ $t('app.appOfficeWebsite') }}</span>
                    </el-link>
                </el-descriptions-item>
                <el-descriptions-item>
                    <el-link @click="toLink(app.document)">
                        <el-icon><Document /></el-icon>
                        <span>{{ $t('app.document') }}</span>
                    </el-link>
                </el-descriptions-item>
                <el-descriptions-item>
                    <el-link @click="toLink(app.github)">
                        <el-icon><Link /></el-icon>
                        <span>{{ $t('app.github') }}</span>
                    </el-link>
                </el-descriptions-item>
            </el-descriptions>
            <el-form @submit.prevent ref="updateRef" :rules="rules" label-position="top" :model="operateReq">
                <el-form-item :label="$t('app.versionSelect')" prop="detailId">
                    <el-select v-model="operateReq.version" @change="getVersions(operateReq.version)">
                        <el-option
                            v-if="operateReq.operate == 'ignore'"
                            :value="'all'"
                            :label="$t('commons.table.all') + $t('app.version')"
                        ></el-option>
                        <el-option
                            v-for="(version, index) in versions"
                            :key="index"
                            :value="version.version"
                            :label="version.version"
                        ></el-option>
                    </el-select>
                    <el-button
                        v-if="operateReq.operate === 'upgrade' && !composeReady && !loadingVersions"
                        class="mt-2"
                        @click="getVersions(operateReq.version)"
                    >
                        {{ $t('commons.button.retry') }}
                    </el-button>
                </el-form-item>
                <el-alert
                    v-if="showOpenclawHttpRollbackNotice"
                    type="warning"
                    :closable="false"
                    show-icon
                    class="upgrade-notice"
                >
                    <template #title>{{ $t('app.openclawHttpsUpgradeNoticeTitle') }}</template>
                    <div class="upgrade-notice-content">
                        <div>1. {{ $t('app.openclawHttpsUpgradeNoticeItem1') }}</div>
                        <div>2. {{ $t('app.openclawHttpsUpgradeNoticeItem2') }}</div>
                    </div>
                </el-alert>
                <template v-if="feishuLegacy && operateReq.operate === 'upgrade' && composeReady">
                    <el-alert
                        class="mb-4"
                        type="warning"
                        :closable="false"
                        :title="$t('aiTools.agents.feishuUpgradeNotice')"
                    />
                    <FeishuTransition
                        v-if="feishuConfigured"
                        v-model:streaming="feishuTransition.streaming"
                        v-model:group-session-scope="feishuTransition.groupSessionScope"
                        v-model:require-mention="feishuTransition.requireMention"
                    />
                </template>
                <el-form-item prop="backup" v-if="operateReq.operate === 'upgrade'">
                    <el-checkbox v-model="operateReq.backup" :disabled="feishuLegacy" :label="$t('app.backupApp')" />
                    <span class="input-help">
                        <el-text type="warning">{{ $t('app.backupAppHelper') }}</el-text>
                    </span>
                </el-form-item>
                <el-form-item prop="pullImage" v-if="operateReq.operate === 'upgrade'">
                    <el-checkbox v-model="operateReq.pullImage" :label="$t('app.pullImage')" size="large" />
                    <span class="input-help">{{ $t('app.pullImageHelper') }}</span>
                </el-form-item>
                <el-form-item prop="deleteImage" v-if="operateReq.operate === 'upgrade'">
                    <el-checkbox v-model="operateReq.deleteImage" :label="$t('app.upgradeDeleteImage')" />
                </el-form-item>
            </el-form>
            <div v-if="operateReq.operate === 'upgrade' && composeReady">
                <el-text type="warning" v-if="currentTemplateUnavailable">
                    {{ $t('app.currentTemplateUnavailable') }}
                </el-text>
                <el-text type="danger" v-else-if="isEdit">{{ $t('app.isEdirWarn') }}</el-text>
                <el-text type="warning" v-else>{{ $t('app.upgradeWarn') }}</el-text>
                <div>
                    <el-button @click="openDiff()" :type="isEdit ? 'warning' : 'primary'">
                        {{ $t('app.showDiff') }}
                    </el-button>
                </div>
                <el-checkbox v-model="useNewCompose" :label="$t('app.useCustom')" size="large" />
                <div v-if="useNewCompose">
                    <el-text type="danger" v-if="!isEdit">{{ $t('app.useCustomHelper') }}</el-text>
                    <CodemirrorPro v-model="newCompose" mode="yaml"></CodemirrorPro>
                </div>
            </div>
        </div>
        <template #footer>
            <el-button @click="handleClose" :disabled="loading">{{ $t('commons.button.cancel') }}</el-button>
            <el-button
                type="primary"
                @click="onOperate"
                :disabled="
                    versions == null ||
                    loading ||
                    loadingVersions ||
                    (operateReq.operate === 'upgrade' && !composeReady)
                "
            >
                {{ $t('commons.button.confirm') }}
            </el-button>
        </template>
        <Diff ref="composeDiffRef" @confirm="getNewCompose" />
    </DrawerPro>
    <TaskLog ref="taskLogRef" />
</template>
<script lang="ts" setup>
import Diff from './diff/index.vue';
import TaskLog from '@/components/log/task/index.vue';
import CodemirrorPro from '@/components/codemirror-pro/index.vue';

import { App } from '@/api/interface/app';
import { AI } from '@/api/interface/ai';
import FeishuTransition from '@/views/ai/agents/agent/config/tabs/channels/components/feishu-transition.vue';
import { getAppInstallParams, getAppUpdateVersions, ignoreUpgrade, installedOp } from '@/api/modules/app';
import { getAppStoreConfig } from '@/api/modules/setting';
import { isOpenclawCurrentHTTPVersion, isOpenclawHTTPSWindowVersion } from '@/utils/agent';
import i18n from '@/lang';
import { ElMessageBox, FormInstance } from 'element-plus';
import { computed, onBeforeUnmount, reactive, ref } from 'vue';
import { MsgError, MsgSuccess } from '@/utils/message';
import { Rules } from '@/global/form-rules';
import bus from '@/global/bus';
import { v4 as uuidv4 } from 'uuid';
import { useGlobalStore } from '@/composables/useGlobalStore';
const { currentNode } = useGlobalStore();

const composeDiffRef = ref();
const updateRef = ref<FormInstance>();
const open = ref(false);
const loading = ref(false);
const loadingVersions = ref(false);
const composeReady = ref(false);
const currentComposeReady = ref(false);
let versionRequest = 0;
const versions = ref<App.VersionDetail[]>();
const operateReq = reactive({
    detailId: 0,
    operate: 'upgrade',
    installId: 0,
    backup: true,
    pullImage: true,
    deleteImage: false,
    version: '',
    dockerCompose: '',
    taskID: '',
    feishuTransition: undefined as AI.AgentFeishuTransition | undefined,
});
const feishuLegacy = ref(false);
const feishuConfigured = ref(false);
const feishuTransition = reactive<AI.AgentFeishuTransition>({
    confirmed: false,
    streaming: false,
    groupSessionScope: 'group',
    requireMention: 'true',
});
const resourceName = ref('');
const rules = ref<any>({
    detailId: [Rules.requiredSelect],
});
const app = ref();
const oldContent = ref('');
const newContent = ref('');
const em = defineEmits(['close']);
const handleClose = () => {
    versionRequest++;
    loadingVersions.value = false;
    composeReady.value = false;
    open.value = false;
    em('close', open.value);
};

const newCompose = ref('');
const useNewCompose = ref(false);
const appInstallID = ref(0);
const taskLogRef = ref();
const ignoreAppReq = reactive({
    appID: 0,
    appDetailID: 0,
    scope: 'app',
});
const isEdit = ref(false);
const currentTemplateUnavailable = ref(false);
const node = ref('');
const currentVersion = ref('');
const currentAppKey = ref('');

const showOpenclawHttpRollbackNotice = computed(() => {
    return (
        operateReq.operate === 'upgrade' &&
        currentAppKey.value === 'openclaw' &&
        isOpenclawHTTPSWindowVersion(currentVersion.value) &&
        isOpenclawCurrentHTTPVersion(operateReq.version)
    );
});

const toLink = (link: string) => {
    window.open(link, '_blank');
};

const openDiff = async () => {
    if (!composeReady.value) {
        await getVersions(operateReq.version);
    }
    if (!composeReady.value) return;
    composeDiffRef.value.acceptParams(oldContent.value, newContent.value);
};

const getNewCompose = (compose: string) => {
    if (compose !== '') {
        newCompose.value = compose;
        useNewCompose.value = true;
    } else {
        newCompose.value = newContent.value;
        useNewCompose.value = false;
    }
};

const initData = async () => {
    const request = versionRequest;
    const config = await getAppStoreConfig(node.value);
    if (request !== versionRequest) return false;
    newCompose.value = '';
    useNewCompose.value = false;
    operateReq.backup = config.data.upgradeBackup == 'Enable';
    operateReq.pullImage = true;
    operateReq.deleteImage = config.data.upgradeDeleteImage == 'Enable';
    operateReq.dockerCompose = '';
    return true;
};

const acceptParams = async (appInstall: App.AppInstallDto, op: string, opNode?: string) => {
    versionRequest++;
    composeReady.value = false;
    currentComposeReady.value = false;
    currentTemplateUnavailable.value = false;
    loadingVersions.value = false;
    versions.value = undefined;
    operateReq.detailId = 0;
    operateReq.version = '';
    if (opNode) {
        node.value = opNode;
    } else {
        node.value = currentNode.value;
    }
    feishuLegacy.value = false;
    feishuConfigured.value = false;
    operateReq.feishuTransition = undefined;
    Object.assign(feishuTransition, {
        confirmed: false,
        streaming: false,
        groupSessionScope: 'group',
        requireMention: 'true',
    });
    if (!(await initData())) return;
    isEdit.value = appInstall.isEdit;
    currentVersion.value = appInstall.version;
    currentAppKey.value = appInstall.appKey;
    operateReq.installId = appInstall.id;
    operateReq.operate = op;
    resourceName.value = appInstall.name;
    app.value = appInstall.app;
    oldContent.value = appInstall.dockerCompose;
    appInstallID.value = appInstall.id;
    getVersions('');
    ignoreAppReq.appID = appInstall.app.id;
    if (op === 'ignore') {
        operateReq.detailId = -1;
    }
    open.value = true;
};

const getVersions = async (version: string) => {
    const request = ++versionRequest;
    const upgrading = operateReq.operate === 'upgrade';
    composeReady.value = false;
    if (upgrading) operateReq.detailId = 0;
    loadingVersions.value = true;
    const req: App.AppUpdateVersionReq = {
        appInstallID: appInstallID.value,
        loadCompose: false,
    };
    try {
        if (!versions.value || version === '') {
            const res = await getAppUpdateVersions(req, node.value);
            if (request !== versionRequest) return;
            versions.value = res.data || [];
        }
        let item = version ? versions.value.find((v) => v.version === version) : versions.value[0];
        if (!item) {
            if (upgrading && version) MsgError(i18n.global.t('container.contentEmpty'));
            return;
        }
        operateReq.version = item.version;
        if (!upgrading) {
            operateReq.detailId = item.detailId;
            return;
        }
        if (!currentComposeReady.value) {
            const config = await getAppInstallParams(appInstallID.value, node.value, 'upgrade');
            if (request !== versionRequest) return;
            if (typeof config.data.isEdit === 'boolean') isEdit.value = config.data.isEdit;
            currentTemplateUnavailable.value = config.data.currentTemplateUnavailable === true;
            oldContent.value = config.data.dockerCompose;
            currentComposeReady.value = true;
        }
        const res = await getAppUpdateVersions({ ...req, loadCompose: true, updateVersion: item.version }, node.value);
        if (request !== versionRequest) return;
        item = res.data?.find((v) => v.version === operateReq.version);
        if (!item?.dockerCompose?.trim()) {
            MsgError(i18n.global.t('container.contentEmpty'));
            return;
        }
        feishuLegacy.value = Boolean(item.feishuLegacy);
        feishuConfigured.value = Boolean(item.feishuConfigured);
        if (feishuLegacy.value) operateReq.backup = true;
        operateReq.detailId = item.detailId;
        newContent.value = item.dockerCompose;
        newCompose.value = item.dockerCompose;
        useNewCompose.value = false;
        composeReady.value = true;
    } catch (error) {
    } finally {
        if (request === versionRequest) loadingVersions.value = false;
    }
};

const openTaskLog = (taskID: string) => {
    taskLogRef.value.openWithTaskID(taskID, true, node.value);
};

const operate = async () => {
    if (operateReq.operate === 'upgrade' && !composeReady.value) return;
    loading.value = true;
    if (operateReq.operate === 'upgrade') {
        if (useNewCompose.value) {
            operateReq.dockerCompose = newCompose.value;
        }
        const taskID = uuidv4();
        operateReq.taskID = taskID;
        await installedOp(operateReq, node.value)
            .then(() => {
                bus.emit('upgrade', true);
                handleClose();
                openTaskLog(taskID);
            })
            .finally(() => {
                loading.value = false;
            });
    } else {
        await ignoreUpgrade(ignoreAppReq)
            .then(() => {
                MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
                bus.emit('upgrade', true);
                handleClose();
            })
            .finally(() => {
                loading.value = false;
            });
    }
};

const onOperate = async () => {
    if (loadingVersions.value || (operateReq.operate === 'upgrade' && !composeReady.value)) return;
    if (operateReq.operate === 'upgrade' && useNewCompose.value && !newCompose.value.trim()) {
        MsgError(i18n.global.t('container.contentEmpty'));
        return;
    }
    await updateRef.value?.validate();
    const helper = i18n.global.t('app.operatorHelper', [i18n.global.t('commons.button.' + operateReq.operate)]);
    const notice =
        feishuLegacy.value && operateReq.operate === 'upgrade'
            ? i18n.global.t('aiTools.agents.feishuUpgradeNotice') +
              (feishuConfigured.value ? ' ' + i18n.global.t('aiTools.agents.feishuSwitchConfirm') : '')
            : helper;
    ElMessageBox.confirm(notice, i18n.global.t('commons.button.upgrade'), {
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
        type: 'info',
    }).then(() => {
        operateReq.feishuTransition =
            feishuLegacy.value && feishuConfigured.value ? { ...feishuTransition, confirmed: true } : undefined;
        operate();
    });
};

onBeforeUnmount(() => {
    bus.off('upgrade');
});

defineExpose({
    acceptParams,
});
</script>

<style lang="scss" scoped>
.upgrade-notice {
    margin-bottom: 16px;
}

.upgrade-notice-content {
    line-height: 1.8;
}
</style>
