<template>
    <DrawerPro v-model="open" :header="$t('commons.button.download')" @close="handleClose" size="large">
        <el-form
            ref="fileForm"
            label-position="top"
            :model="addForm"
            label-width="100px"
            :rules="rules"
            v-loading="loading"
        >
            <el-form-item :label="$t('file.downloadUrl')" prop="url">
                <el-input v-model="addForm.url" @input="handleUrlInput" />
            </el-form-item>
            <el-form-item :label="$t('file.wgetDownloadMethod')">
                <el-select
                    :model-value="downloadMethod"
                    class="w-full"
                    :disabled="preferenceSaving || loading"
                    @change="handleMethodChange"
                >
                    <el-option :label="$t('file.wgetDirectLink')" value="direct" />
                    <el-option :label="$t('file.wgetShareLink')" value="share" />
                    <el-option label="Basic Auth" value="basic" />
                    <el-option label="Bearer Token" value="bearer" />
                </el-select>
                <el-text
                    v-if="addForm.authType && (downloadUrl?.protocol === 'http:' || addForm.ignoreCertificate)"
                    class="w-full"
                    type="warning"
                    size="small"
                >
                    {{ $t('file.wgetAuthInsecure') }}
                </el-text>
            </el-form-item>
            <el-form-item v-if="addForm.isShare" :label="$t('file.wgetSharePassword')">
                <el-input
                    v-model="addForm.sharePassword"
                    type="password"
                    show-password
                    autocomplete="new-password"
                    :placeholder="$t('file.wgetSharePasswordPlaceholder')"
                />
            </el-form-item>
            <template v-else-if="addForm.authType === 'basic'">
                <el-form-item :label="$t('commons.login.username')" prop="username">
                    <el-input v-model="addForm.username" autocomplete="off" />
                </el-form-item>
                <el-form-item :label="$t('commons.login.password')" prop="password">
                    <el-input v-model="addForm.password" type="password" show-password autocomplete="new-password" />
                </el-form-item>
            </template>
            <el-form-item v-else-if="addForm.authType === 'bearer'" label="Token" prop="token">
                <el-input v-model="addForm.token" type="password" show-password autocomplete="new-password" />
            </el-form-item>
            <el-form-item :label="$t('file.path')" prop="path">
                <el-input v-model="addForm.path">
                    <template #prepend>
                        <el-button icon="Folder" @click="fileRef.acceptParams({ path: addForm.path })" />
                    </template>
                </el-input>
            </el-form-item>
            <el-form-item v-if="!addForm.useServerFilename" :label="$t('commons.table.name')" prop="name">
                <el-input v-model="addForm.name"></el-input>
            </el-form-item>
            <el-form-item>
                <el-checkbox
                    v-model="addForm.useServerFilename"
                    :disabled="
                        (!preferenceReady && !addForm.isShare) || preferenceLoading || preferenceSaving || loading
                    "
                    class="!h-auto [&_.el-checkbox__label]:whitespace-normal"
                    @change="saveServerFilenamePreference"
                >
                    {{ $t('file.useServerFilename') }}
                </el-checkbox>
            </el-form-item>
            <el-form-item>
                <el-checkbox v-model="addForm.useProxy">
                    {{ $t('file.useProxy') }}
                </el-checkbox>
                <span class="input-help">{{ $t('file.useProxyHelper') }}</span>
            </el-form-item>
            <el-form-item>
                <el-checkbox v-model="addForm.ignoreCertificate">
                    {{ $t('file.ignoreCertificate') }}
                </el-checkbox>
                <span class="input-help">{{ $t('file.ignoreCertificateHelper') }}</span>
            </el-form-item>
        </el-form>
        <el-alert
            v-if="isAppendOnly"
            class="mt-4"
            type="warning"
            :title="$t('xpack.tamper.tamperCreateHint')"
            :closable="false"
        />
        <template #footer>
            <span class="dialog-footer">
                <el-button @click="handleClose()" :disabled="loading">{{ $t('commons.button.cancel') }}</el-button>
                <el-button
                    type="primary"
                    @click="submit(fileForm)"
                    :disabled="loading || preferenceLoading || preferenceSaving"
                >
                    {{ $t('commons.button.confirm') }}
                </el-button>
            </span>
        </template>
    </DrawerPro>
    <FileList ref="fileRef" @choose="getPath" />
</template>

<script lang="ts" setup>
import type { File } from '@/api/interface/file';
import { getFileDownloadPreference, updateFileDownloadPreference, wgetFile } from '@/api/modules/files';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { Rules } from '@/global/form-rules';
import i18n from '@/lang';
import { FormInstance, FormRules } from 'element-plus';
import { computed, reactive, ref, watch } from 'vue';
import FileList from '@/components/file-list/index.vue';
import { MsgSuccess } from '@/utils/message';
import { getFilenameFromUrl, getFileSharePasswordFromHash, removeFileSharePasswordFromHash } from '@/utils/file';

interface WgetProps {
    path: string;
    isAppendOnly?: boolean;
}

type DownloadMethod = 'direct' | 'share' | NonNullable<File.FileWget['authType']>;

const fileForm = ref<FormInstance>();
const loading = ref(false);
const preferenceLoading = ref(false);
const preferenceSaving = ref(false);
const preferenceReady = ref(false);
let preferenceToken = 0;
let savedServerFilename = false;
let manualShareMode: boolean | undefined;
const isAppendOnly = ref(false);
let open = ref(false);
let submitData = ref(false);
const fileRef = ref();
const { currentNode } = useGlobalStore();

const shareDownloadPath = '/api/v2/files/share/download';
const sharePagePath = /^\/s\/[a-zA-Z0-9]{10,16}\/?$/;
const parseDownloadUrl = (value: string) => {
    if (!value) return;
    try {
        const url = new URL(value);
        return url.protocol === 'http:' || url.protocol === 'https:' ? url : undefined;
    } catch {
        return undefined;
    }
};

const isValidShareLink = (url: URL) =>
    sharePagePath.test(url.pathname) ||
    (url.pathname === shareDownloadPath && /^[a-zA-Z0-9]{10,16}$/.test(url.searchParams.get('code') || ''));

const validateWgetUrl = (_rule: unknown, value: string, callback: (e?: Error) => void) => {
    if (!value?.trim()) return callback();
    const url = parseDownloadUrl(value);
    if (!url) return callback(new Error(i18n.global.t('file.wgetUrlInvalid')));
    if (addForm.isShare && !isValidShareLink(url)) return callback(new Error(i18n.global.t('file.shareInvalid')));
    if (addForm.authType && (url.username || url.password)) {
        return callback(new Error(i18n.global.t('file.wgetAuthUrlConflict')));
    }
    callback();
};

const rules = reactive<FormRules>({
    name: [Rules.requiredInput],
    path: [Rules.requiredInput],
    url: [Rules.requiredInput, { validator: validateWgetUrl, trigger: 'blur' }],
    username: [
        Rules.requiredInput,
        { pattern: /^(?!\s*$)[^:]+$/, message: i18n.global.t('file.wgetUsernameInvalid'), trigger: 'blur' },
    ],
    password: [Rules.requiredInput],
    token: [
        {
            required: true,
            transform: (value: string) => value.trim(),
            pattern: /^[!-~]+$/,
            message: i18n.global.t('file.wgetTokenInvalid'),
            trigger: 'blur',
        },
    ],
});

const addForm = reactive({
    url: '',
    path: '',
    name: '',
    authType: undefined as File.FileWget['authType'],
    username: '',
    password: '',
    token: '',
    ignoreCertificate: false,
    useProxy: false,
    useServerFilename: false,
    isShare: false,
    sharePassword: undefined as string | undefined,
});

const em = defineEmits(['close']);

const downloadMethod = computed<DownloadMethod>(() => (addForm.isShare ? 'share' : (addForm.authType ?? 'direct')));
const downloadUrl = computed(() => parseDownloadUrl(addForm.url));

const clearCredentials = () => {
    addForm.sharePassword = undefined;
    addForm.username = '';
    addForm.password = '';
    addForm.token = '';
};

watch([() => addForm.authType, () => downloadUrl.value?.origin, currentNode], clearCredentials, { flush: 'sync' });

const handleClose = () => {
    preferenceToken++;
    addForm.isShare = false;
    if (fileForm.value) {
        fileForm.value.resetFields();
    }
    clearCredentials();
    addForm.authType = undefined;
    open.value = false;
    em('close', submitData.value);
};

const getPath = (path: string) => {
    addForm.path = path;
};

const submit = async (formEl: FormInstance | undefined) => {
    if (!formEl || preferenceLoading.value || preferenceSaving.value || loading.value) return;
    await formEl.validate((valid) => {
        if (!valid) {
            return;
        }
        loading.value = true;
        const { authType, username, password, token, ...download } = addForm;
        const params: File.FileWget = download;
        // The API still requires a fallback name when the server supplies the filename.
        if (params.useServerFilename && (params.isShare || !params.name.trim())) {
            params.name = 'download';
        }
        if (authType === 'basic') {
            params.authType = authType;
            params.username = username;
            params.password = password;
        } else if (authType === 'bearer') {
            params.authType = authType;
            params.token = token.trim();
        }
        wgetFile(params, currentNode.value)
            .then(() => {
                MsgSuccess(i18n.global.t('file.downloadStart'));
                submitData.value = true;
                handleClose();
            })
            .catch(() => {
                submitData.value = false;
            })
            .finally(() => {
                loading.value = false;
            });
    });
};

const handleUrlInput = (url: string) => {
    const link = parseDownloadUrl(url);
    const validShare = link && isValidShareLink(link);
    const isShareDownload = link?.pathname === shareDownloadPath;
    const hashPassword = validShare ? getFileSharePasswordFromHash(link.hash) : '';
    // Other sites also use /s/<code>, so require a panel-specific marker for automatic selection.
    const isShare =
        manualShareMode ??
        Boolean(validShare && (isShareDownload || link.searchParams.has('operateNode') || hashPassword));
    if (isShare !== addForm.isShare) {
        addForm.isShare = isShare;
        addForm.useServerFilename = isShare || savedServerFilename;
        addForm.name = '';
        fileForm.value?.clearValidate('url');
    }
    addForm.sharePassword = undefined;
    if (!isShare) {
        addForm.name = getFilenameFromUrl(url);
        return;
    }
    if (!validShare) return;

    const password = isShareDownload ? link.searchParams.get('password') : '';
    addForm.sharePassword = password || hashPassword;
    if (addForm.sharePassword) {
        if (password) link.searchParams.delete('password');
        link.hash = removeFileSharePasswordFromHash(link.hash);
        addForm.url = link.toString();
    }
};

const handleMethodChange = (method: DownloadMethod) => {
    manualShareMode = method === 'share';
    addForm.authType = method === 'basic' || method === 'bearer' ? method : undefined;
    if (manualShareMode !== addForm.isShare) {
        handleUrlInput(addForm.url);
    }
    fileForm.value?.clearValidate('url');
};

const saveServerFilenamePreference = async () => {
    if (addForm.isShare || !preferenceReady.value || preferenceSaving.value) return;
    const token = preferenceToken;
    const value = addForm.useServerFilename;
    preferenceSaving.value = true;
    try {
        await updateFileDownloadPreference(value);
        if (token === preferenceToken) savedServerFilename = value;
    } catch {
        // The request reports the error. Restore the last saved preference below.
    } finally {
        if (token === preferenceToken) {
            if (!addForm.isShare) addForm.useServerFilename = savedServerFilename;
            preferenceSaving.value = false;
        }
    }
};

const acceptParams = async (props: WgetProps) => {
    const token = ++preferenceToken;
    clearCredentials();
    addForm.authType = undefined;
    addForm.path = props.path;
    addForm.name = '';
    isAppendOnly.value = Boolean(props.isAppendOnly);
    open.value = true;
    submitData.value = false;
    addForm.ignoreCertificate = false;
    addForm.useProxy = false;
    manualShareMode = undefined;
    addForm.isShare = false;
    addForm.useServerFilename = false;
    savedServerFilename = false;
    preferenceReady.value = false;
    preferenceSaving.value = false;
    preferenceLoading.value = true;
    try {
        const result = await getFileDownloadPreference();
        if (token !== preferenceToken || !open.value) return;
        savedServerFilename = result.data?.useServerFilename === true;
        if (!addForm.isShare) addForm.useServerFilename = savedServerFilename;
        preferenceReady.value = true;
    } catch {
        // Older Core versions can still use the existing manual-name download flow.
    } finally {
        if (token === preferenceToken) preferenceLoading.value = false;
    }
};

defineExpose({ acceptParams });
</script>
