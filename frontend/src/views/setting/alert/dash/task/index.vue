<template>
    <DrawerPro
        v-model="visible"
        :header="dialogData.title === 'create' ? $t('xpack.alert.addTask') : $t('xpack.alert.editTask')"
        :resource="dialogData.title === 'create' ? dialogData.rowData?.title : ''"
        @close="handleClose"
        size="large"
    >
        <el-form
            ref="formRef"
            v-loading="clusterEditor?.mode === 'edit' && clusterEditor.loading"
            :disabled="Boolean(clusterEditor && loading)"
            label-position="top"
            :model="dialogData.rowData"
            :rules="rules"
        >
            <el-row type="flex" justify="center">
                <el-col :span="22">
                    <el-form-item :label="$t('xpack.alert.taskType')" prop="type">
                        <el-select
                            class="selectClass"
                            @change="changeType"
                            v-model="dialogData.rowData!.type"
                            :disabled="dialogData.title === 'edit'"
                        >
                            <template v-for="item in allTaskOptions">
                                <el-option
                                    :key="item.value"
                                    v-if="item.show"
                                    :value="item.value"
                                    :label="$t(item.label)"
                                />
                            </template>
                        </el-select>
                        <span class="input-help" v-if="dialogData.rowData!.type === 'appUpdate'">
                            {{ $t('xpack.alert.appUpdateHelper') }}
                        </span>
                        <span class="input-help" v-if="dialogData.rowData!.type === 'panelPwdEndTime' && !isEE">
                            {{ $t('xpack.alert.panelPwdEndTimeRulesHelper') }}
                            <el-link
                                style="font-size: 12px; margin-left: 5px"
                                icon="Position"
                                @click="quickJump('Safe')"
                                type="primary"
                            >
                                {{ $t('firewall.quickJump') }}
                            </el-link>
                        </span>
                    </el-form-item>

                    <el-form-item
                        v-if="dialogData.rowData!.type === 'cronJob'"
                        :label="$t('xpack.alert.cronJobType')"
                        prop="subType"
                    >
                        <el-select
                            class="selectClass"
                            @change="changeType"
                            v-model="dialogData.rowData!.subType"
                            :disabled="dialogData.title === 'edit'"
                        >
                            <el-option value="shell" :label="$t('cronjob.shell')" />
                            <el-option value="app" :label="$t('cronjob.app')" />
                            <el-option value="website" :label="$t('cronjob.website')" />
                            <el-option value="database" :label="$t('cronjob.database')" />
                            <el-option
                                v-if="canUseClusterAlerts"
                                :value="clusterBackupTaskType"
                                :label="$t('cronjob.clusterBackup')"
                            />
                            <el-option value="directory" :label="$t('cronjob.directory')" />
                            <el-option value="log" :label="$t('cronjob.log')" />
                            <el-option value="curl" :label="$t('cronjob.curl')" />
                            <el-option value="cutWebsiteLog" :label="$t('cronjob.cutWebsiteLog')" />
                            <el-option value="clean" :label="$t('setting.diskClean')" />
                            <el-option value="snapshot" :label="$t('cronjob.snapshot')" />
                            <el-option value="ntp" :label="$t('cronjob.ntp')" />
                            <el-option value="syncIpGroup" :label="$t('cronjob.syncIpGroup')" />
                            <el-option value="cleanLog" :label="$t('cronjob.cleanLog')" />
                        </el-select>
                    </el-form-item>

                    <!--                        网站/证书或磁盘-->
                    <el-form-item
                        v-if="dialogData.rowData!.type === 'ssl'"
                        :label="$t('xpack.alert.certificate')"
                        prop="project"
                    >
                        <el-select class="selectClass" v-model="dialogData.rowData!.project">
                            <el-option
                                :disabled="sslOptions.length === 0"
                                :label="$t('commons.table.all')"
                                value="all"
                            />
                            <el-option
                                v-for="(item, index) in sslOptions"
                                :key="index"
                                :value="item.id + ''"
                                :label="item.primaryDomain"
                            >
                                <span>{{ item.primaryDomain }}</span>
                                <el-tag class="tagClass" v-if="item.autoRenew">
                                    {{ $t('xpack.alert.autoRenew') }}
                                </el-tag>
                            </el-option>
                        </el-select>
                        <span class="input-help">
                            {{ $t('xpack.alert.autoRenewRulesHelper') }}
                        </span>
                    </el-form-item>

                    <el-form-item
                        v-if="dialogData.rowData!.type === 'siteEndTime'"
                        :label="$t('menu.website')"
                        prop="project"
                    >
                        <el-select class="selectClass" v-model="dialogData.rowData!.project">
                            <el-option
                                :disabled="websiteOptions && websiteOptions.length === 0"
                                :label="$t('commons.table.all')"
                                value="all"
                            />
                            <template v-for="(item, index) in websiteOptions" :key="item">
                                <el-option
                                    v-if="!isEver(item.expireDate)"
                                    :key="index"
                                    :value="item.id + ''"
                                    :label="item.primaryDomain"
                                >
                                    <span>{{ item.primaryDomain }}</span>
                                    <el-tag class="tagClass">
                                        {{ item.alias }}
                                    </el-tag>
                                </el-option>
                            </template>
                        </el-select>
                        <span class="input-help">
                            {{ $t('xpack.alert.siteEndTimeRulesHelper') }}
                        </span>
                    </el-form-item>

                    <el-form-item
                        v-if="diskTypes.includes(dialogData.rowData!.type)"
                        :label="$t('xpack.alert.diskInfo')"
                        prop="project"
                    >
                        <el-select class="selectClass" v-model="dialogData.rowData!.project">
                            <el-option
                                :disabled="diskOptions.length === 0"
                                :label="$t('commons.table.all')"
                                value="all"
                            />
                            <el-option
                                v-for="(item, index) in diskOptions"
                                :key="index"
                                :value="item.path"
                                :label="item.path"
                            >
                                <span>{{ item.path }}</span>
                            </el-option>
                        </el-select>
                    </el-form-item>

                    <el-form-item
                        v-if="dialogData.rowData!.type === 'clams'"
                        :label="$t('xpack.alert.taskName')"
                        prop="project"
                    >
                        <el-select class="selectClass" default-first-option v-model="dialogData.rowData!.project">
                            <el-option
                                v-for="(item, index) in clamsOptions"
                                :key="index"
                                :value="String(item.id)"
                                :label="item.name"
                            >
                                <span>{{ item.name }}</span>
                                <el-tag class="tagClass">
                                    {{ item.path }}
                                </el-tag>
                            </el-option>
                        </el-select>
                    </el-form-item>

                    <el-form-item
                        v-if="
                            clusterEditor ||
                            (dialogData.rowData!.type === 'cronJob' &&
                                cronjobTypes.includes(dialogData.rowData!.subType))
                        "
                        :label="$t('xpack.alert.taskName')"
                        prop="project"
                    >
                        <el-select
                            class="selectClass"
                            :default-first-option="clusterEditor?.mode !== 'edit'"
                            v-model="dialogData.rowData!.project"
                            :loading="clusterEditor?.loading"
                            :disabled="
                                Boolean(clusterEditor && !clusterPlanOptions.length) ||
                                (clusterEditor?.mode === 'edit' && clusterEditor.plan.canReassign !== true)
                            "
                        >
                            <el-option
                                v-for="item in clusterEditor ? clusterPlanOptions : cronJobOptions"
                                :key="item.id"
                                :value="String(item.id)"
                                :label="item.name"
                            >
                                <span>{{ item.name }}</span>
                            </el-option>
                        </el-select>
                        <span v-if="clusterEditor?.mode === 'edit' && !clusterEditor.plan.canManage" class="input-help">
                            {{ $t('xpack.cluster.planAlertReselectTask', [clusterEditor.plan.planName]) }}
                        </span>
                        <span v-if="clusterEditor?.options && !clusterPlanOptions.length" class="input-help">
                            {{
                                $t(
                                    Array.isArray(clusterEditor.options.plans)
                                        ? 'xpack.cluster.planAlertNoTargets'
                                        : 'xpack.cluster.planAlertUpgradeRequired',
                                )
                            }}
                        </span>
                    </el-form-item>
                    <span class="input-help" v-if="dialogData.rowData!.type === 'clams' && clamsOptions.length === 0">
                        {{ $t('xpack.alert.clamsRulesHelper') }}
                        <el-link
                            style="font-size: 12px; margin-left: 5px"
                            icon="Position"
                            @click="quickJump('Clam')"
                            type="primary"
                        >
                            {{ $t('firewall.quickJump') }}
                        </el-link>
                    </span>
                    <span
                        class="input-help"
                        v-if="cronjobTypes.includes(dialogData.rowData!.type) && cronJobOptions.length === 0"
                    >
                        {{ $t('xpack.alert.cronJobRulesHelper') }}
                        <el-link
                            style="font-size: 12px; margin-left: 5px"
                            icon="Position"
                            @click="quickJump('Cronjob')"
                            type="primary"
                        >
                            {{ $t('firewall.quickJump') }}
                        </el-link>
                    </span>
                    <!--                        网站或磁盘-->

                    <el-form-item
                        v-if="timeTypes.includes(dialogData.rowData!.type)"
                        :label="$t('xpack.alert.remainingDays')"
                        prop="cycle"
                    >
                        <el-input v-model.number="dialogData.rowData!.cycle" />
                    </el-form-item>

                    <el-form-item
                        v-if="diskTypes.includes(dialogData.rowData!.type)"
                        :label="$t('xpack.alert.monitoringType')"
                        prop="cycle"
                    >
                        <el-radio-group @change="changeCycle" v-model="dialogData.rowData!.cycle">
                            <el-radio-button :label="$t('xpack.alert.useDisk')" :value="1" />
                            <el-radio-button :label="$t('xpack.alert.usePercentage')" :value="2" />
                        </el-radio-group>
                    </el-form-item>

                    <el-form-item
                        v-if="avgTypes.includes(dialogData.rowData!.type)"
                        :label="$t('xpack.alert.specifiedTime')"
                        prop="cycle"
                    >
                        <el-select disabled class="selectClass" v-model.number="dialogData.rowData!.cycle">
                            <el-option :value="1" :label="1 + $t('commons.units.minute')" />
                            <el-option :value="5" :label="5 + $t('commons.units.minute')" />
                            <el-option :value="15" :label="15 + $t('commons.units.minute')" />
                        </el-select>
                    </el-form-item>

                    <el-form-item
                        v-if="diskTypes.includes(dialogData.rowData!.type)"
                        :label="$t('xpack.alert.useExceed')"
                        prop="count"
                    >
                        <el-input v-model.number="dialogData.rowData!.count">
                            <template #append>
                                {{ dialogData.rowData!.cycle === 1 ? 'GB' : ' % ' }}
                            </template>
                        </el-input>
                        <span class="input-help">{{ $t('xpack.alert.useExceedRulesHelper') }}</span>
                    </el-form-item>

                    <el-form-item
                        v-if="avgTypes.includes(dialogData.rowData!.type)"
                        :label="$t('xpack.alert.' + dialogData.rowData!.type + 'UseExceedAvg')"
                        prop="count"
                    >
                        <el-input v-model.number="dialogData.rowData!.count">
                            <template #append>%</template>
                        </el-input>
                        <span class="input-help">
                            {{ $t('xpack.alert.' + dialogData.rowData!.type + 'UseExceedAvgHelper') }}
                        </span>
                    </el-form-item>

                    <el-form-item
                        :label="$t('xpack.alert.loginFailure')"
                        v-if="ipTypes.includes(dialogData.rowData!.type)"
                        prop="count"
                    >
                        <div
                            class="flex items-center flex-row md:flex-nowrap sm:flex-nowrap flex-wrap justify-between gap-2 w-full"
                        >
                            <el-form-item prop="cycle" class="md:flex-1 sm:flex-1">
                                <el-input v-model.number="dialogData.rowData!.cycle" :max="200">
                                    <template #append>{{ $t('commons.units.minute') }}</template>
                                </el-input>
                            </el-form-item>

                            <span class="whitespace-nowrap input-help !w-[5rem]">
                                {{ $t('xpack.alert.loginFail') }}
                            </span>
                            <el-form-item prop="count" class="md:flex-1 sm:flex-1">
                                <el-input v-model.number="dialogData.rowData!.count">
                                    <template #append>{{ $t('commons.units.time') }}</template>
                                </el-input>
                            </el-form-item>
                        </div>
                    </el-form-item>

                    <el-alert
                        v-if="ipTypes.includes(dialogData.rowData!.type)"
                        class="!mb-4"
                        type="info"
                        :closable="false"
                        :title="
                            dialogData.rowData!.type === 'sshLogin'
                                ? $t('xpack.alert.sshIpLogin')
                                : $t('xpack.alert.panelIpLogin')
                        "
                        :description="$t('xpack.alert.loginSuccessHelper')"
                    />
                    <el-form-item
                        :label="$t('setting.ipWhiteList')"
                        prop="advancedParams"
                        v-if="ipTypes.includes(dialogData.rowData!.type)"
                    >
                        <el-input
                            type="textarea"
                            :placeholder="$t('setting.ipWhiteListEgs')"
                            :rows="4"
                            v-model="dialogData.rowData!.advancedParams"
                        />
                        <span v-if="dialogData.rowData!.type === 'sshLogin'" class="input-help">
                            {{ $t('xpack.alert.sshLoginLocalHelper') }}
                        </span>
                    </el-form-item>

                    <el-form-item
                        v-if="ipTypes.includes(dialogData.rowData!.type)"
                        :label="$t('xpack.alert.loginRegionAllowlist')"
                        prop="loginRegions"
                    >
                        <el-input
                            v-model="dialogData.rowData!.loginRegions"
                            type="textarea"
                            :placeholder="'CN/Zhejiang\nUS'"
                            :rows="2"
                        />
                        <span class="input-help">{{ $t('xpack.alert.loginRegionHelper') }}</span>
                    </el-form-item>

                    <el-form-item
                        v-if="dialogData.rowData!.type === 'cronJob'"
                        :label="$t('xpack.alert.alertTriggerMode')"
                        prop="alertTriggerMode"
                    >
                        <el-select class="selectClass" v-model="dialogData.rowData!.alertTriggerMode">
                            <el-option
                                v-for="item in cronjobAlertModes"
                                :key="item.value"
                                :value="item.value"
                                :label="$t(item.label)"
                            />
                        </el-select>
                        <span class="input-help">{{ $t('xpack.alert.alertNotificationHelper') }}</span>
                    </el-form-item>

                    <el-form-item :label="$t('xpack.alert.sendCount')" prop="sendCount">
                        <el-input v-model.number="dialogData.rowData!.sendCount" />
                        <span v-if="ipTypes.includes(dialogData.rowData!.type)" class="input-help">
                            {{ $t('xpack.alert.loginSendCountHelper') }}
                        </span>
                        <span v-else class="input-help">
                            {{
                                timeTypes.includes(dialogData.rowData!.type)
                                    ? $t('xpack.alert.sendCountRulesHelper')
                                    : noParamTypes.includes(dialogData.rowData!.type)
                                      ? $t('xpack.alert.panelUpdateRulesHelper')
                                      : $t('xpack.alert.oneDaySendCountRulesHelper')
                            }}
                        </span>
                    </el-form-item>

                    <el-form-item :label="$t('xpack.alert.alertMethod')" prop="sendMethod">
                        <el-select
                            class="selectClass"
                            popper-class="alert-config-method-dropdown"
                            v-model="dialogData.rowData!.sendMethod"
                            multiple
                            cleanable
                            collapse-tags
                            collapse-tags-tooltip
                            :max-collapse-tags="3"
                            :disabled="Boolean(clusterEditor && !allConfigValues.length)"
                            @change="handleSendMethodChange"
                        >
                            <el-option
                                :value="ALL_SEND_METHOD"
                                :label="$t('commons.table.all')"
                                :disabled="Boolean(clusterEditor && !allConfigValues.length)"
                            >
                                <div class="alert-config-option alert-config-option--all">
                                    <span class="alert-config-option__name">
                                        {{ $t('commons.table.all') }}
                                    </span>
                                </div>
                            </el-option>
                            <el-option
                                v-for="opt in configOptions"
                                :key="opt.value"
                                :value="opt.value"
                                :label="opt.label"
                                :disabled="isLockedMethodOption(opt)"
                            >
                                <div class="alert-config-option">
                                    <span class="alert-config-option__name" :title="opt.label">
                                        {{ opt.label }}
                                    </span>
                                    <el-tag class="alert-config-option__tag" effect="light" size="small" round>
                                        {{ opt.typeLabel }}
                                    </el-tag>
                                </div>
                            </el-option>
                        </el-select>
                        <span
                            v-if="clusterEditor && !clusterEditor.loading && !clusterEditor.options?.available"
                            class="input-help"
                        >
                            {{ $t('xpack.cluster.planAlertUnavailable') }}
                        </span>
                        <span
                            v-else-if="clusterEditor?.options?.available && !allConfigValues.length"
                            class="input-help"
                        >
                            {{ $t('xpack.cluster.planAlertNoChannels') }}
                        </span>
                        <span v-else class="input-help">
                            {{
                                intervalTypes.includes(dialogData.rowData!.type)
                                    ? $t('xpack.alert.resourceAlertRulesHelper')
                                    : ''
                            }}
                        </span>
                    </el-form-item>

                    <el-form-item v-if="dialogData.title === 'edit' && isEE" :label="$t('commons.table.updater')">
                        <el-input :model-value="dialogData.rowData?.updateUser || '-'" readonly disabled />
                    </el-form-item>
                </el-col>
            </el-row>
        </el-form>
        <template #footer>
            <span class="dialog-footer">
                <el-button :disabled="loading" @click="visible = false">{{ $t('commons.button.cancel') }}</el-button>
                <el-button
                    v-permission
                    type="primary"
                    @click="onSubmit(formRef)"
                    :disabled="
                        (dialogData.rowData?.type === 'panelPwdEndTime' && loading) ||
                        Boolean(
                            clusterEditor &&
                            (!clusterEditor.options?.available ||
                                loading ||
                                !allConfigValues.length ||
                                !dialogData.rowData?.project),
                        )
                    "
                >
                    {{ $t('commons.button.confirm') }}
                </el-button>
            </span>
        </template>
    </DrawerPro>
</template>

<script lang="ts" setup>
import { reactive, ref, onMounted, computed, watch } from 'vue';
import { ElForm } from 'element-plus';
import { Alert } from '@/api/interface/alert';
import { listSSL, listWebsites } from '@/api/modules/website';
import { CreateAlert, ListDisks, UpdateAlert, ListClams, ListCronJob, ListAlertConfigs } from '@/api/modules/alert';
import type { ClusterBackupPlanAlertOptions } from '@/extensions/cronjob';
import {
    clusterBackupTaskType,
    loadClusterBackupCronjobExtension,
    useClusterBackupCronjob,
} from '@/extensions/cronjob';
import { MsgError, MsgSuccess } from '@/utils/message';
import { Rules } from '@/global/form-rules';
import i18n from '@/lang';
import { routerToName } from '@/utils/router';
import { checkCidr, checkCidrV6, checkIpV4V6 } from '@/utils/validate';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { getAlertConfigDisplayName } from '@/views/setting/alert/setting/drawer/secret-field';
import {
    cronjobAlertTypes,
    cronjobAlertModes,
    getCronjobAlertMode,
    normalizeCronjobAlertMode,
    setCronjobAlertMode,
} from '@/utils/cronjob-alert';

const { isMaster, isProductPro, isEE, isIntl } = useGlobalStore();
const { available: clusterBackupAvailable } = useClusterBackupCronjob();
const canUseClusterAlerts = computed(() => isMaster.value && clusterBackupAvailable.value);

const alertConfigs = ref<Alert.AlertConfigInfo[]>([]);
const loadAlertConfigs = async () => {
    try {
        const res = await ListAlertConfigs();
        alertConfigs.value = res.data?.filter((item: Alert.AlertConfigInfo) => item.type !== 'common') || [];
    } catch {}
};
onMounted(() => {
    loadAlertConfigs();
});

const ALL_SEND_METHOD = '__all__';
type ClusterEditor = ({ mode: 'create' } | { mode: 'edit'; plan: Alert.ClusterBackupAlert }) & {
    loading: boolean;
    options?: ClusterBackupPlanAlertOptions;
};
const clusterEditor = ref<ClusterEditor>();
const clusterPlanOptions = computed(() => {
    const editor = clusterEditor.value;
    const plans = editor?.options?.plans ?? [];
    if (editor?.mode !== 'edit') return plans;
    // The options endpoint excludes plans with existing alerts. Keep a valid source selectable for in-place edits.
    const { planID, planName, canManage, canReassign, updatedAt } = editor.plan;
    const targets = canReassign === true && updatedAt ? plans.filter(({ id }) => id !== planID) : [];
    return canManage ? [{ id: planID, name: planName }, ...targets] : targets;
});

const configOptions = computed(() => {
    if (clusterEditor.value) {
        return (clusterEditor.value.options?.channels ?? []).map(({ id, type, displayName, title }) => {
            const typeLabel = getConfigTypeLabel(type);
            const name = displayName || title;
            const label = type === 'sms' && name === 'xpack.alert.smsConfig' ? i18n.global.t(name) : name;
            return { value: String(id), label: label || typeLabel, typeLabel, type, disabled: false };
        });
    }
    return alertConfigs.value
        .filter((c) => c.type !== 'common')
        .map((c) => ({
            value: String(c.id),
            label: getConfigOptionLabel(c),
            typeLabel: getConfigTypeLabel(c.type),
            type: c.type,
            disabled:
                c.status !== 'Enable' ||
                ((isIntl.value || !isProductPro.value) && ['weCom', 'dingTalk', 'feiShu', 'sms'].includes(c.type)),
        }))
        .sort((a, b) => Number(a.disabled) - Number(b.disabled));
});

const isLockedMethodOption = (opt: { value: string; disabled: boolean }) => {
    return opt.disabled && !dialogData.value.rowData?.sendMethod.includes(opt.value);
};

const allConfigValues = computed(() => configOptions.value.filter((c) => !c.disabled).map((c) => c.value));

const legacyMethodTypeMap: Record<string, string> = {
    mail: 'email',
    email: 'email',
    sms: 'sms',
    bark: 'bark',
    weCom: 'weCom',
    dingTalk: 'dingTalk',
    feiShu: 'feiShu',
    webhook: 'custom',
    custom: 'custom',
};

const normalizeMethodValues = (methods: string[]) => {
    return methods.map((method) => {
        if (/^\d+$/.test(method)) return method;
        const configType = legacyMethodTypeMap[method];
        const matched = configOptions.value.find((item) => item.type === configType);
        return matched?.value || method;
    });
};

const isAllEnabledMethodsSelected = (methods: string[]) => {
    return (
        methods.length > 0 &&
        methods.every((item) => allConfigValues.value.includes(item)) &&
        allConfigValues.value.every((item) => methods.includes(item))
    );
};

const getConfigTypeLabel = (type: string): string => {
    return i18n.global.t(`xpack.alert.${type}`);
};

const getConfigOptionLabel = (c: Alert.AlertConfigInfo): string => {
    try {
        const cfg = JSON.parse(c.config || '{}') as Record<string, unknown>;
        return getAlertConfigDisplayName(c.type, cfg) || getConfigTypeLabel(c.type);
    } catch {}
    return getConfigTypeLabel(c.type);
};

const lastSendMethod = ref<string[]>([]);

const handleSendMethodChange = (values: string[]) => {
    if (!dialogData.value.rowData) return;
    if (values.includes(ALL_SEND_METHOD)) {
        dialogData.value.rowData.sendMethod = [ALL_SEND_METHOD];
        lastSendMethod.value = [...allConfigValues.value];
        return;
    }
    const disabledValues = new Set(configOptions.value.filter((c) => c.disabled).map((c) => c.value));
    const prev = new Set(lastSendMethod.value);
    const filteredValues = values.filter((value) => !disabledValues.has(value) || prev.has(value));
    const nonAllValues = filteredValues.filter((item) => item !== ALL_SEND_METHOD);
    const hasLockedValues = nonAllValues.some((item) => disabledValues.has(item));

    if (!hasLockedValues && isAllEnabledMethodsSelected(nonAllValues)) {
        dialogData.value.rowData.sendMethod = [ALL_SEND_METHOD];
        lastSendMethod.value = [...allConfigValues.value];
        return;
    }
    dialogData.value.rowData.sendMethod = nonAllValues;
    lastSendMethod.value = [...nonAllValues];
};

interface DialogProps {
    title: string;
    rowData?: Alert.AlertInfo & { loginRegions?: string };
}
const dialogData = ref<DialogProps>({
    title: '',
});
const { t } = i18n.global;
const loading = ref(false);
const visible = ref(false);
const websiteOptions = ref();
const sslOptions = ref([]);
const diskOptions = ref([]);
const clamsOptions = ref([]);
const cronJobOptions = ref([]);
type FormInstance = InstanceType<typeof ElForm>;
const formRef = ref<FormInstance>();
const timeTypes = ['ssl', 'siteEndTime', 'panelPwdEndTime'];
const avgTypes = ['cpu', 'memory', 'load'];
const ipTypes = ['sshLogin', 'panelLogin'];
const noParamTypes = ['panelUpdate'];
const intervalTypes = ['cpu', 'memory', 'load', 'disk', 'sshLogin', 'panelLogin', 'nodeException', 'licenseException'];

const diskTypes = ['disk'];
const cronjobTypes = cronjobAlertTypes;

const setSendMethods = (row: Alert.AlertInfo) => {
    row.sendMethod = [];
    lastSendMethod.value = [];
    if (row.method) {
        const sendMethods = normalizeMethodValues(row.method.split(',').filter(Boolean));
        if (isAllEnabledMethodsSelected(sendMethods)) {
            row.sendMethod = [ALL_SEND_METHOD];
            lastSendMethod.value = [...allConfigValues.value];
        } else {
            row.sendMethod = sendMethods;
            lastSendMethod.value = [...sendMethods];
        }
    }
};

const acceptParams = (params: DialogProps): void => {
    clusterEditor.value = undefined;
    dialogData.value = params;
    const row = dialogData.value.rowData;
    if (ipTypes.includes(row.type) && row.advancedParams?.trimStart().startsWith('{')) {
        try {
            const { ips = '', regions = [] } = JSON.parse(row.advancedParams);
            if (
                typeof ips === 'string' &&
                Array.isArray(regions) &&
                regions.every((item) => typeof item === 'string')
            ) {
                row.advancedParams = ips;
                row.loginRegions = regions.join('\n');
            }
        } catch {
            // Keep malformed input visible for the IP validator.
        }
    }
    setSendMethods(dialogData.value.rowData);
    if (cronjobTypes.includes(dialogData.value.rowData.type)) {
        dialogData.value.rowData.subType = dialogData.value.rowData.type;
        dialogData.value.rowData.type = 'cronJob';
    }
    dialogData.value.rowData.alertTriggerMode = getCronjobAlertMode(dialogData.value.rowData.advancedParams);
    initOptions(dialogData.value.rowData.type, dialogData.value.rowData.subType);
    visible.value = true;
};

const acceptClusterPlan = async (plan: Alert.ClusterBackupAlert) => {
    if (
        loading.value ||
        !canUseClusterAlerts.value ||
        (!plan.canManage && plan.canReassign !== true) ||
        !Number.isSafeInteger(plan.planID) ||
        plan.planID < 1
    )
        return;
    clusterEditor.value = {
        mode: 'edit',
        plan,
        loading: true,
    };
    dialogData.value = {
        title: 'edit',
        rowData: {
            id: plan.planID,
            type: 'cronJob',
            subType: clusterBackupTaskType,
            title: plan.planName,
            project: plan.canManage ? String(plan.planID) : '',
            cycle: 0,
            count: 0,
            interval: 0,
            status: plan.enabled ? 'Enable' : 'Disable',
            sendCount: plan.alertCount || 3,
            method: plan.alertMethod,
            sendMethod: [],
            advancedParams: '',
            alertTriggerMode: normalizeCronjobAlertMode(plan.alertTriggerMode),
            updateUser: plan.updateUser,
        },
    };
    visible.value = true;
    await loadClusterAlertOptions(clusterEditor.value);
};

const loadClusterAlertOptions = async (editor: ClusterEditor) => {
    try {
        const extension = await loadClusterBackupCronjobExtension();
        const includePlans = editor.mode === 'create' || editor.plan.canReassign === true;
        const options = await extension?.loadClusterBackupPlanAlertOptions(includePlans || undefined);
        if (clusterEditor.value !== editor || !visible.value) return;
        editor.options = options;
        setSendMethods(dialogData.value.rowData);
    } catch {
    } finally {
        editor.loading = false;
    }
};

const rules = reactive({
    type: [Rules.requiredSelect],
    subType: [Rules.requiredSelect],
    project: [Rules.requiredSelect],
    cycle: [Rules.requiredInput, Rules.integerNumber, { validator: checkCycle, trigger: 'blur' }],
    count: [Rules.requiredInput, Rules.integerNumber, { validator: checkCount, trigger: 'blur' }],
    sendCount: [Rules.requiredInput, Rules.integerNumber, { validator: checkSendCount, trigger: 'blur' }],
    sendMethod: [Rules.requiredSelect],
    advancedParams: [{ required: false, validator: checkIPs, trigger: 'blur' }],
    loginRegions: [{ validator: checkLoginRegions, trigger: 'blur' }],
});

const allTaskOptions = [
    { value: 'panelPwdEndTime', label: 'xpack.alert.panelPwdEndTime', show: isMaster.value && !isEE.value },
    { value: 'sshLogin', label: 'xpack.alert.sshLogin', show: true },
    { value: 'panelLogin', label: 'xpack.alert.panelLogin', show: isMaster.value },
    {
        value: 'licenseException',
        label: 'xpack.alert.licenseException',
        show: isMaster.value && isProductPro.value && !isEE.value,
    },
    { value: 'ssl', label: 'xpack.alert.ssl', show: true },
    { value: 'siteEndTime', label: 'xpack.alert.siteEndTime', show: true },
    {
        value: 'nodeException',
        label: 'xpack.alert.nodeException',
        show: isMaster.value && isProductPro.value,
    },
    { value: 'cpu', label: 'xpack.alert.cpu', show: true },
    { value: 'memory', label: 'xpack.alert.memory', show: true },
    { value: 'disk', label: 'xpack.alert.disk', show: true },
    { value: 'load', label: 'xpack.alert.load', show: true },
    { value: 'cronJob', label: 'xpack.alert.cronjob', show: true },
    { value: 'clams', label: 'xpack.alert.clams', show: true },
    { value: 'panelUpdate', label: 'xpack.alert.panelUpdate', show: isMaster.value && !isEE.value },
    { value: 'appUpdate', label: 'xpack.alert.appUpdate', show: true },
];

function checkRange(value: any, min: number, max: number, callback: any) {
    const num = Number(value);
    if (isNaN(num)) {
        return callback(new Error(i18n.global.t('commons.rule.number')));
    }
    if (num < min || num > max) {
        return callback(new Error(i18n.global.t('commons.rule.numberRange', [min, max])));
    }
    callback();
}

function checkCycle(rule: any, value: any, callback: any) {
    if (value === '') return callback();

    const type = dialogData.value.rowData.type;

    if (type === 'ssl') {
        return checkRange(value, 1, 60, callback);
    } else if (ipTypes.includes(type)) {
        return checkRange(value, 1, 200, callback);
    } else {
        return checkRange(value, 1, 30, callback);
    }
}

function checkCount(rule: any, value: any, callback: any) {
    if (value === '') return callback();

    const type = dialogData.value.rowData.type;
    const cycle = dialogData.value.rowData.cycle;

    if (avgTypes.includes(type) || ipTypes.includes(type)) {
        return checkRange(value, 1, 100, callback);
    }
    if (type === 'disk' && cycle === 2) {
        return checkRange(value, 1, 100, callback);
    }
    callback();
}

function checkSendCount(rule: any, value: any, callback: any) {
    if (value === '') return callback();

    if (clusterEditor.value) return checkRange(value, 1, 30, callback);

    const type = dialogData.value.rowData.type;
    const cycle = dialogData.value.rowData.cycle;

    if (type === 'appUpdate' || type === 'disk' || avgTypes.includes(type) || ipTypes.includes(type)) {
        return checkRange(value, 1, 50, callback);
    } else if (noParamTypes.includes(type)) {
        return checkRange(value, 1, 30, callback);
    } else {
        if (cycle > 0) {
            return checkRange(value, 1, cycle, callback);
        }
    }
    callback();
}

function checkLoginRegions(_rule: unknown, value: string | undefined, callback: (error?: Error) => void) {
    for (const line of (value || '').split('\n')) {
        if (!line.trim()) continue;
        const parts = line.split('/');
        if (parts.length > 2 || parts.some((part) => !part.trim() || /[*,，、;；／]/.test(part))) {
            return callback(new Error(t('xpack.alert.loginRegionInvalid')));
        }
    }
    callback();
}

function checkIPs(rule: any, value: any, callback: any) {
    if (!ipTypes.includes(dialogData.value.rowData.type)) return callback();
    if (typeof value === 'string' && value.trim() !== '') {
        let addr = value.split('\n');
        for (const item of addr) {
            if (item === '') {
                continue;
            }
            if (item.includes('0.0.0.0') || item.includes('::')) {
                return callback(new Error(i18n.global.t('firewall.addressFormatError')));
            }
            if (item.indexOf('/') !== -1) {
                if (item.indexOf(':') !== -1) {
                    if (checkCidrV6(item)) {
                        return callback(new Error(i18n.global.t('firewall.addressFormatError')));
                    }
                } else if (checkCidr(item)) {
                    return callback(new Error(i18n.global.t('firewall.addressFormatError')));
                }
            } else if (checkIpV4V6(item)) {
                return callback(new Error(i18n.global.t('firewall.addressFormatError')));
            }
        }
    }
    callback();
}

const initOptions = (type: string, subType: string) => {
    if (type === 'ssl') {
        loadSSLs();
    }
    if (type === 'siteEndTime') {
        loadWebsites();
    }
    if (diskTypes.includes(type)) {
        loadDisks();
    }
    if (type === 'clams') {
        loadClams();
    }
    if (type === 'cronJob' && cronjobTypes.includes(subType)) {
        loadCronJob(subType);
    }
};

const handleClose = () => {
    visible.value = false;
    clusterEditor.value = undefined;
    cronJobOptions.value = [];
};

watch(canUseClusterAlerts, (available) => {
    if (!available && clusterEditor.value) handleClose();
});

const isClusterAlertTask = (row?: Alert.AlertInfo) => row?.type === 'cronJob' && row.subType === clusterBackupTaskType;

const changeType = () => {
    const rowData = dialogData.value.rowData;
    if (!rowData) return;
    rowData.advancedParams = '';
    rowData.loginRegions = '';
    if (isClusterAlertTask(rowData)) {
        if (dialogData.value.title !== 'create' || !canUseClusterAlerts.value || clusterEditor.value) return;
        rowData.project = '';
        rowData.cycle = 0;
        rowData.count = 0;
        rowData.sendCount = 3;
        rowData.alertTriggerMode = normalizeCronjobAlertMode(rowData.alertTriggerMode);
        rowData.method = '';
        setSendMethods(rowData);
        formRef.value?.clearValidate(['project', 'sendCount', 'sendMethod']);
        clusterEditor.value = { mode: 'create', loading: true };
        void loadClusterAlertOptions(clusterEditor.value);
        return;
    }
    if (clusterEditor.value?.mode === 'create') {
        clusterEditor.value = undefined;
        if (rowData.subType === clusterBackupTaskType) rowData.subType = 'shell';
        setSendMethods(rowData);
    }
    const typeToCycleMap = {
        ssl: 15,
        siteEndTime: 15,
        panelPwdEndTime: 15,
        panelUpdate: 0,
        appUpdate: 0,
        disk: 2,
        cpu: 5,
        load: 5,
        memory: 5,
        clams: 0,
        app: 0,
        website: 0,
        database: 0,
        directory: 0,
        log: 0,
        snapshot: 0,
        shell: 0,
        curl: 0,
        cutWebsiteLog: 0,
        clean: 0,
        ntp: 0,
        sshLogin: 30,
        panelLogin: 30,
        nodeException: 0,
        licenseException: 0,
    };

    const typeToCountMap = {
        ssl: 0,
        siteEndTime: 0,
        panelPwdEndTime: 0,
        panelUpdate: 0,
        appUpdate: 0,
        disk: 80,
        cpu: 80,
        load: 80,
        memory: 80,
        clams: 0,
        app: 0,
        website: 0,
        database: 0,
        directory: 0,
        log: 0,
        snapshot: 0,
        shell: 0,
        curl: 0,
        cutWebsiteLog: 0,
        clean: 0,
        ntp: 0,
        sshLogin: 3,
        panelLogin: 3,
        nodeException: 0,
        licenseException: 0,
    };
    const typeToProjectMap = {
        ssl: 'all',
        siteEndTime: 'all',
        panelPwdEndTime: 'all',
        panelUpdate: 'all',
        appUpdate: 'all',
        disk: 'all',
        cpu: 'all',
        load: 'all',
        memory: 'all',
        clams: '',
        app: '',
        website: '',
        database: '',
        directory: '',
        log: '',
        snapshot: '',
        shell: '',
        curl: '',
        cutWebsiteLog: '',
        clean: '',
        ntp: '',
        sshLogin: 'all',
        panelLogin: 'all',
        nodeException: 'all',
        licenseException: 'all',
    };

    let type = rowData.type;
    let subType = rowData.type;
    if (rowData.type === 'cronJob') {
        subType = typeof rowData.subType === 'undefined' ? 'shell' : rowData.subType;
        type = subType;
        rowData.subType = subType;
    }
    if (cronjobTypes.includes(type)) {
        rowData.project = '';
        rowData.cycle = 0;
        rowData.count = 0;
        rowData.alertTriggerMode = rowData.alertTriggerMode || 'failed';
    }
    rowData.project = typeof typeToProjectMap[type] !== 'undefined' ? typeToProjectMap[type] : rowData.project;
    rowData.cycle = typeof typeToCycleMap[type] !== 'undefined' ? typeToCycleMap[type] : rowData.cycle;
    rowData.count = typeof typeToCountMap[type] !== 'undefined' ? typeToCountMap[type] : rowData.count;

    if (type === 'appUpdate') {
        rowData.sendCount = 1;
        formRef.value?.clearValidate();
        return;
    }
    rowData.sendCount = 3;
    formRef.value.validate();
    initOptions(rowData.type, subType);
};

const changeCycle = () => {
    if (diskTypes.includes(dialogData.value.rowData.type)) {
        dialogData.value.rowData.count = dialogData.value.rowData.cycle == 1 ? 30 : 80;
        formRef.value.validate();
    }
};

const loadWebsites = async () => {
    const res = await listWebsites();
    websiteOptions.value = res.data || [];
};

const loadSSLs = async () => {
    const res = await listSSL({});
    sslOptions.value = res.data || [];
};

const loadDisks = async () => {
    const res = await ListDisks();
    diskOptions.value = res.data || [];
};

const loadClams = async () => {
    const row = dialogData.value.rowData;
    const res = await ListClams();
    if (!visible.value || row !== dialogData.value.rowData || row?.type !== 'clams') return;
    clamsOptions.value = res.data || [];
    row.project = row.project || String(clamsOptions.value[0]?.id || '');
};

const loadCronJob = async (jobType: string) => {
    const row = dialogData.value.rowData;
    const res = await ListCronJob({
        type: jobType,
        name: '',
        status: '',
    });
    if (!visible.value || row !== dialogData.value.rowData || row?.type !== 'cronJob' || row.subType !== jobType)
        return;
    cronJobOptions.value = res.data || [];
    row.project = row.project || String(cronJobOptions.value[0]?.id || '');
};

const formatTitle = (row: Alert.AlertInfo) => {
    const type = row.type === 'cronJob' ? row.subType : row.type;
    if (cronjobTypes.includes(type)) {
        return t('xpack.alert.notificationTitle', [t('cronjob.' + type), formatCronJobName(Number(row.project))]);
    }
    const titleTemplates = {
        ssl: () => {
            return row.project === 'all'
                ? t('xpack.alert.allSslTitle')
                : t('xpack.alert.sslTitle', [formatSSLName(Number(row.project))]);
        },
        siteEndTime: () => {
            return row.project === 'all'
                ? t('xpack.alert.allSiteEndTimeTitle')
                : t('xpack.alert.siteEndTimeTitle', [formatWebsiteName(Number(row.project))]);
        },
        panelPwdEndTime: () => t('xpack.alert.panelPwdEndTimeTitle'),
        panelUpdate: () => t('xpack.alert.panelUpdateTitle'),
        appUpdate: () => t('xpack.alert.appUpdate'),
        cpu: () => t('xpack.alert.cpuTitle'),
        memory: () => t('xpack.alert.memoryTitle'),
        load: () => t('xpack.alert.loadTitle'),
        disk: () => {
            return row.project === 'all' ? t('xpack.alert.allDiskTitle') : t('xpack.alert.diskTitle', [row.project]);
        },
        clams: () => t('xpack.alert.clamsTitle', [formatClamName(Number(row.project))]),
        nodeException: () => t('xpack.alert.nodeException'),
        licenseException: () => t('xpack.alert.licenseException'),
        panelLogin: () => t('xpack.alert.panelLogin'),
        sshLogin: () => t('xpack.alert.sshLogin'),
    };

    return titleTemplates[row.type] ? titleTemplates[row.type]() : '';
};

const formatSSLName = (id: number) => {
    const sslObject = sslOptions.value.find((item) => item.id === id);
    return sslObject ? sslObject.primaryDomain : undefined;
};

const formatWebsiteName = (id: number) => {
    const websiteOption = websiteOptions.value.find((item: { id: number }) => item.id === id);
    return websiteOption ? websiteOption.primaryDomain : undefined;
};

const formatClamName = (id: number) => {
    const clamObject = clamsOptions.value.find((item) => item.id === id);
    return clamObject ? clamObject.name : undefined;
};

const formatCronJobName = (id: number) => {
    const cronJobOption = cronJobOptions.value.find((item: { id: number }) => item.id === id);
    return cronJobOption ? cronJobOption.name : undefined;
};

const emit = defineEmits<{ (e: 'search'): void }>();

const onSubmit = async (formEl: FormInstance | undefined) => {
    if (loading.value) return;
    if (!formEl) return;
    const editor = clusterEditor.value;
    const row = dialogData.value.rowData;
    if (!row || Boolean(editor) !== isClusterAlertTask(row)) return;
    if (editor && (!canUseClusterAlerts.value || !editor.options?.available || !allConfigValues.value.length)) return;
    loading.value = true;
    await formEl.validate(async (valid) => {
        if (!valid || row !== dialogData.value.rowData || editor !== clusterEditor.value || !visible.value) {
            loading.value = false;
            return;
        }
        const sendMethods = row.sendMethod.includes(ALL_SEND_METHOD) ? allConfigValues.value : row.sendMethod;
        if (editor) {
            try {
                const selectedID = clusterPlanOptions.value.find(({ id }) => String(id) === row.project)?.id;
                if (!selectedID) return;
                const planID = editor.mode === 'edit' ? editor.plan.planID : selectedID;
                const invalid = sendMethods.find((method) => !allConfigValues.value.includes(method));
                if (invalid) {
                    MsgError(t('xpack.alert.methodInvalid', [invalid]));
                    return;
                }
                const extension = await loadClusterBackupCronjobExtension();
                if (!extension || editor !== clusterEditor.value || !visible.value || !canUseClusterAlerts.value)
                    return;
                await extension.updateClusterBackupAlert(planID, {
                    ...(editor.mode === 'create' ? { create: true } : { updatedAt: editor.plan.updatedAt }),
                    ...(selectedID !== planID ? { targetPlanID: selectedID } : {}),
                    alertCount: row.sendCount,
                    alertMethod: sendMethods.join(','),
                    alertTriggerMode: row.alertTriggerMode || 'failed',
                });
                MsgSuccess(t(editor.mode === 'create' ? 'commons.msg.createSuccess' : 'commons.msg.updateSuccess'));
                emit('search');
                if (clusterEditor.value === editor) visible.value = false;
            } catch {
            } finally {
                loading.value = false;
            }
            return;
        }
        const { loginRegions, ...fields } = row;
        const payload = {
            ...fields,
            method: sendMethods.join(','),
            title: formatTitle(row),
        };
        if (ipTypes.includes(payload.type) && loginRegions?.trim()) {
            const regions = loginRegions
                .split('\n')
                .map((line) => line.trim())
                .filter(Boolean);
            payload.advancedParams = JSON.stringify({ ips: payload.advancedParams || '', regions });
        }
        if (payload.type === 'cronJob') {
            payload.type = payload.subType;
            payload.advancedParams = setCronjobAlertMode(payload.advancedParams, payload.alertTriggerMode || 'failed');
        }
        try {
            if (dialogData.value.title === 'create') {
                await CreateAlert(payload);
                MsgSuccess(i18n.global.t('commons.msg.createSuccess'));
            } else if (dialogData.value.title === 'edit') {
                await UpdateAlert(payload);
                MsgSuccess(i18n.global.t('commons.msg.updateSuccess'));
            }
            emit('search');
            visible.value = false;
        } catch (err) {
        } finally {
            loading.value = false;
        }
    });
};

const isEver = (time: string) => {
    const expireDate = new Date(time);
    return expireDate < new Date('1970-01-02');
};

const quickJump = (name: string) => {
    handleClose();
    routerToName(name);
};

defineExpose({
    acceptParams,
    acceptClusterPlan,
});
</script>
<style scoped lang="scss">
.tagClass {
    float: right;
    margin-right: 10px;
    font-size: 12px;
    margin-top: 5px;
}

.alert-config-option {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    width: 100%;
    min-width: 0;
}

.alert-config-option__name {
    flex: 1 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}

.alert-config-option__tag {
    flex: 0 0 auto;
}

.alert-config-option--all {
    justify-content: flex-start;
}

:global(.alert-config-method-dropdown .el-select-dropdown__item) {
    padding-right: 52px;
}

:global(.alert-config-method-dropdown .el-select-dropdown__item.is-selected::after) {
    right: 16px;
}
</style>
