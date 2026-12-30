<template>
    <DrawerPro v-model="visible" :header="$t('setting.passkeyTrustedProxies')" size="small">
        <el-form ref="formRef" label-position="top" @submit.prevent :model="form" v-loading="loading">
            <el-form-item :label="$t('setting.passkeyTrustedProxies')" prop="value" :rules="rules">
                <el-input
                    type="textarea"
                    :placeholder="$t('setting.apiTrustedProxiesEgs')"
                    :rows="5"
                    v-model="form.value"
                />
                <span class="input-help">{{ $t('setting.panelProxiesWarning') }}</span>
            </el-form-item>
        </el-form>
        <template #footer>
            <el-button @click="visible = false">{{ $t('commons.button.cancel') }}</el-button>
            <el-button :disabled="loading" type="primary" @click="onSave">{{ $t('commons.button.confirm') }}</el-button>
        </template>
    </DrawerPro>
</template>
<script lang="ts" setup>
import { nextTick, reactive, ref } from 'vue';
import type { FormInstance, FormItemRule } from 'element-plus';
import { updateSetting } from '@/api/modules/setting';
import i18n from '@/lang';
import { MsgSuccess } from '@/utils/message';
import { checkIpV4V6 } from '@/utils/validate';

const emit = defineEmits<{ (e: 'search'): void }>();
const visible = ref(false);
const loading = ref(false);
const formRef = ref<FormInstance>();
const form = reactive({ value: '' });

const validProxy = (item: string) => {
    const [ip, prefix, extra] = item.split('/');
    if (extra !== undefined || ip.includes('%') || checkIpV4V6(ip)) return false;
    const ipv6 = ip.includes(':');
    const address = ipv6 ? new URL(`http://[${ip}]/`).hostname : ip;
    if (prefix === undefined) return !['0.0.0.0', '[::]', '[::ffff:0:0]'].includes(address);
    if (!/^\d+$/.test(prefix) || Number(prefix) < 1 || Number(prefix) > (ipv6 ? 128 : 32)) return false;
    return !(Number(prefix) === 96 && address.startsWith('[::ffff:') && address.split(':').length === 5);
};
const rules: FormItemRule[] = [
    {
        trigger: 'blur',
        validator: (_, value: string, callback) => {
            const entries = value
                .split(/[,\n]/)
                .map((entry) => entry.trim())
                .filter(Boolean);
            if (!entries.every(validProxy)) return callback(new Error(i18n.global.t('firewall.addressFormatError')));
            callback();
        },
    },
];
const acceptParams = (value: string) => {
    form.value = value;
    visible.value = true;
    nextTick(() => formRef.value?.clearValidate());
};
const onSave = async () => {
    if (loading.value || !(await formRef.value?.validate().catch(() => false))) return;
    loading.value = true;
    try {
        await updateSetting({ key: 'AllowIPTrustedProxies', value: form.value.trim() });
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        emit('search');
        visible.value = false;
    } finally {
        loading.value = false;
    }
};
defineExpose({ acceptParams });
</script>
