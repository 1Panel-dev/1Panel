<template>
    <DialogPro v-model="submitVisible" :title="header" size="mini" @close="onCancel">
        <div>
            <span v-if="operationInfo" class="operation-info">{{ operationInfo }}</span>
            <slot />
            <div :style="{ 'margin-top': operationInfo ? '10px' : '0px' }">
                <span style="font-size: 12px">{{ $t('commons.msg.operateConfirm') }}</span>
                <span style="font-size: 12px; color: red; font-weight: 500">'{{ submitInputInfo }}'</span>
            </div>
            <el-input style="margin-top: 10px" v-model="submitInput">
                <template #append>
                    <AutoFillButton v-model="submitInput" :confirmation-text="submitInputInfo" :disabled="false" />
                </template>
            </el-input>
        </div>
        <template #footer>
            <el-button @click="onCancel">
                {{ $t('commons.button.cancel') }}
            </el-button>
            <el-button type="primary" :disabled="submitInput !== submitInputInfo" @click="onConfirm">
                {{ $t('commons.button.confirm') }}
            </el-button>
        </template>
    </DialogPro>
</template>

<script lang="ts" setup>
import AutoFillButton from '@/components/auto-fill-button/index.vue';
import { ref } from 'vue';

const header = ref();
const operationInfo = ref();
const submitInputInfo = ref();
const submitVisible = ref(false);

const submitInput = ref();

interface DialogProps {
    header: string;
    operationInfo: string;
    submitInputInfo: string;
}

const acceptParams = (props: DialogProps): void => {
    submitVisible.value = true;
    header.value = props.header;
    operationInfo.value = props.operationInfo;
    submitInputInfo.value = props.submitInputInfo;
    submitInput.value = '';
};
const emit = defineEmits(['confirm', 'cancel']);

const onConfirm = async () => {
    emit('confirm');
    submitVisible.value = false;
};

const onCancel = async () => {
    emit('cancel');
    submitVisible.value = false;
};

defineExpose({
    acceptParams,
});
</script>

<style scoped>
.operation-info {
    white-space: pre-line;
    font-size: 12px;
    line-height: 20px;
}
</style>
