<template>
    <DrawerPro
        v-model="open"
        :header="$t('disk.' + operate)"
        :resource="form.device.split('/').pop()"
        @close="handleClose"
        v-loading="loading"
    >
        <div v-if="operate === 'partition' && !dependenciesReady" class="app-warn">
            <div class="flex flex-wrap items-center justify-center gap-2">
                <span>{{ $t('cronjob.library.noSuchApp', ['parted']) }}</span>
                <el-link
                    v-permission
                    v-node-admin
                    type="primary"
                    icon="Position"
                    :disabled="loading"
                    @click="goToScriptLibrary"
                >
                    {{ $t('firewall.quickJump') }}
                </el-link>
            </div>
            <img src="@/assets/images/no_app.svg" alt="" />
        </div>
        <template v-else>
            <el-alert
                v-if="operate == 'partition' || (operate == 'mount' && filesystem == '')"
                :title="$t('disk.partitionAlert')"
                type="warning"
                :closable="false"
            />
            <el-form
                @submit.prevent
                ref="formRef"
                :rules="rules"
                label-position="top"
                :model="form"
                class="mt-2"
                v-loading="loading"
            >
                <el-form-item :label="$t('disk.filesystem')" prop="filesystem">
                    <el-radio-group v-model="form.filesystem" :disabled="operate == 'mount' && filesystem != ''">
                        <el-radio-button label="ext4" value="ext4" />
                        <el-radio-button label="xfs" value="xfs" />
                    </el-radio-group>
                </el-form-item>
                <el-form-item :label="$t('disk.mountPoint')" prop="mountPoint">
                    <el-input v-model="form.mountPoint">
                        <template #prepend>
                            <el-button
                                icon="Folder"
                                v-permission
                                v-node-admin
                                @click="fileRef.acceptParams({ dir: true })"
                            />
                        </template>
                    </el-input>
                </el-form-item>
                <el-form-item :label="$t('disk.autoMount')" prop="autoMount">
                    <el-switch v-permission v-node-admin v-model="form.autoMount" />
                </el-form-item>
                <el-form-item :label="$t('disk.noFail')" prop="noFail" v-if="form.autoMount">
                    <el-switch v-permission v-node-admin v-model="form.noFail" />
                </el-form-item>
            </el-form>
        </template>
        <template #footer>
            <el-button @click="handleClose" :disabled="loading">{{ $t('commons.button.cancel') }}</el-button>
            <el-button
                v-permission
                v-node-admin
                type="primary"
                @click="submit"
                :disabled="loading || (operate === 'partition' && !dependenciesReady)"
            >
                {{ $t('commons.button.confirm') }}
            </el-button>
        </template>
        <FileList ref="fileRef" @choose="loadBuildDir" />
    </DrawerPro>
</template>

<script lang="ts" setup>
import { Host } from '@/api/interface/host';
import { mountDisk, partitionDisk, getPartitionDependencies } from '@/api/modules/host';
import { routerToNameWithQuery } from '@/utils/router';
import { Rules } from '@/global/form-rules';
import i18n from '@/lang';
import { MsgSuccess } from '@/utils/message';

const dependenciesReady = ref(false);
const checkDependencies = async () => {
    if (!open.value || operate.value !== 'partition') return;
    const { data } = await getPartitionDependencies();
    if (open.value && operate.value === 'partition') dependenciesReady.value = data.installed;
};
const goToScriptLibrary = () => {
    handleClose();
    routerToNameWithQuery('Library', { uncached: 'true' });
};
onBeforeUnmount(() => {
    open.value = false;
});

const rules = ref<any>({
    filesystem: [Rules.requiredInput],
    autoMount: [Rules.requiredInput],
    mountPoint: [Rules.requiredInput],
});
const form = reactive({
    device: '',
    filesystem: 'ext4',
    autoMount: true,
    mountPoint: '',
    label: '',
    noFail: true,
});
const open = ref(false);
const loading = ref(false);
const operate = ref('mount');
const fileRef = ref();
const emit = defineEmits(['search']);
const filesystem = ref('');
const formRef = ref();

const loadBuildDir = async (path: string) => {
    form.mountPoint = path;
};

const acceptParams = async (diskInfo: Host.DiskInfo, operateType: string) => {
    dependenciesReady.value = false;
    filesystem.value = '';
    form.filesystem = 'ext4';
    operate.value = operateType;
    form.device = diskInfo.device;
    form.mountPoint = '';
    if (operateType == 'mount' && diskInfo.filesystem) {
        filesystem.value = diskInfo.filesystem;
        form.filesystem = diskInfo.filesystem;
    }
    open.value = true;
    if (operateType === 'partition') {
        loading.value = true;
        try {
            await checkDependencies();
        } finally {
            loading.value = false;
        }
    }
};

const submit = async () => {
    try {
        if (operate.value === 'partition') {
            await checkDependencies();
            if (!dependenciesReady.value) return;
        }
        const isValid = await formRef.value.validate();
        if (!isValid) {
            loading.value = false;
            return;
        }
        loading.value = true;
        if (operate.value == 'mount') {
            await mountDisk(form);
            MsgSuccess(i18n.global.t('disk.mount') + i18n.global.t('commons.status.success'));
            handleClose();
        } else {
            await partitionDisk(form);
            MsgSuccess(i18n.global.t('disk.partition') + i18n.global.t('commons.status.success'));
            handleClose();
        }
    } catch (error) {
        loading.value = false;
        return;
    }
};

const handleClose = () => {
    open.value = false;
    loading.value = false;
    emit('search');
};

defineExpose({
    acceptParams,
});
</script>

<style scoped lang="scss">
.app-warn :deep(.el-link__inner) {
    color: inherit;
}
.app-warn img {
    max-width: 100%;
    object-fit: contain;
}
</style>
