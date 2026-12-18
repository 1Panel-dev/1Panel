<template>
    <DrawerPro v-model="visible" :header="t('language')" size="small" confirm-before-close @before-close="close">
        <el-alert class="common-prompt" :title="t('languageHint')" type="info" :closable="false" />
        <el-alert
            v-if="legacyCurrent"
            class="common-prompt"
            :title="t('legacyLanguage', [info.current])"
            type="warning"
            :closable="false"
        />
        <el-form v-loading="busy" label-position="top" @submit.prevent>
            <el-form-item :label="t('language')">
                <div class="controls">
                    <el-select v-model="selected" filterable>
                        <template #label>{{ languageLabel(selected) }}</template>
                        <el-option
                            v-for="item in info.installed"
                            :key="item"
                            :label="languageLabel(item)"
                            :value="item"
                        />
                    </el-select>
                    <el-button type="primary" :disabled="!changed" @click="onSwitch">
                        {{ t('switchLanguage') }}
                    </el-button>
                </div>
                <span v-if="changed" class="help-block">{{ t('currentLanguage', [languageLabel(info.current)]) }}</span>
                <el-button v-if="missingPack" type="primary" link @click="installPack">
                    {{ t('installLanguagePack', [missingPack]) }}
                </el-button>
            </el-form-item>
            <el-button v-if="mode === 'closed'" link type="primary" icon="Plus" @click="addLanguage">
                {{ t('addLanguage') }}
            </el-button>
            <template v-else>
                <el-divider />
                <div class="heading">
                    {{ t('newLanguage') }}
                    <el-button v-if="mode === 'install'" link type="primary" @click="reset">
                        {{ $t('commons.button.cancel') }}
                    </el-button>
                </div>
                <div class="controls">
                    <el-select
                        v-if="mode === 'install'"
                        v-model="chosen"
                        filterable
                        clearable
                        :placeholder="t('chooseLanguage')"
                    >
                        <template #header>
                            <el-button link type="primary" icon="EditPen" :disabled="!info.canExecute" @click="manual">
                                {{ t('manualCommand') }}
                            </el-button>
                            <div v-if="!info.canExecute" class="help-block">{{ t('commandAdmin') }}</div>
                        </template>
                        <el-option
                            v-for="item in options"
                            :key="item.code"
                            :label="item.label"
                            :value="item.code"
                            :disabled="item.installed"
                        >
                            {{ item.label }}
                            <span v-if="item.installed" class="installed">{{ t('installedLanguage') }}</span>
                        </el-option>
                    </el-select>
                    <el-input
                        v-else
                        ref="input"
                        v-model="command"
                        clearable
                        :placeholder="t('commandPlaceholder')"
                        maxlength="4096"
                    />
                    <el-button
                        type="primary"
                        :disabled="mode === 'install' ? !chosen : !command.trim()"
                        @click="mode === 'install' ? onInstall() : onExecute()"
                    >
                        {{ $t('commons.button.confirm') }}
                    </el-button>
                    <el-button v-if="mode === 'command'" @click="cancelCommand">
                        {{ $t('commons.button.cancel') }}
                    </el-button>
                </div>
                <span v-if="mode === 'command'" class="help-block text-warning">{{ t('commandWarning') }}</span>
                <span v-else-if="!options.some((item) => !item.installed)" class="help-block">
                    {{ t('noLanguages') }}
                </span>
            </template>
            <pre v-if="output">{{ output }}</pre>
        </el-form>
        <template #footer>
            <el-button :disabled="busy" @click="visible = false">{{ $t('commons.button.close') }}</el-button>
        </template>
    </DrawerPro>
</template>
<script lang="ts" setup>
import { computed, h, nextTick, ref } from 'vue';
import { ElMessageBox, type InputInstance } from 'element-plus';
import { getDeviceLanguage, getDeviceLanguageOptions, applyDeviceLanguage } from '@/api/modules/toolbox';
import type { Toolbox } from '@/api/interface/toolbox';
import { MsgSuccess } from '@/utils/message';
import i18n from '@/lang';
import { languageLabel } from './label';

const emit = defineEmits(['change']);
const t = (key: string, values: string[] = []) => i18n.global.t('toolbox.device.' + key, values);
const visible = ref(false);
const busy = ref(false);
const info = ref<Toolbox.DeviceLanguage>({ current: '', installed: [], canExecute: false });
const supported = ref<string[]>();
const legacyCurrent = computed(() => !!info.value.current && !info.value.current.includes('.UTF-8'));
const selected = ref('');
const missingPack = computed(() => info.value.missingPacks?.[selected.value]);
const changed = computed(() => !!selected.value && selected.value !== info.value.current);
const mode = ref<'closed' | 'install' | 'command'>('closed');
const chosen = ref('');
const command = ref('');
const input = ref<InputInstance>();
const output = ref('');
const options = computed(() => {
    const installed = new Set(info.value.installed);
    const codes = new Set([...(supported.value ?? []), ...installed]);
    return Array.from(codes, (code) => ({ code, label: languageLabel(code), installed: installed.has(code) }));
});

async function addLanguage() {
    mode.value = 'install';
    output.value = '';
    if (supported.value) return;
    busy.value = true;
    try {
        supported.value = (await getDeviceLanguageOptions()).data;
    } catch {
        // Keep the manual command entry available. Reopening Add retries the query.
    } finally {
        busy.value = false;
    }
}

function cancelCommand() {
    command.value = '';
    mode.value = 'install';
}
function reset() {
    command.value = '';
    chosen.value = '';
    mode.value = 'closed';
}
async function manual() {
    output.value = '';
    mode.value = 'command';
    await nextTick();
    input.value?.focus();
}
function close(done: () => void) {
    if (!busy.value) done();
}
async function refresh(preferred?: string) {
    info.value = (await getDeviceLanguage()).data;
    selected.value = preferred && info.value.installed.includes(preferred) ? preferred : info.value.current;
    emit('change', info.value.current);
}
async function open() {
    supported.value = undefined;
    reset();
    output.value = '';
    busy.value = true;
    visible.value = true;
    try {
        await refresh();
    } catch {
        visible.value = false;
    } finally {
        busy.value = false;
    }
}
async function onSwitch() {
    if (!changed.value) return;
    const value = selected.value;
    if (await confirmAction(t('switchConfirm', [languageLabel(value)]), t('language'))) {
        await execute('switch', value);
    }
}

async function installPack() {
    const value = selected.value;
    if (!missingPack.value) return;
    if (await confirmAction(t('confirmLanguagePack', [missingPack.value]), t('language'))) {
        await execute('repair', value);
    }
}

function onInstall() {
    return execute('install', chosen.value);
}

async function onExecute() {
    const value = command.value;
    if (!info.value.canExecute || !value.trim()) return;
    const message = h('div', [t('commandWarning'), h('pre', { class: 'language-command-preview' }, value)]);
    if (await confirmAction(message, t('manualCommand'))) {
        await execute('command', value);
    }
}

function confirmAction(message: string | ReturnType<typeof h>, title: string) {
    return ElMessageBox.confirm(message, title, {
        type: 'warning',
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
    }).catch(() => false);
}

async function execute(action: 'switch' | 'install' | 'command' | 'repair', value: string) {
    if (busy.value || !value?.trim()) return;
    busy.value = true;
    output.value = '';
    try {
        const result = await applyDeviceLanguage(action === 'repair' ? 'install' : action, value);
        output.value = result.data.output;
        if (action === 'install' || action === 'command') reset();
        if (action === 'command') supported.value = undefined;
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        await refresh(action === 'repair' ? value : undefined);
    } finally {
        busy.value = false;
    }
}
defineExpose({ open });
</script>
<style scoped lang="scss">
.controls,
.heading {
    display: flex;
    width: 100%;
    gap: 8px;
    align-items: center;
    justify-content: space-between;
    .el-select,
    .el-input {
        flex: 1;
        min-width: 0;
    }
    .el-button {
        margin: 0;
    }
}
.heading {
    margin-bottom: 8px;
    color: var(--el-text-color-regular);
}
.installed {
    float: right;
    margin-left: 12px;
    font-size: 12px;
}
:global(.language-command-preview),
pre {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    max-height: 240px;
    overflow: auto;
}
</style>
