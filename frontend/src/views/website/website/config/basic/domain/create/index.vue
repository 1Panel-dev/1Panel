<template>
    <DrawerPro v-model="open" :header="$t('website.addDomain')" @close="handleClose">
        <el-form ref="domainForm" label-position="top" :model="create">
            <DomainCreate v-model:form="create" @gengerate="domainForm.clearValidate()"></DomainCreate>
        </el-form>
        <template #footer>
            <span class="dialog-footer">
                <el-button @click="handleClose" :disabled="loading">{{ $t('commons.button.cancel') }}</el-button>
                <el-button v-permission type="primary" @click="submit(domainForm)" :disabled="loading">
                    {{ $t('commons.button.confirm') }}
                </el-button>
            </span>
        </template>
    </DrawerPro>
</template>

<script lang="ts" setup>
import { createDomain } from '@/api/modules/website';
import i18n from '@/lang';
import { FormInstance } from 'element-plus';
import { ref } from 'vue';
import { MsgSuccess } from '@/utils/message';
import DomainCreate from '@/views/website/website/domain-create/index.vue';

const domainForm = ref<FormInstance>();

const initDomain = () => ({
    domain: '',
    port: 80,
    ssl: false,
});

const open = ref(false);
const loading = ref(false);
const create = ref({
    websiteID: 0,
    domains: [initDomain()],
});

const em = defineEmits(['close']);
const handleClose = () => {
    domainForm.value?.resetFields();
    open.value = false;
    em('close', false);
};

const acceptParams = async (websiteId: number) => {
    create.value.websiteID = Number(websiteId);
    create.value.domains = [initDomain()];
    open.value = true;
};

const submit = async (formEl: FormInstance | undefined) => {
    if (!formEl || loading.value) return;
    loading.value = true;
    try {
        if (!(await formEl.validate())) return;
        const domains = create.value.domains.map(({ domain, port, ssl }) => ({ domain, port, ssl }));
        await createDomain({ websiteID: create.value.websiteID, domains });
    } catch {
        // Form validation and the HTTP interceptor already display errors.
        return;
    } finally {
        loading.value = false;
    }
    MsgSuccess(i18n.global.t('commons.msg.createSuccess'));
    handleClose();
};

defineExpose({
    acceptParams,
});
</script>
