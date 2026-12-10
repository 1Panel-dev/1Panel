<template>
    <el-popover v-if="showMessage" placement="bottom" :width="400" trigger="hover" :content="message">
        <template #reference>
            <Status :key="row.status" :status="row.status" />
        </template>
    </el-popover>

    <el-button v-else-if="showTaskLog" link @click="$emit('open-log')">
        <Status :key="row.status" :status="row.status" />
    </el-button>

    <div v-else>
        <Status :key="row.status" :status="row.status" />
    </div>
</template>

<script setup>
import { computed } from 'vue';
import i18n from '@/lang';
import Status from '@/components/status/index.vue';
import { isRuntimeCreating } from '@/utils/runtime';

const props = defineProps({
    row: {
        type: Object,
        required: true,
    },
});

defineEmits(['open-log']);

const showTaskLog = computed(() => isRuntimeCreating(props.row.status));

const message = computed(() => props.row.message?.trim() || i18n.global.t('runtime.statusMessageUnavailable'));

const showMessage = computed(() => {
    return props.row.status === 'Error' || props.row.status === 'SystemRestart';
});
</script>
