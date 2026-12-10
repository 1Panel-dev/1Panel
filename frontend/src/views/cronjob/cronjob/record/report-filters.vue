<template>
    <div class="flex max-w-full flex-wrap items-center gap-3">
        <el-date-picker
            v-model="timeRange"
            class="mr-2.5 report-time-range"
            type="datetimerange"
            range-separator="-"
            :start-placeholder="$t('commons.search.timeStart')"
            :end-placeholder="$t('commons.search.timeEnd')"
            :shortcuts="shortcuts"
            @change="emit('change')"
        />
        <el-select v-model="status" class="p-w-200" :aria-label="$t('commons.table.status')" @change="emit('change')">
            <template #prefix>{{ $t('commons.table.status') }}</template>
            <el-option :label="$t('commons.table.all')" value="" />
            <el-option :label="$t('commons.status.success')" value="Success" />
            <el-option :label="$t('commons.status.waiting')" value="Waiting" />
            <el-option :label="$t('commons.status.unexecuted')" value="Unexecuted" />
            <el-option :label="$t('commons.status.failed')" value="Failed" />
            <el-option
                v-for="option in additionalStatuses"
                :key="option.value"
                :label="option.label"
                :value="option.value"
            />
        </el-select>
        <TableRefresh :disabled="refreshDisabled" @search="emit('refresh')" />
    </div>
</template>

<script setup lang="ts">
import { shortcuts } from '@/utils/shortcuts';

defineProps<{
    additionalStatuses?: { label: string; value: string }[];
    refreshDisabled?: boolean;
}>();

const timeRange = defineModel<[Date, Date] | null>('timeRange', { required: true });
const status = defineModel<string>('status', { required: true });
const emit = defineEmits<{ change: []; refresh: [] }>();
</script>

<style scoped>
@media only screen and (max-width: 767px) {
    .report-time-range.el-date-editor {
        width: 100%;
        max-width: 100%;
        margin-right: 0;
    }
}
</style>
