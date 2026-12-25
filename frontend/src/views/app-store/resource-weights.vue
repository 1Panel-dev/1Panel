<template>
    <el-form-item :label="$t('app.cpuShares')" prop="cpuShares" :rules="weightRule(2, 262144)">
        <el-input v-model.trim="cpuShares" clearable class="!w-2/5" />
        <span class="input-help">{{ $t('app.weightHelper', [2, 262144]) }}</span>
    </el-form-item>
    <el-form-item :label="$t('app.blkioWeight')" prop="blkioWeight" :rules="weightRule(10, 1000)">
        <el-input v-model.trim="blkioWeight" clearable class="!w-2/5" />
        <span class="input-help">{{ $t('app.weightHelper', [10, 1000]) }}</span>
    </el-form-item>
</template>

<script setup lang="ts">
import i18n from '@/lang';

const cpuShares = defineModel<string>('cpuShares');
const blkioWeight = defineModel<string>('blkioWeight');

const weightRule = (min: number, max: number) => ({
    trigger: 'blur',
    validator: (_rule: unknown, value: string, callback: (error?: Error) => void) => {
        if (!value || value === '0' || (/^\d+$/.test(value) && Number(value) >= min && Number(value) <= max)) {
            return callback();
        }
        callback(new Error(i18n.global.t('commons.rule.numberRange', [min, max])));
    },
});
</script>
