<template>
    <DrawerPro
        v-model="visible"
        :header="item ? $t('commons.button.edit') : $t('apiKeyManagement.create')"
        size="min(640px, 100vw)"
        :confirm-before-close="true"
        @before-close="beforeClose"
    >
        <el-form
            ref="formRef"
            :model="form"
            :rules="rules"
            label-position="top"
            class="text-[var(--el-text-color-regular)]"
            @submit.prevent="submit"
        >
            <el-alert v-if="!item" type="warning" :closable="false" class="!mb-4">
                <ul class="m-0 list-disc space-y-1 pl-4 break-words leading-6">
                    <li>
                        <span class="text-[var(--panel-alert-error-text-color,var(--el-color-danger))]">
                            {{ $t('setting.apiInterfaceAlert1') }}
                        </span>
                    </li>
                    <li>
                        <span class="text-[var(--panel-alert-error-text-color,var(--el-color-danger))]">
                            {{ $t('setting.apiInterfaceAlert2') }}
                        </span>
                    </li>
                    <li>
                        <el-link
                            href="/1panel/swagger/index.html"
                            target="_blank"
                            rel="noopener noreferrer"
                            type="warning"
                        >
                            {{ $t('setting.apiInterfaceAlert3') }}
                        </el-link>
                    </li>
                    <li>
                        <el-link
                            :href="`${docsUrl}/dev_manual/api_manual/`"
                            target="_blank"
                            rel="noopener noreferrer"
                            type="warning"
                        >
                            {{ $t('setting.apiInterfaceAlert4') }}
                        </el-link>
                    </li>
                </ul>
            </el-alert>
            <el-alert
                v-if="uncertain"
                :title="$t('apiKeyManagement.uncertain')"
                type="warning"
                :closable="false"
                class="mb-4"
            />
            <el-form-item :label="$t('commons.table.name')" prop="name">
                <el-input v-model.trim="form.name" :maxlength="64" :disabled="busy || uncertain || isLegacy" />
            </el-form-item>
            <el-form-item v-if="!isLegacy" :label="$t('commons.table.description')" prop="description">
                <el-input
                    v-model="form.description"
                    type="textarea"
                    :maxlength="256"
                    :rows="2"
                    :disabled="busy || uncertain"
                />
            </el-form-item>
            <el-form-item :label="$t('setting.ipWhiteList')" prop="ipWhiteList">
                <el-radio-group v-model="ipMode" :disabled="busy || uncertain" class="mb-2">
                    <el-radio value="restricted">{{ $t('apiKeyManagement.specifiedIPs') }}</el-radio>
                    <el-radio value="any">{{ $t('apiKeyManagement.anyIP') }}</el-radio>
                </el-radio-group>
                <el-input
                    v-if="ipMode === 'restricted'"
                    v-model="form.ipWhiteList"
                    type="textarea"
                    :rows="4"
                    :maxlength="4096"
                    :disabled="busy || uncertain"
                    :placeholder="$t('setting.ipWhiteListEgs')"
                />
                <div v-if="ipMode === 'restricted'" class="mt-2 w-full space-y-2">
                    <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
                        <span class="text-xs text-[var(--el-text-color-secondary)]">
                            {{ $t('apiKeyManagement.currentIP') }}
                        </span>
                        <span class="min-w-0 break-all font-mono text-sm" aria-live="polite">
                            {{ currentIP || '—' }}
                        </span>
                        <el-button
                            link
                            type="primary"
                            :loading="ipPreviewLoading"
                            :disabled="busy || uncertain"
                            @click="refreshIPPreview"
                        >
                            {{ $t('commons.button.refresh') }}
                        </el-button>
                        <el-button
                            v-if="!currentIPListed"
                            link
                            type="primary"
                            :disabled="busy || uncertain || !canAppendCurrentIP || ipAppendTooLong"
                            @click="appendCurrentIP"
                        >
                            {{ $t('apiKeyManagement.addCurrentIP') }}
                        </el-button>
                    </div>
                    <div
                        v-if="ipPreviewError || ipAppendTooLong"
                        class="text-xs text-[var(--el-color-danger)]"
                        role="status"
                    >
                        {{ ipPreviewError || $t('apiKeyManagement.currentIPLimit') }}
                    </div>
                </div>
                <span class="input-help mt-2 leading-5">{{ $t('apiKeyManagement.ipHelp') }}</span>
            </el-form-item>
            <el-form-item :label="$t('setting.apiTrustedProxies')" prop="apiTrustedProxies">
                <el-input
                    v-model="form.apiTrustedProxies"
                    type="textarea"
                    :rows="2"
                    :maxlength="4096"
                    :disabled="busy || uncertain"
                />
                <span class="input-help mt-2 leading-5">{{ $t('setting.apiTrustedProxiesHelper') }}</span>
            </el-form-item>
            <el-form-item :label="$t('apiKeyManagement.signatureWindow')" prop="apiKeyValidityTime">
                <el-input-number
                    v-model="form.apiKeyValidityTime"
                    :min="0"
                    :max="isLegacy ? undefined : 1440"
                    :precision="0"
                    :disabled="busy || uncertain"
                />
                <span class="ml-2">{{ $t('commons.units.minute') }}</span>
                <span class="input-help mt-2 leading-5">{{ $t('setting.apiKeyValidityTimeHelper') }}</span>
            </el-form-item>
            <el-form-item v-if="!isLegacy" :label="$t('apiKeyManagement.expiresAt')" prop="expiresAt">
                <el-checkbox v-model="neverExpires" :disabled="busy || uncertain" class="w-full mb-2">
                    {{ $t('apiKeyManagement.never') }}
                </el-checkbox>
                <el-date-picker
                    v-if="!neverExpires"
                    v-model="form.expiresAt"
                    type="datetime"
                    :disabled="busy || uncertain"
                    :clearable="false"
                    :show-now="false"
                    class="!w-full"
                />
            </el-form-item>
            <el-form-item>
                <el-checkbox v-model="form.allowAppBinding" :disabled="busy || uncertain">
                    {{ $t('apiKeyManagement.allowAppBinding') }}
                </el-checkbox>
                <span class="input-help mt-2 leading-5">{{ $t('apiKeyManagement.bindingDisableHelp') }}</span>
            </el-form-item>
        </el-form>
        <template #footer>
            <el-button :disabled="busy" @click="beforeClose(() => (visible = false))">
                {{ $t('commons.button.cancel') }}
            </el-button>
            <el-button type="primary" :loading="busy" @click="submit">
                {{ $t(item ? 'commons.button.save' : 'apiKeyManagement.create') }}
            </el-button>
        </template>
    </DrawerPro>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue';
import type { FormInstance } from 'element-plus';
import { isAxiosError } from 'axios';
import { v4 as uuidv4 } from 'uuid';
import { onBeforeRouteLeave } from 'vue-router';
import DrawerPro from '@/components/drawer-pro/index.vue';
import type { APIKey } from '@/api/interface/api-key';
import { createAPIKey, previewAPIKeyIP, updateAPIKey } from '@/api/modules/api-key';
import { ANY_API_KEY_IP, defaultAPIKeyExpiry, isAnyAPIKeyIP, normalizeAPIKeyIPs } from '@/utils/api-key';
import { checkCidr, checkCidrV6, checkIpV4V6 } from '@/utils/validate';
import { Rules } from '@/global/form-rules';
import { MsgSuccess, MsgWarning } from '@/utils/message';
import { useGlobalStore } from '@/composables/useGlobalStore';
import i18n from '@/lang';

const emit = defineEmits<{ changed: []; created: [item: APIKey.Item] }>();
const { globalStore, docsUrl } = useGlobalStore();
const visible = ref(false);
const busy = ref(false);
const uncertain = ref(false);
const item = ref<APIKey.Item>();
const formRef = ref<FormInstance>();
const ipMode = ref('restricted');
const neverExpires = ref(false);
const isLegacy = computed(() => item.value?.kind === 'legacy');
const form = reactive<APIKey.Editable>({
    name: '',
    description: '',
    ipWhiteList: '',
    apiTrustedProxies: '',
    apiKeyValidityTime: 120,
    expiresAt: null,
    allowAppBinding: false,
});
let requestID = '';
let pendingCreate: (APIKey.Editable & { requestID: string }) | undefined;
let editorVersion = 0;
const currentIP = ref('');
const ipPreviewLoading = ref(false);
const ipPreviewError = ref('');
let ipPreviewController: AbortController | undefined;

const clearIPPreview = () => {
    ipPreviewController?.abort();
    ipPreviewController = undefined;
    currentIP.value = '';
    ipPreviewLoading.value = false;
    ipPreviewError.value = '';
};

const refreshIPPreview = async () => {
    if (!visible.value || ipMode.value !== 'restricted' || busy.value || uncertain.value) return;
    clearIPPreview();
    const proxies = normalizeAPIKeyIPs(form.apiTrustedProxies);
    const controller = new AbortController();
    ipPreviewController = controller;
    ipPreviewLoading.value = true;
    try {
        const response = await previewAPIKeyIP({ apiTrustedProxies: proxies }, controller.signal);
        if (ipPreviewController !== controller) return;
        const ip = response?.data?.ip?.trim();
        if (!ip || checkIpV4V6(ip) || !ipIdentity(ip)) {
            ipPreviewError.value = i18n.global.t('apiKeyManagement.currentIPError');
            return;
        }
        currentIP.value = ip;
    } catch {
        if (ipPreviewController === controller && !controller.signal.aborted) {
            ipPreviewError.value = i18n.global.t('apiKeyManagement.currentIPError');
        }
    } finally {
        if (ipPreviewController === controller) {
            ipPreviewLoading.value = false;
            ipPreviewController = undefined;
        }
    }
};

const ensureIPPreview = () => {
    if (!ipPreviewController && !currentIP.value && !ipPreviewError.value) void refreshIPPreview();
};

const ipIdentity = (value: string) => {
    const parts = value.split('/');
    const [address, prefix] = parts;
    if (parts.length > 2) return undefined;
    if (checkIpV4V6(address) || (prefix !== undefined && prefix !== (address.includes(':') ? '128' : '32'))) {
        return undefined;
    }
    try {
        return new URL(address.includes(':') ? `http://[${address}]` : `http://${address}`).hostname;
    } catch {
        return undefined;
    }
};
const canAppendCurrentIP = computed(
    () => visible.value && ipMode.value === 'restricted' && !!currentIP.value && !ipPreviewLoading.value,
);
const currentIPListed = computed(() => {
    if (!canAppendCurrentIP.value) return false;
    const identity = ipIdentity(currentIP.value);
    return (
        !!identity &&
        normalizeAPIKeyIPs(form.ipWhiteList)
            .split('\n')
            .some((ip) => ipIdentity(ip) === identity)
    );
});
const currentIPWhitelist = computed(() => normalizeAPIKeyIPs(`${form.ipWhiteList}\n${currentIP.value}`));
const ipAppendTooLong = computed(
    () => canAppendCurrentIP.value && !currentIPListed.value && currentIPWhitelist.value.length > 4096,
);
const appendCurrentIP = () => {
    if (busy.value || uncertain.value || !canAppendCurrentIP.value || currentIPListed.value || ipAppendTooLong.value)
        return;
    form.ipWhiteList = currentIPWhitelist.value;
    formRef.value?.clearValidate('ipWhiteList');
};

const discardEditor = () => {
    clearIPPreview();
    editorVersion++;
    visible.value = false;
    busy.value = false;
};

const validateIPs = (_rule: unknown, value: string, callback: (error?: Error) => void) => {
    const entries = normalizeAPIKeyIPs(value).split('\n').filter(Boolean);
    const invalid = entries.some((entry) =>
        entry.includes('/') ? (entry.includes(':') ? checkCidrV6(entry) : checkCidr(entry)) : checkIpV4V6(entry),
    );
    callback(invalid ? new Error(i18n.global.t('firewall.addressFormatError')) : undefined);
};
const rules = {
    name: [Rules.requiredInput],
    ipWhiteList: [
        {
            validator: (rule: unknown, value: string, callback: (error?: Error) => void) => {
                if (ipMode.value === 'any') return callback();
                if (!normalizeAPIKeyIPs(value)) return callback(new Error(i18n.global.t('commons.rule.requiredInput')));
                validateIPs(rule, value, callback);
            },
            trigger: 'blur',
        },
    ],
    apiTrustedProxies: [{ validator: validateIPs, trigger: 'blur' }],
    apiKeyValidityTime: [Rules.requiredInput, Rules.integerNumberWith0],
    expiresAt: [
        {
            validator: (_rule: unknown, value: string | null, callback: (error?: Error) => void) => {
                callback(
                    isLegacy.value || neverExpires.value || (value && new Date(value).getTime() > Date.now())
                        ? undefined
                        : new Error(i18n.global.t('apiKeyManagement.futureExpiry')),
                );
            },
            trigger: 'change',
        },
    ],
};

const open = (existing?: APIKey.Item, fromApp = false) => {
    clearIPPreview();
    editorVersion++;
    item.value = existing;
    uncertain.value = false;
    pendingCreate = undefined;
    requestID = uuidv4();
    Object.assign(
        form,
        existing
            ? { ...existing }
            : {
                  name: '',
                  description: '',
                  ipWhiteList: '',
                  apiTrustedProxies: '',
                  apiKeyValidityTime: 120,
                  expiresAt: defaultAPIKeyExpiry(),
                  allowAppBinding: fromApp,
              },
    );
    if (isLegacy.value) form.name = i18n.global.t('apiKeyManagement.legacy');
    form.ipWhiteList = form.ipWhiteList.replace(/,/g, '\n');
    form.apiTrustedProxies = form.apiTrustedProxies.replace(/,/g, '\n');
    neverExpires.value = !form.expiresAt;
    ipMode.value = isAnyAPIKeyIP(form.ipWhiteList) ? 'any' : 'restricted';
    visible.value = true;
    nextTick(() => {
        formRef.value?.clearValidate();
        ensureIPPreview();
    });
};

const beforeClose = (done: () => void) => {
    if (busy.value) return;
    if (uncertain.value) emit('changed');
    done();
};

const submit = async () => {
    if (busy.value) return;
    busy.value = true;
    const ticket = editorVersion;
    try {
        if (!(await formRef.value?.validate().catch(() => false)) || ticket !== editorVersion) return;
        const payload: APIKey.Editable = {
            name: form.name.trim(),
            description: form.description,
            ipWhiteList: ipMode.value === 'any' ? ANY_API_KEY_IP : normalizeAPIKeyIPs(form.ipWhiteList),
            apiTrustedProxies: normalizeAPIKeyIPs(form.apiTrustedProxies),
            apiKeyValidityTime: form.apiKeyValidityTime,
            expiresAt: isLegacy.value || neverExpires.value ? null : new Date(form.expiresAt!).toISOString(),
            allowAppBinding: form.allowAppBinding,
        };
        if (item.value) {
            const response = await updateAPIKey({ ...payload, id: item.value.id, revision: item.value.revision });
            if (ticket !== editorVersion) return;
            if (response.data?.terminalClosePending) MsgWarning(i18n.global.t('apiKeyManagement.closePending'));
            else MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
            visible.value = false;
        } else {
            pendingCreate ??= { ...payload, requestID };
            const response = await createAPIKey(pendingCreate);
            if (ticket !== editorVersion) return;
            uncertain.value = false;
            pendingCreate = undefined;
            MsgSuccess(i18n.global.t('commons.msg.createSuccess'));
            visible.value = false;
            emit('changed');
            emit('created', response.data.item);
            return;
        }
        emit('changed');
    } catch (error) {
        if (ticket === editorVersion && !item.value) {
            uncertain.value = isAxiosError(error);
            if (!uncertain.value) pendingCreate = undefined;
        }
    } finally {
        if (ticket === editorVersion) busy.value = false;
    }
};
watch(
    ipMode,
    async () => {
        // Clear after the hidden input's pending blur validation has settled.
        await nextTick();
        formRef.value?.clearValidate('ipWhiteList');
        ensureIPPreview();
    },
    { flush: 'post' },
);
watch(ipMode, clearIPPreview, { flush: 'sync' });
watch(() => normalizeAPIKeyIPs(form.apiTrustedProxies), clearIPPreview, { flush: 'sync' });
watch(
    visible,
    (value) => {
        if (!value) clearIPPreview();
    },
    { flush: 'sync' },
);
watch(
    () => globalStore.isLogin,
    (loggedIn) => {
        if (!loggedIn) discardEditor();
    },
    { flush: 'sync' },
);
onBeforeUnmount(discardEditor);
onBeforeRouteLeave((to) => {
    if (!globalStore.isLogin || ['entrance', 'Expired', 'EnterpriseLicenseRequired'].includes(String(to.name))) {
        discardEditor();
        return true;
    }
    if (busy.value) return false;
    discardEditor();
    return true;
});
defineExpose({ open });
</script>
