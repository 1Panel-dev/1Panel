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
        <el-alert
            v-if="info.packQueryFailed"
            class="common-prompt"
            :title="t('packQueryFailed')"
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
                <span v-if="selected !== info.current" class="help-block">
                    {{ t('currentLanguage', [languageLabel(info.current)]) }}
                </span>
                <el-button v-if="missingPack" type="primary" link @click="installPack">
                    {{ t('installLanguagePack', [missingPack]) }}
                </el-button>
            </el-form-item>
            <el-button v-if="!adding" link type="primary" icon="Plus" @click="addLanguage">
                {{ t('addLanguage') }}
            </el-button>
            <template v-else>
                <el-divider />
                <div class="heading">
                    {{ t('newLanguage') }}
                    <el-button link type="primary" @click="reset">
                        {{ $t('commons.button.cancel') }}
                    </el-button>
                </div>
                <div class="controls">
                    <el-select v-model="chosen" filterable clearable :placeholder="t('chooseLanguage')">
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
                    <el-button type="primary" :disabled="!chosen" @click="onInstall">
                        {{ $t('commons.button.confirm') }}
                    </el-button>
                </div>
                <span class="help-block">{{ t('terminalHint') }}</span>
                <span v-if="supported && !hasAvailableLanguage" class="help-block">
                    {{ t('noLanguages') }}
                </span>
            </template>
        </el-form>
        <template #footer>
            <el-button :disabled="busy" @click="visible = false">{{ $t('commons.button.close') }}</el-button>
        </template>
    </DrawerPro>
</template>
<script lang="ts" setup>
import { computed, ref } from 'vue';
import { ElMessageBox } from 'element-plus';
import { getDeviceLanguage, getDeviceLanguageOptions, applyDeviceLanguage } from '@/api/modules/toolbox';
import type { Toolbox } from '@/api/interface/toolbox';
import { MsgSuccess } from '@/utils/message';
import i18n from '@/lang';
import { languageLabel } from './label';

const emit = defineEmits(['change']);
const t = (key: string, values: string[] = []) => i18n.global.t('toolbox.device.' + key, values);
const visible = ref(false);
const busy = ref(false);
const info = ref<Toolbox.DeviceLanguage>({ current: '', installed: [] });
const supported = ref<string[]>();
const legacyCurrent = computed(() => !!info.value.current && !info.value.current.includes('.UTF-8'));
const selected = ref('');
const missingPack = computed(() => info.value.missingPacks?.[selected.value]);
const conflicts = computed(() => info.value.conflicts?.[selected.value] ?? {});
const changed = computed(
    () =>
        info.value.installed.includes(selected.value) &&
        (selected.value !== info.value.current || Object.keys(conflicts.value).length > 0),
);
const adding = ref(false);
const chosen = ref('');
const options = computed(() => {
    const installed = new Set(info.value.installed);
    const codes = new Set([...(supported.value ?? []), ...installed]);
    return Array.from(codes, (code) => ({ code, label: languageLabel(code), installed: installed.has(code) }));
});

const hasAvailableLanguage = computed(() => options.value.some((item) => !item.installed));

async function addLanguage() {
    adding.value = true;
    if (supported.value) return;
    busy.value = true;
    try {
        supported.value = (await getDeviceLanguageOptions()).data;
    } catch {
        reset();
    } finally {
        busy.value = false;
    }
}

function reset() {
    chosen.value = '';
    adding.value = false;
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
    const confirmed = conflicts.value;
    const items = Object.entries(confirmed).map(([key, entry]) => key + '=' + entry);
    let message = t('switchConfirm', [languageLabel(value)]);
    if (items.length) message += ' ' + t('removeOverrides', [items.join(', ')]);
    if (await confirmAction(message)) await execute('switch', value, confirmed);
}

async function installPack() {
    const value = selected.value;
    if (!missingPack.value) return;
    if (await confirmAction(t('confirmLanguagePack', [missingPack.value]))) {
        await execute('install', value);
    }
}

async function onInstall() {
    await execute('install', chosen.value);
}

function confirmAction(message: string) {
    return ElMessageBox.confirm(message, t('language'), {
        type: 'warning',
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
    }).catch(() => false);
}

async function execute(action: 'switch' | 'install', value: string, confirmed?: Record<string, string>) {
    if (busy.value || !value?.trim()) return;
    busy.value = true;
    try {
        await applyDeviceLanguage(action, value, confirmed);
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    } catch {
        // The API reports the error. A package or locale may still have been installed.
    }
    try {
        await refresh(action === 'install' ? value : undefined);
        if (chosen.value && info.value.installed.includes(chosen.value)) reset();
    } catch {
        visible.value = false;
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
    .el-select {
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
</style>
