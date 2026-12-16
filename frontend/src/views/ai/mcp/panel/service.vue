<template>
    <div v-if="status?.installed || (canManageService && status?.installTaskID)" class="app-status" v-loading="busy">
        <el-card>
            <div class="flex w-full min-w-0 flex-col gap-4 md:flex-row">
                <div class="ml-3 flex min-w-0 flex-wrap items-start gap-4">
                    <el-tag effect="dark" type="success">{{ $t('panelMCP.title') }}</el-tag>
                    <el-tag class="mt-0.5" size="small" round effect="light" :type="serviceStatusType">
                        {{ statusLabel }}
                    </el-tag>
                    <el-badge v-if="hasUpgrade" is-dot class="max-w-full leading-none">
                        <el-tooltip
                            :content="$t('panelMCP.upgradeAvailable', [upgradeVersion])"
                            :disabled="busy || configurationVisible"
                            :enterable="false"
                            :trigger-keys="[]"
                            placement="top"
                        >
                            <button
                                type="button"
                                class="inline-flex max-w-full cursor-pointer rounded border-0 bg-transparent p-0"
                                aria-haspopup="dialog"
                                :aria-label="`${$t('panelMCP.appVersion')} ${status.appVersion} ${$t('panelMCP.versionUpgrade')}`"
                                :disabled="busy"
                                @click="openInstall"
                            >
                                <el-tag disable-transitions class="!h-auto min-h-6 max-w-full">
                                    <span class="whitespace-normal break-all">
                                        {{ $t('panelMCP.appVersion') }}: {{ status.appVersion }}
                                    </span>
                                </el-tag>
                            </button>
                        </el-tooltip>
                    </el-badge>
                    <el-tag
                        v-else-if="status.appVersion || status.adapterVersion"
                        disable-transitions
                        class="!h-auto min-h-6 max-w-full"
                    >
                        <span class="whitespace-normal break-all">
                            {{ $t(status.appVersion ? 'panelMCP.appVersion' : 'panelMCP.adapterVersion') }}:
                            {{ status.appVersion || status.adapterVersion }}
                        </span>
                    </el-tag>
                </div>
                <div
                    class="mt-0.5 flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-2 md:gap-x-0 [&>.el-button]:!ml-0"
                >
                    <el-button type="primary" link @click="openStatus">{{ $t('commons.table.status') }}</el-button>
                    <template v-if="canManageService">
                        <template v-if="status.installed">
                            <el-divider direction="vertical" class="!hidden md:!inline-block" />
                            <el-button
                                type="primary"
                                link
                                :disabled="!canOperateService"
                                @click="operate(serviceOperation)"
                            >
                                {{ $t(`commons.operate.${serviceOperation}`) }}
                            </el-button>
                            <el-divider direction="vertical" class="!hidden md:!inline-block" />
                            <el-button type="primary" link :disabled="!canOperateService" @click="operate('restart')">
                                {{ $t('commons.operate.restart') }}
                            </el-button>
                            <el-divider direction="vertical" class="!hidden md:!inline-block" />
                            <el-button type="primary" link :disabled="installing" @click="openSettings">
                                {{ $t('commons.button.set') }}
                            </el-button>
                            <el-divider direction="vertical" class="!hidden md:!inline-block" />
                            <el-button type="primary" link @click="openLogs">{{ $t('commons.button.log') }}</el-button>
                        </template>
                    </template>
                    <template v-if="canManageService && status?.installTaskID">
                        <el-divider direction="vertical" class="!hidden md:!inline-block" />
                        <el-button type="primary" link @click="openInstallLogs">
                            {{ $t('panelMCP.installTaskLog') }}
                        </el-button>
                    </template>
                    <el-divider v-if="status?.installed" direction="vertical" class="!hidden md:!inline-block" />
                    <el-button v-if="status?.installed" type="primary" link @click="$emit('connection')">
                        {{ $t('panelMCP.connection') }}
                    </el-button>
                    <el-divider direction="vertical" class="!hidden md:!inline-block" />
                    <el-button type="primary" link @click="refreshService">
                        {{ $t('commons.button.refresh') }}
                    </el-button>
                </div>
            </div>
        </el-card>
    </div>

    <DrawerPro
        v-model="statusVisible"
        :header="$t('panelMCP.serviceStatus')"
        :resource="$t('panelMCP.title')"
        size="min(640px, 100vw)"
    >
        <el-descriptions :column="1" :label-width="130" border size="small" class="mcp-details">
            <el-descriptions-item :label="$t('commons.table.status')">
                <el-tag size="small" round effect="light" :type="serviceStatusType">{{ statusLabel }}</el-tag>
            </el-descriptions-item>
            <el-descriptions-item :label="$t('panelMCP.ready')">
                {{ $t(status?.ready ? 'commons.true' : 'commons.false') }}
            </el-descriptions-item>
            <el-descriptions-item v-if="status?.installed && status.appVersion" :label="$t('panelMCP.appVersion')">
                <span class="break-all font-mono text-xs">{{ status.appVersion }}</span>
            </el-descriptions-item>
            <el-descriptions-item :label="$t('panelMCP.adapterVersion')">
                <span class="break-all font-mono text-xs">{{ status?.adapterVersion || '—' }}</span>
            </el-descriptions-item>
            <template v-if="status && canManageService">
                <el-descriptions-item :label="$t('panelMCP.dockerImage')">
                    <div class="flex min-w-0 items-start gap-2">
                        <span class="min-w-0 flex-1 break-all font-mono text-xs">{{ status.dockerImage || '—' }}</span>
                        <CopyButton v-if="status.dockerImage" :content="status.dockerImage" class="shrink-0" />
                    </div>
                </el-descriptions-item>
                <el-descriptions-item :label="$t('panelMCP.containerName')">
                    <div class="flex min-w-0 items-start gap-2">
                        <span class="min-w-0 flex-1 break-all font-mono text-xs">
                            {{ status.containerName || '—' }}
                        </span>
                        <CopyButton v-if="status.containerName" :content="status.containerName" class="shrink-0" />
                    </div>
                </el-descriptions-item>
                <el-descriptions-item v-if="status.imageId" :label="$t('panelMCP.imageId')">
                    <div class="flex min-w-0 items-start gap-2">
                        <span class="min-w-0 flex-1 break-all font-mono text-xs">{{ status.imageId }}</span>
                        <CopyButton :content="status.imageId" class="shrink-0" />
                    </div>
                </el-descriptions-item>
            </template>
            <el-descriptions-item :label="$t('panelMCP.endpoint')">
                <div class="flex min-w-0 items-start gap-2">
                    <span class="min-w-0 flex-1 break-all">{{ endpoint || $t('panelMCP.endpointUnavailable') }}</span>
                    <CopyButton v-if="endpoint" :content="endpoint" class="shrink-0" />
                </div>
            </el-descriptions-item>
            <el-descriptions-item v-if="status?.internalEndpoint" :label="$t('panelMCP.internalEndpoint')">
                <span class="break-all">{{ status.internalEndpoint }}</span>
                <p class="input-help mb-0 mt-1 leading-5">{{ $t('panelMCP.internalEndpointHelp') }}</p>
            </el-descriptions-item>
            <el-descriptions-item v-if="status?.reason" :label="$t('commons.table.description')">
                <span class="break-words">{{ status.reason }}</span>
            </el-descriptions-item>
        </el-descriptions>
        <p v-if="!canManageService" class="input-help mt-2 leading-5">
            {{ $t('panelMCP.serviceAdminOnly') }}
        </p>
        <template #footer>
            <div class="flex flex-wrap items-center justify-end gap-2 [&>.el-button]:!ml-0">
                <el-button @click="statusVisible = false">{{ $t('commons.button.close') }}</el-button>
            </div>
        </template>
    </DrawerPro>

    <DrawerPro
        v-model="configurationVisible"
        :header="drawerMode === 'installation' ? installTitle : $t('commons.button.set')"
        :resource="drawerMode === 'installation' ? '' : $t('panelMCP.title')"
        size="min(640px, 100vw)"
        :confirm-before-close="true"
        @before-close="closeConfigurationWhenIdle"
    >
        <el-tabs
            v-if="drawerMode === 'settings'"
            :model-value="settingsTab"
            :before-leave="changeSettingsTab"
            class="min-w-0"
        >
            <el-tab-pane :label="$t('panelMCP.serviceConfiguration')" name="configuration" :disabled="busy">
                <el-alert
                    v-if="conflict"
                    type="warning"
                    :closable="false"
                    :title="$t('panelMCP.conflict')"
                    show-icon
                    class="!mb-5"
                />
                <el-alert
                    v-if="installing"
                    class="!mb-5"
                    type="info"
                    :closable="false"
                    :title="$t('commons.status.installing')"
                    show-icon
                />
                <el-form
                    v-if="settingsTab === 'configuration'"
                    ref="settingsRef"
                    :model="settings"
                    :rules="settingsRules"
                    label-position="top"
                    :disabled="busy || conflict || !canEditService"
                    @validate="onSettingsValidate"
                >
                    <el-form-item :label="$t('panelMCP.listenPort')" prop="listenPort">
                        <el-input-number
                            v-model="settings.listenPort"
                            :min="1024"
                            :max="65535"
                            :precision="0"
                            class="!w-64 max-w-full"
                        />
                    </el-form-item>
                    <el-form-item :label="$t('panelMCP.endpoint')" prop="externalUrl">
                        <el-input
                            :model-value="websiteAssociated ? websiteBinding?.endpoint || '' : settings.externalUrl"
                            :disabled="websiteAssociated"
                            :placeholder="endpoint"
                            :maxlength="2048"
                            @update:model-value="settings.externalUrl = $event.trim()"
                        />
                        <span class="input-help mt-2 leading-5">
                            {{
                                $t(websiteAssociated ? 'panelMCP.websiteBoundAddressHelp' : 'panelMCP.externalUrlHelp')
                            }}
                        </span>
                    </el-form-item>
                    <el-collapse v-model="advancedSettings" class="mcp-advanced-settings mt-4">
                        <el-collapse-item :title="$t('app.advanced')" name="source">
                            <el-form-item :label="$t('panelMCP.accessPolicy')" prop="accessPolicy">
                                <el-select v-model="settings.accessPolicy" class="w-full">
                                    <el-option :label="$t('panelMCP.accessInherit')" value="inherit" />
                                    <el-option :label="$t('panelMCP.accessRestricted')" value="restricted" />
                                    <el-option :label="$t('panelMCP.accessAll')" value="all" />
                                </el-select>
                                <span class="input-help mt-2 leading-5">{{ $t('panelMCP.accessPolicyHelp') }}</span>
                            </el-form-item>
                            <el-form-item
                                v-if="settings.accessPolicy === 'restricted'"
                                :label="$t('panelMCP.allowedIPs')"
                                prop="allowedIPs"
                            >
                                <el-input
                                    v-model="allowedIPsText"
                                    type="textarea"
                                    :rows="3"
                                    :maxlength="4160"
                                    :placeholder="$t('panelMCP.allowedIPsPlaceholder')"
                                />
                            </el-form-item>
                            <MCPWebsiteBinding
                                ref="websiteRef"
                                :draft="websiteDraft"
                                mode="settings"
                                :can-manage="canManageService"
                                :disabled="operationBusy || installing"
                                @busy="bindingBusy = $event"
                                @binding="acceptWebsiteBinding"
                                @changed="websiteChanged"
                            />
                        </el-collapse-item>
                    </el-collapse>
                </el-form>
            </el-tab-pane>
            <el-tab-pane name="upgrade" :disabled="busy">
                <template #label>
                    <el-badge is-dot :hidden="!hasUpgrade" :offset="[4, -1]" class="mr-1.5 leading-none">
                        {{ $t('panelMCP.versionUpgrade') }}
                        <span v-if="hasUpgrade" role="img" :aria-label="$t('app.canUpgrade')"></span>
                    </el-badge>
                </template>
            </el-tab-pane>
        </el-tabs>
        <template v-if="drawerMode === 'installation' || settingsTab === 'upgrade'">
            <el-alert
                v-if="installConflict"
                type="warning"
                :closable="false"
                :title="$t('panelMCP.conflict')"
                show-icon
                class="!mb-5"
            >
                <el-button link type="primary" :disabled="busy" @click="reloadInstallation">
                    {{ $t('commons.button.refresh') }}
                </el-button>
            </el-alert>
            <el-form
                ref="installRef"
                :model="installation"
                :rules="installRules"
                label-position="top"
                :disabled="busy || installConflict || !canEditService"
                @validate="onInstallationValidate"
            >
                <p v-if="installIsUpgrade && installSnapshot" class="input-help mb-4 break-all leading-5">
                    {{ $t(installSnapshot.appVersion ? 'panelMCP.currentAppVersion' : 'panelMCP.existingImage') }}:
                    {{ installSnapshot.appVersion || installSnapshot.dockerImage || '—' }}
                </p>
                <el-form-item :label="$t('panelMCP.appVersion')" prop="releaseId">
                    <el-select
                        v-model="installation.releaseId"
                        :placeholder="$t('panelMCP.selectAppVersion')"
                        :loading="versionsLoading"
                        :disabled="versionsLoading || !availableVersions.length"
                        class="w-full"
                        @change="selectionChanged = false"
                    >
                        <el-option
                            v-for="release in availableVersions"
                            :key="release.releaseId"
                            :label="release.version"
                            :value="release.releaseId"
                        />
                    </el-select>
                    <div
                        v-if="versionNotice"
                        class="mt-2 flex w-full flex-wrap items-baseline gap-x-2 gap-y-1 leading-5"
                    >
                        <span class="input-help" role="status">{{ $t(versionNotice) }}</span>
                        <el-button link type="primary" :disabled="versionsLoading || busy" @click="loadAppVersions()">
                            {{ $t('commons.button.refresh') }}
                        </el-button>
                    </div>
                </el-form-item>
                <el-form-item v-if="installIsUpgrade && selectedVersion" prop="deleteOldImage">
                    <el-checkbox v-model="installation.deleteOldImage">
                        {{ $t('panelMCP.deleteOldImage') }}
                    </el-checkbox>
                    <span class="input-help mt-1 leading-5">{{ $t('panelMCP.deleteOldImageHelp') }}</span>
                </el-form-item>
                <el-form-item v-if="!installIsUpgrade" :label="$t('panelMCP.listenPort')" prop="listenPort">
                    <el-input-number
                        v-model="installation.listenPort"
                        :min="1024"
                        :max="65535"
                        :precision="0"
                        class="!w-64 max-w-full"
                    />
                </el-form-item>
                <el-form-item v-if="!installIsUpgrade" :label="$t('panelMCP.endpoint')" prop="externalUrl">
                    <el-input
                        v-model.trim="installation.externalUrl"
                        :disabled="websiteDraft.requested || websiteAssociated"
                        :placeholder="endpoint"
                        :maxlength="2048"
                    />
                    <span class="input-help mt-2 leading-5">{{ $t('panelMCP.externalUrlHelp') }}</span>
                </el-form-item>
                <el-collapse v-if="!installIsUpgrade" v-model="advancedInstallation" class="mcp-advanced-settings mt-4">
                    <el-collapse-item :title="$t('app.advanced')" name="website">
                        <el-form-item :label="$t('panelMCP.accessPolicy')" prop="accessPolicy">
                            <el-select v-model="installation.accessPolicy" class="w-full">
                                <el-option :label="$t('panelMCP.accessInherit')" value="inherit" />
                                <el-option :label="$t('panelMCP.accessRestricted')" value="restricted" />
                                <el-option :label="$t('panelMCP.accessAll')" value="all" />
                            </el-select>
                            <span class="input-help mt-2 leading-5">{{ $t('panelMCP.accessPolicyHelp') }}</span>
                        </el-form-item>
                        <el-form-item
                            v-if="installation.accessPolicy === 'restricted'"
                            :label="$t('panelMCP.allowedIPs')"
                            prop="allowedIPs"
                        >
                            <el-input
                                v-model="installAllowedIPsText"
                                type="textarea"
                                :rows="3"
                                :maxlength="4160"
                                :placeholder="$t('panelMCP.allowedIPsPlaceholder')"
                            />
                        </el-form-item>
                        <MCPWebsiteBinding
                            ref="websiteRef"
                            :draft="websiteDraft"
                            mode="installation"
                            :can-manage="canManageService"
                            :disabled="operationBusy || installing"
                            @busy="bindingBusy = $event"
                            @binding="acceptWebsiteBinding"
                            @changed="websiteChanged"
                        />
                    </el-collapse-item>
                </el-collapse>
            </el-form>
        </template>
        <template #footer>
            <div class="flex flex-wrap items-center justify-end gap-2 [&>.el-button]:!ml-0">
                <el-button :disabled="busy" @click="cancelConfiguration">
                    {{ $t('commons.button.cancel') }}
                </el-button>
                <el-button
                    v-if="drawerMode === 'settings' && settingsTab === 'configuration'"
                    type="primary"
                    :loading="busy"
                    :disabled="conflict || !canEditService"
                    @click="saveSettings"
                >
                    {{ $t('commons.button.save') }}
                </el-button>
                <el-button
                    v-else
                    type="primary"
                    :loading="busy"
                    :disabled="installConflict || !canEditService || versionsLoading || !selectedVersion"
                    @click="install"
                >
                    {{ $t(installIsUpgrade ? 'panelMCP.upgradeTitle' : 'panelMCP.installEnable') }}
                </el-button>
            </div>
        </template>
    </DrawerPro>

    <DrawerPro
        v-model="logsVisible"
        :header="$t('commons.button.log')"
        :resource="$t('panelMCP.title')"
        size="large"
        :full-screen="true"
    >
        <template #content>
            <div class="flex flex-wrap items-center gap-2 [&>.el-button]:!ml-0">
                <el-checkbox v-model="followLogs" border @change="changeLogFollowing">
                    {{ $t('commons.button.watch') }}
                </el-checkbox>
                <el-button icon="Download" :disabled="!logs || !canManageService" @click="downloadLogs">
                    {{ $t('commons.button.download') }}
                </el-button>
                <el-button icon="Refresh" :loading="logsBusy" @click="loadLogs">
                    {{ $t('commons.button.refresh') }}
                </el-button>
            </div>
            <pre
                ref="logContainer"
                tabindex="0"
                :aria-label="$t('commons.button.log')"
                class="m-0 mt-2.5 box-border h-[calc(100dvh-300px)] min-h-48 w-full overflow-auto whitespace-pre bg-[var(--panel-logs-bg-color)] p-1.5 font-mono text-sm leading-6 text-[#f5f5f5]"
                >{{ logs || $t('panelMCP.logEmpty') }}</pre>
        </template>
        <template #footer>
            <el-button @click="logsVisible = false">{{ $t('commons.button.cancel') }}</el-button>
        </template>
    </DrawerPro>
    <TaskLog
        v-if="canManageService"
        ref="installTaskLog"
        width="min(960px, calc(100vw - 24px))"
        @close="refreshService"
    />
</template>

<script setup lang="ts">
import { computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, reactive, ref, watch } from 'vue';
import { ElMessageBox, type FormInstance } from 'element-plus';
import type { PanelMCP } from '@/api/interface/panel-mcp';
import type { Container } from '@/api/interface/container';
import {
    getPanelMCPLogs,
    getPanelMCPSettings,
    getPanelMCPStatus,
    getPanelMCPDockerStatus,
    getPanelMCPVersions,
    installPanelMCPService,
    operatePanelMCPService,
    savePanelMCPSettings,
} from '@/api/modules/panel-mcp';
import { Rules } from '@/global/form-rules';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { MsgSuccess } from '@/utils/message';
import { downloadBlob } from '@/utils/file';
import { compareVersion } from '@/utils/version';
import {
    getMCPConflict,
    hasMCPSettingsChanges,
    isMCPRevisionConflict,
    copyMCPSettings,
    parseMCPAllowedIPs,
    isMCPAllowedIPList,
    defaultMCPWebsiteDraft,
} from '@/utils/panel-mcp';
import i18n from '@/lang';
import MCPWebsiteBinding from './website-binding.vue';
import TaskLog from '@/components/log/task/index.vue';

const emit = defineEmits<{
    endpoint: [value: string];
    status: [value: PanelMCP.ServiceStatus | undefined];
    dockerStatus: [value: Container.DockerStatus | undefined];
    connection: [];
    changed: [];
}>();
const { globalStore } = useGlobalStore();
const status = ref<PanelMCP.ServiceStatus>();
const canManageService = computed(
    () => globalStore.isLogin && globalStore.isAdmin && status.value?.canManageService === true,
);
const installing = computed(() => status.value?.installing === true);
const canEditService = computed(() => canManageService.value && !installing.value);
const installTaskLog = ref<InstanceType<typeof TaskLog>>();
const serviceStatusType = computed(() => {
    if (installing.value) return 'warning';
    if (status.value?.ready) return 'success';
    if (status.value?.status === 'stopped' || status.value?.status === 'unhealthy') return 'danger';
    return 'warning';
});
const operationBusy = ref(false);
const bindingBusy = ref(false);
const busy = computed({
    get: () => operationBusy.value || bindingBusy.value,
    set: (value: boolean) => {
        operationBusy.value = value;
    },
});
const statusVisible = ref(false);
const settingsVisible = ref(false);
const installVisible = ref(false);
const drawerMode = ref<'installation' | 'settings'>('settings');
const settingsTab = ref<'configuration' | 'upgrade'>('configuration');
const advancedSettings = ref<string[]>([]);
const advancedInstallation = ref<string[]>([]);
const websiteDraft = reactive(defaultMCPWebsiteDraft());
const websiteBinding = ref<PanelMCP.WebsiteBinding>();
const websiteRef = ref<InstanceType<typeof MCPWebsiteBinding>>();
const websiteAssociated = computed(() => !!websiteBinding.value && websiteBinding.value.state !== 'unbound');
const acceptWebsiteBinding = (value: PanelMCP.WebsiteBinding | undefined) => {
    if (value) websiteBinding.value = value;
};
const configurationVisible = computed({
    get: () => settingsVisible.value || installVisible.value,
    set: (value: boolean) => {
        if (!value) cancelConfiguration();
    },
});
const logsVisible = ref(false);
const logsBusy = ref(false);
const logs = ref('');
const followLogs = ref(false);
const logContainer = ref<HTMLElement>();
const conflict = ref(false);
const installConflict = ref(false);
const settingsRef = ref<FormInstance>();
const installRef = ref<FormInstance>();
const installation = reactive<Omit<PanelMCP.Installation, 'appVersion'>>({
    releaseId: '',
    deleteOldImage: false,
    listenPort: 18081,
    externalUrl: '',
    revision: 0,
    accessPolicy: 'inherit',
    allowedIPs: [],
});
const installDraft = ref(false);
const installSnapshot = ref<PanelMCP.Settings>();
const installIsUpgrade = ref(false);
const appVersions = ref<PanelMCP.VersionOption[]>([]);
const versionsLoading = ref(false);
const versionLoadError = ref('');
const selectionChanged = ref(false);
let defaultReleaseId = '';
let selectInitialVersion = false;
let versionsRequest: AbortController | undefined;
const installedAppVersion = computed(() =>
    canEditService.value && status.value?.installed ? status.value.appVersion : undefined,
);
const versionsAfter = (currentVersion?: string) =>
    currentVersion
        ? appVersions.value.filter(({ version }) => !compareVersion(currentVersion, version))
        : appVersions.value;
const upgradeVersion = computed(() =>
    installedAppVersion.value ? versionsAfter(installedAppVersion.value)[0]?.version : undefined,
);
const hasUpgrade = computed(() => !!upgradeVersion.value);
const availableVersions = computed(() =>
    versionsAfter(installIsUpgrade.value ? installSnapshot.value?.appVersion : undefined),
);
const selectedVersion = computed(() =>
    availableVersions.value.find(({ releaseId }) => releaseId === installation.releaseId),
);
const versionNotice = computed(() => {
    if (versionsLoading.value) return '';
    if (versionLoadError.value) return versionLoadError.value;
    if (selectionChanged.value) return 'panelMCP.versionSelectionChanged';
    if (availableVersions.value.length) return '';
    return installIsUpgrade.value && installSnapshot.value?.appVersion
        ? 'panelMCP.noUpgradeVersions'
        : 'panelMCP.noCompatibleVersions';
});
const savedSettings = ref<PanelMCP.Settings>();
const defaultSettings = (): PanelMCP.Settings => ({
    runtimeType: 'docker',
    dockerImage: '',
    enabled: false,
    listenPort: 18081,
    externalUrl: '',
    revision: 0,
    accessPolicy: 'inherit',
    allowedIPs: [],
});
const settings = reactive(defaultSettings());
const settingsDirty = computed(() => savedSettings.value && hasMCPSettingsChanges(settings, savedSettings.value));
const installationDirty = computed(() => {
    const snapshot = installSnapshot.value;
    if (!snapshot) return false;
    return (
        installation.releaseId !== defaultReleaseId ||
        (installIsUpgrade.value && installation.deleteOldImage) ||
        (!installIsUpgrade.value && hasMCPSettingsChanges({ ...snapshot, ...installation }, snapshot))
    );
});
const allowedIPsText = ref('');
const installAllowedIPsText = ref('');
let settingsDraftVersion = 0;
watch([settings, allowedIPsText], () => settingsDraftVersion++, { deep: true, flush: 'sync' });
watch(
    allowedIPsText,
    (value) => {
        settings.allowedIPs = parseMCPAllowedIPs(value);
    },
    { flush: 'sync' },
);
watch(
    installAllowedIPsText,
    (value) => {
        installation.allowedIPs = parseMCPAllowedIPs(value);
    },
    { flush: 'sync' },
);
const installTitle = computed(() =>
    i18n.global.t(
        (installDraft.value ? installIsUpgrade.value : status.value?.installed)
            ? 'panelMCP.upgradeTitle'
            : 'panelMCP.installTitle',
    ),
);
const endpoint = computed(() => status.value?.endpoint || '');
const serviceOperation = computed<PanelMCP.Operation>(() =>
    status.value?.status === 'stopped' || !status.value?.enabled ? 'start' : 'stop',
);
const canOperateService = computed(
    () =>
        canManageService.value &&
        !installing.value &&
        status.value?.installed &&
        ['stopped', 'running', 'unhealthy', 'incompatible'].includes(status.value.status),
);
const statusKeys: Record<PanelMCP.ServiceStatus['status'], string> = {
    not_installed: 'statusNotInstalled',
    unsupported: 'statusUnsupported',
    stopped: 'statusStopped',
    running: 'statusRunning',
    unhealthy: 'statusUnhealthy',
    incompatible: 'statusIncompatible',
};
const statusLabel = computed(() =>
    i18n.global.t(
        installing.value
            ? 'commons.status.installing'
            : `panelMCP.${statusKeys[status.value?.status] || 'statusUnknown'}`,
    ),
);
const allowedIPsRules = (model: Pick<PanelMCP.Settings, 'accessPolicy'>) => [
    {
        validator: (_rule: unknown, value: string[], done: (error?: Error) => void) =>
            done(
                model.accessPolicy !== 'restricted' || (value.length > 0 && isMCPAllowedIPList(value))
                    ? undefined
                    : new Error(i18n.global.t('panelMCP.allowedIPsInvalid')),
            ),
        trigger: 'blur',
    },
];
const settingsRules = {
    allowedIPs: allowedIPsRules(settings),
    listenPort: [
        Rules.requiredInput,
        {
            validator: (_rule: unknown, value: number, done: (error?: Error) => void) =>
                done(
                    Number.isInteger(value) && value >= 1024 && value <= 65535
                        ? undefined
                        : new Error(i18n.global.t('panelMCP.listenPortInvalid')),
                ),
            trigger: 'blur',
        },
    ],
    externalUrl: [
        {
            validator: (_rule: unknown, value: string, done: (error?: Error) => void) => {
                if (!value) return done();
                try {
                    const url = new URL(value);
                    const authority = /^https?:\/\/([^/]+)/i.exec(value)?.[1];
                    if (
                        authority &&
                        !/[%@]/.test(authority) &&
                        ['http:', 'https:'].includes(url.protocol) &&
                        !/^[\s\u0085]|[\s\u0085]$/u.test(value) &&
                        new TextEncoder().encode(value).length <= 2048 &&
                        Array.from(value).every((char) => char.charCodeAt(0) > 0x20 && char.charCodeAt(0) !== 0x7f) &&
                        !/[\\?#]/.test(value) &&
                        !/%(?![0-9a-f]{2})/i.test(value) &&
                        !/%(?:0[0-9a-f]|1[0-9a-f]|7f|5c)/i.test(value) &&
                        !url.username &&
                        !url.password &&
                        !url.search &&
                        !url.hash
                    )
                        return done();
                } catch {
                    /* Report the same validation error for malformed URLs. */
                }
                done(new Error(i18n.global.t('panelMCP.invalidUrl')));
            },
            trigger: 'blur',
        },
    ],
};
const installRules = {
    ...settingsRules,
    allowedIPs: allowedIPsRules(installation),
    releaseId: [
        {
            validator: (_rule: unknown, value: string, done: (error?: Error) => void) =>
                done(
                    value && selectedVersion.value ? undefined : new Error(i18n.global.t('panelMCP.selectAppVersion')),
                ),
            trigger: 'change',
        },
    ],
};
const onSettingsValidate = async (prop: string | string[], valid: boolean) => {
    if (valid || prop !== 'allowedIPs') return;
    advancedSettings.value = ['source'];
    await nextTick();
    settingsRef.value?.scrollToField(prop);
};
const onInstallationValidate = async (prop: string | string[], valid: boolean) => {
    if (valid || prop !== 'allowedIPs') return;
    advancedInstallation.value = ['website'];
    await nextTick();
    installRef.value?.scrollToField(prop);
};
let active = false;
let pageVersion = 0;
let requestVersion = 0;
let settingsReadVersion = 0;
let logVersion = 0;
let timer: ReturnType<typeof setInterval> | undefined;
let logTimer: ReturnType<typeof setInterval> | undefined;
const isCurrentPage = (version: number) => active && globalStore.isLogin && version === pageVersion;

const cancelVersionsRequest = () => {
    versionsRequest?.abort();
    versionsRequest = undefined;
    versionsLoading.value = false;
};
const loadAppVersions = async () => {
    if (!isCurrentPage(pageVersion) || !canEditService.value) return;
    if (!installVisible.value && !installedAppVersion.value) return;
    const version = pageVersion;
    cancelVersionsRequest();
    const request = new AbortController();
    versionsRequest = request;
    versionsLoading.value = true;
    versionLoadError.value = '';
    try {
        const response = await getPanelMCPVersions(request.signal);
        if (request.signal.aborted || !isCurrentPage(version) || !canManageService.value) return;
        if (!Array.isArray(response.data?.versions)) throw new Error('Invalid MCP versions response');
        const { versions, reason } = response.data;
        if (reason) {
            appVersions.value = [];
            versionLoadError.value =
                reason === 'catalog_unavailable'
                    ? 'panelMCP.versionCatalogUnavailable'
                    : 'panelMCP.noCompatibleVersions';
            return;
        }
        appVersions.value = versions;
        if (!installVisible.value) return;
        if (installation.releaseId && !selectedVersion.value) {
            installation.releaseId = '';
            selectionChanged.value = true;
        } else if (selectInitialVersion && availableVersions.value.length) {
            installation.releaseId = defaultReleaseId = availableVersions.value[0].releaseId;
            selectInitialVersion = false;
        }
    } catch {
        if (request.signal.aborted || !isCurrentPage(version) || !canManageService.value) return;
        appVersions.value = [];
        versionLoadError.value = 'panelMCP.versionLoadFailed';
    } finally {
        if (versionsRequest === request) {
            versionsRequest = undefined;
            versionsLoading.value = false;
        }
    }
};

const refresh = async (checkUpgrades = false) => {
    if (!active || !globalStore.isLogin) return;
    const ticket = ++requestVersion;
    try {
        const response = await getPanelMCPStatus();
        if (!active || !globalStore.isLogin || ticket !== requestVersion) return;
        let dockerStatus: Container.DockerStatus | undefined;
        if (response.data?.status === 'unsupported' && response.data.canManageService && globalStore.isAdmin) {
            try {
                const docker = await getPanelMCPDockerStatus();
                if (typeof docker.data?.isExist === 'boolean' && typeof docker.data.isActive === 'boolean') {
                    dockerStatus = docker.data;
                }
            } catch {}
        }
        if (!active || !globalStore.isLogin || ticket !== requestVersion) return;
        const installationFinished = installing.value && response.data.installing === false;
        const previousVersion = installedAppVersion.value;
        status.value = response.data;
        if (!installVisible.value && (checkUpgrades || previousVersion !== installedAppVersion.value)) {
            void loadAppVersions();
        }
        if (response.data.website) websiteBinding.value = response.data.website;
        emit('dockerStatus', dockerStatus);
        emit('endpoint', endpoint.value);
        emit('status', status.value);
        if (installationFinished) {
            emit('changed');
            if (!settingsDirty.value && canEditService.value) {
                try {
                    await reloadSettings(pageVersion);
                } catch {
                    /* Keep the confirmed runtime status when settings cannot be refreshed. */
                }
            }
        }
    } catch {
        if (active && globalStore.isLogin && ticket === requestVersion) {
            status.value = undefined;
            emit('dockerStatus', undefined);
            emit('endpoint', '');
            emit('status', undefined);
        }
    }
};
const openStatus = () => {
    if (!active || !globalStore.isLogin) return;
    statusVisible.value = true;
    void refresh();
};
const refreshService = async () => {
    const version = pageVersion;
    await refresh(true);
    if (isCurrentPage(version)) emit('changed');
};
const closeWhenIdle = (done: () => void) => {
    if (!busy.value) done();
};
const cancelSettings = () => {
    if (busy.value) return;
    settingsReadVersion++;
    if (savedSettings.value) Object.assign(settings, copyMCPSettings(savedSettings.value));
    allowedIPsText.value = settings.allowedIPs.join('\n');
    conflict.value = false;
    settingsVisible.value = false;
};
const closeSettingsWhenIdle = (done: () => void) => {
    if (busy.value) return;
    cancelSettings();
    done();
};
const cancelConfiguration = () => {
    if (busy.value) return;
    if (settingsVisible.value) cancelSettings();
    else installVisible.value = false;
};
watch(
    installVisible,
    (visible) => {
        if (!visible) cancelVersionsRequest();
    },
    { flush: 'sync' },
);
const closeConfigurationWhenIdle = (done: () => void) => {
    if (settingsVisible.value) closeSettingsWhenIdle(done);
    else closeWhenIdle(done);
};
const changeSettingsTab = async (name: string | number) => {
    if (name === settingsTab.value) return true;
    if (busy.value) return false;
    const version = pageVersion;
    try {
        if (name === 'upgrade') await openInstall();
        else if (name === 'configuration') await openSettings();
        else return false;
        return isCurrentPage(version) && settingsTab.value === name;
    } catch {
        return false;
    }
};
const reloadSettings = async (version = pageVersion, savedDraftVersion?: number) => {
    if (!isCurrentPage(version) || !canEditService.value) return false;
    const ticket = ++settingsReadVersion;
    const draftVersion = savedDraftVersion ?? settingsDraftVersion;
    const preserveDraft = savedDraftVersion === undefined && settingsDirty.value;
    const response = await getPanelMCPSettings();
    if (!isCurrentPage(version) || !canEditService.value || ticket !== settingsReadVersion) return false;
    const loaded = copyMCPSettings(response.data);
    if (preserveDraft || settingsDraftVersion !== draftVersion) {
        if (savedSettings.value && loaded.revision !== savedSettings.value.revision) conflict.value = true;
        return false;
    }
    savedSettings.value = copyMCPSettings(loaded);
    Object.assign(settings, loaded);
    allowedIPsText.value = settings.allowedIPs.join('\n');
    conflict.value = false;
    return true;
};
const copyInstallation = (source: PanelMCP.Settings, upgrading: boolean) => {
    installSnapshot.value = copyMCPSettings(source);
    installIsUpgrade.value = upgrading;
    const { listenPort, externalUrl, revision, accessPolicy } = source;
    Object.assign(installation, {
        releaseId: '',
        deleteOldImage: false,
        listenPort,
        externalUrl,
        revision,
        accessPolicy,
        allowedIPs: [...source.allowedIPs],
    });
    defaultReleaseId = '';
    selectInitialVersion = !upgrading;
    selectionChanged.value = false;
    if (!upgrading) appVersions.value = [];
    versionLoadError.value = '';
    installAllowedIPsText.value = source.allowedIPs.join('\n');
    installDraft.value = true;
    installConflict.value = false;
};
const openInstall = async () => {
    if (busy.value || !canEditService.value) return;
    const version = pageVersion;
    busy.value = true;
    try {
        if (!installDraft.value) {
            const upgrading = !!status.value?.installed;
            const response = await getPanelMCPSettings();
            if (!isCurrentPage(version)) return;
            copyInstallation(copyMCPSettings(response.data), upgrading);
        }
        if (!isCurrentPage(version) || !canEditService.value) return;
        drawerMode.value = installIsUpgrade.value ? 'settings' : 'installation';
        settingsTab.value = 'upgrade';
        settingsVisible.value = false;
        installVisible.value = true;
        if (!versionsLoading.value) void loadAppVersions();
    } finally {
        busy.value = false;
    }
};
const reloadInstallation = async () => {
    if (busy.value || !canEditService.value) return;
    const version = pageVersion;
    if (installationDirty.value) {
        try {
            await ElMessageBox.confirm(i18n.global.t('panelMCP.reloadInstallConfirm'), installTitle.value);
        } catch {
            return;
        }
    }
    if (!isCurrentPage(version) || busy.value || !canEditService.value) return;
    busy.value = true;
    try {
        const upgrading = !!status.value?.installed;
        const response = await getPanelMCPSettings();
        if (isCurrentPage(version) && canEditService.value) {
            copyInstallation(copyMCPSettings(response.data), upgrading);
            drawerMode.value = upgrading ? 'settings' : 'installation';
            settingsTab.value = 'upgrade';
            void loadAppVersions();
        }
    } finally {
        busy.value = false;
    }
};
const openSettings = async () => {
    if (busy.value || !canEditService.value || !status.value?.installed) return;
    const version = pageVersion;
    busy.value = true;
    try {
        if (!settingsDirty.value) await reloadSettings(version);
        if (!isCurrentPage(version)) return;
        drawerMode.value = 'settings';
        settingsTab.value = 'configuration';
        advancedSettings.value = [];
        installVisible.value = false;
        settingsVisible.value = true;
    } finally {
        busy.value = false;
    }
};
const websiteChanged = async (value: PanelMCP.WebsiteBinding) => {
    websiteBinding.value = value;
    if (installSnapshot.value && installSnapshot.value.revision !== value.revision) installConflict.value = true;
    if (settingsDirty.value) conflict.value = true;
    if (operationBusy.value) return;
    const version = pageVersion;
    operationBusy.value = true;
    try {
        if (!settingsDirty.value) await reloadSettings(version);
        if (!isCurrentPage(version)) return;
        emit('changed');
        await refresh();
    } finally {
        operationBusy.value = false;
    }
};
const saveSettings = async () => {
    if (busy.value || conflict.value || !canEditService.value || !savedSettings.value) return;
    settingsReadVersion++;
    const version = pageVersion;
    busy.value = true;
    try {
        if (!(await settingsRef.value?.validate().catch(() => false))) return;
        if (!isCurrentPage(version)) return;
        if (settings.accessPolicy === 'all' && savedSettings.value.accessPolicy !== 'all') {
            await ElMessageBox.confirm(
                i18n.global.t('panelMCP.accessAllConfirm'),
                i18n.global.t('panelMCP.accessPolicy'),
            );
        }
        if (!isCurrentPage(version) || !canEditService.value) return;
        const { runtimeType, enabled, revision } = savedSettings.value;
        const { listenPort, externalUrl, accessPolicy } = settings;
        const allowedIPs = accessPolicy === 'restricted' ? [...settings.allowedIPs] : [];
        const savedDraftVersion = settingsDraftVersion;
        await savePanelMCPSettings({
            runtimeType,
            enabled,
            listenPort,
            externalUrl,
            revision,
            accessPolicy,
            allowedIPs,
        });
        if (!isCurrentPage(version)) return;
        const synchronized = await reloadSettings(version, savedDraftVersion);
        if (!isCurrentPage(version) || !synchronized) return;
        emit('changed');
        settingsVisible.value = false;
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        await refresh();
    } catch (error) {
        if (isCurrentPage(version)) conflict.value = isMCPRevisionConflict(error);
    } finally {
        busy.value = false;
    }
};
const operate = async (operation: PanelMCP.Operation) => {
    if (busy.value || !canOperateService.value) return;
    const version = pageVersion;
    try {
        await ElMessageBox.confirm(
            i18n.global.t('panelMCP.serviceOperateConfirm', [i18n.global.t(`commons.operate.${operation}`)]),
            i18n.global.t('panelMCP.title'),
        );
    } catch {
        return;
    }
    if (!isCurrentPage(version) || busy.value || !canOperateService.value) return;
    busy.value = true;
    try {
        await operatePanelMCPService(operation);
        if (!isCurrentPage(version)) return;
        emit('changed');
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    } finally {
        busy.value = false;
        if (isCurrentPage(version)) await refresh();
    }
};
const install = async () => {
    if (busy.value || installConflict.value || !canEditService.value || !installSnapshot.value) return;
    const release = selectedVersion.value;
    if (versionsLoading.value || !release) return;
    const version = pageVersion;
    busy.value = true;
    try {
        if (!(await installRef.value?.validate().catch(() => false))) return;
        if (!installIsUpgrade.value && websiteDraft.requested) {
            advancedInstallation.value = ['website'];
            await nextTick();
            if (!(await websiteRef.value?.validate())) return;
        }
        if (!isCurrentPage(version) || !canEditService.value) return;
        const { deleteOldImage } = installation;
        const source = installIsUpgrade.value ? installSnapshot.value : installation;
        const { listenPort, externalUrl, revision, accessPolicy } = source;
        const allowedIPs = accessPolicy === 'restricted' ? [...source.allowedIPs] : [];
        if (accessPolicy === 'all' && installSnapshot.value.accessPolicy !== 'all') {
            await ElMessageBox.confirm(
                i18n.global.t('panelMCP.accessAllConfirm'),
                i18n.global.t('panelMCP.accessPolicy'),
            );
        }
        if (!isCurrentPage(version) || !canEditService.value) return;
        const website =
            !installIsUpgrade.value && websiteDraft.requested
                ? {
                      domain: websiteDraft.domain,
                      enableSSL: websiteDraft.enableSSL,
                      sslID: websiteDraft.enableSSL ? websiteDraft.sslID : 0,
                  }
                : undefined;
        const response = await installPanelMCPService({
            appVersion: release.version,
            releaseId: release.releaseId,
            deleteOldImage: installIsUpgrade.value && deleteOldImage,
            listenPort,
            externalUrl,
            revision,
            accessPolicy,
            allowedIPs,
            ...(website ? { website } : {}),
        });
        if (!isCurrentPage(version)) return;
        if (!canManageService.value) return;
        if (!response.data?.taskID || typeof response.data.taskID !== 'string') {
            throw new Error('Invalid MCP installation task response');
        }
        requestVersion++;
        status.value = { ...status.value!, installing: true, installTaskID: response.data.taskID };
        emit('status', status.value);
        emit('changed');
        installVisible.value = false;
        installDraft.value = false;
        installSnapshot.value = undefined;
        websiteDraft.requested = false;
        await nextTick();
        if (isCurrentPage(version)) openInstallLogs();
    } catch (error) {
        if (isCurrentPage(version)) {
            installConflict.value = isMCPRevisionConflict(error);
            if (getMCPConflict(error)?.reason === 'mcp_version_unavailable') {
                installation.releaseId = '';
                selectionChanged.value = true;
                selectInitialVersion = false;
                void loadAppVersions();
            }
        }
    } finally {
        busy.value = false;
        if (isCurrentPage(version)) await refresh();
    }
};
const openInstallLogs = () => {
    if (!active || !canManageService.value || !status.value?.installTaskID) return;
    installTaskLog.value?.openWithTaskID(status.value.installTaskID, true, 'local');
};
const loadLogs = async () => {
    if (!active || !canManageService.value || !logsVisible.value || logsBusy.value) return;
    const ticket = ++logVersion;
    logsBusy.value = true;
    try {
        const response = await getPanelMCPLogs();
        if (active && canManageService.value && logsVisible.value && ticket === logVersion) {
            logs.value = response.data.content;
            await nextTick();
            if (ticket === logVersion && logsVisible.value && followLogs.value && logContainer.value) {
                logContainer.value.scrollTop = logContainer.value.scrollHeight;
            }
        }
    } catch {
        if (ticket === logVersion) stopLogFollowing();
    } finally {
        if (ticket === logVersion) logsBusy.value = false;
    }
};
const stopLogFollowing = () => {
    followLogs.value = false;
    if (logTimer !== undefined) clearInterval(logTimer);
    logTimer = undefined;
};
const clearLogState = () => {
    logVersion++;
    stopLogFollowing();
    logs.value = '';
    logsBusy.value = false;
};
const changeLogFollowing = () => {
    if (logTimer !== undefined) clearInterval(logTimer);
    logTimer = undefined;
    if (!active || !canManageService.value || !logsVisible.value || !followLogs.value) {
        stopLogFollowing();
        return;
    }
    logTimer = setInterval(() => void loadLogs(), 3000);
    void loadLogs();
};
const downloadLogs = () => {
    if (!active || !canManageService.value || !logsVisible.value || !logs.value) return;
    downloadBlob(logs.value, '1panel-mcp.log', 'text/plain;charset=utf-8');
};
const openLogs = () => {
    if (!canManageService.value || !status.value?.installed) return;
    clearLogState();
    logsVisible.value = true;
    void loadLogs();
};
const activate = () => {
    if (active) return;
    active = true;
    void refresh();
    timer = setInterval(() => {
        if (!busy.value) void refresh();
    }, 15000);
};
const clearManagementState = () => {
    pageVersion++;
    settingsReadVersion++;
    clearLogState();
    cancelVersionsRequest();
    installTaskLog.value?.handleClose();
    settingsVisible.value = installVisible.value = logsVisible.value = false;
    savedSettings.value = installSnapshot.value = undefined;
    installDraft.value = installIsUpgrade.value = conflict.value = installConflict.value = false;
    drawerMode.value = 'settings';
    settingsTab.value = 'configuration';
    advancedSettings.value = [];
    advancedInstallation.value = [];
    websiteBinding.value = undefined;
    Object.assign(websiteDraft, defaultMCPWebsiteDraft());
    Object.assign(settings, defaultSettings());
    allowedIPsText.value = '';
    installAllowedIPsText.value = '';
    appVersions.value = [];
    versionLoadError.value = '';
    selectionChanged.value = false;
    selectInitialVersion = false;
    defaultReleaseId = '';
    const { listenPort, externalUrl, revision, accessPolicy } = settings;
    Object.assign(installation, {
        releaseId: '',
        deleteOldImage: false,
        listenPort,
        externalUrl,
        revision,
        accessPolicy,
        allowedIPs: [],
    });
};
watch(
    logsVisible,
    (visible) => {
        if (!visible) clearLogState();
    },
    { flush: 'sync' },
);
const clearStatus = () => {
    requestVersion++;
    status.value = undefined;
    statusVisible.value = false;
    emit('dockerStatus', undefined);
};
watch(
    () => [globalStore.isLogin, globalStore.isAdmin],
    ([loggedIn, admin]) => {
        if (!loggedIn || !admin) {
            clearManagementState();
            clearStatus();
            emit('endpoint', '');
            emit('status', undefined);
        }
        if (active && loggedIn) void refresh();
    },
    { flush: 'sync' },
);
watch(
    () => status.value?.canManageService,
    (allowed) => {
        if (allowed === false) clearManagementState();
    },
    { flush: 'sync' },
);
const deactivate = () => {
    active = false;
    clearManagementState();
    clearStatus();
    if (timer) clearInterval(timer);
    timer = undefined;
};
onMounted(activate);
onActivated(activate);
onDeactivated(deactivate);
onBeforeUnmount(deactivate);

defineExpose({ openInstall, openStatus, openInstallLogs, refreshService, operate, busy });
</script>

<style scoped lang="scss">
.input-help {
    color: var(--el-text-color-regular);
}

.mcp-details {
    :deep(.el-descriptions__table) {
        table-layout: fixed;
    }
    :deep(.el-descriptions__label) {
        white-space: normal;
    }
    :deep(.el-descriptions__cell) {
        overflow-wrap: anywhere;
    }
}

html.dark .mcp-advanced-settings {
    --el-collapse-content-bg-color: transparent;
    --el-collapse-border-color: var(--el-border-color);

    :deep(.el-collapse-item__content) {
        padding: 16px 12px 20px;
        color: var(--el-text-color-regular);
    }

    :deep(.mcp-website-binding) {
        margin-top: 4px;
        padding-top: 20px;
    }

    :deep(.mcp-website-details .el-descriptions__label) {
        width: 104px;
    }
}
</style>
