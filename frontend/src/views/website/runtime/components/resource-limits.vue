<template>
    <el-form-item :label="$t('container.cpuQuota')" prop="cpuQuota" :rules="cpuRule">
        <el-input type="number" v-model.number="form.cpuQuota" min="0" step="0.01" :placeholder="$t('app.cpuCore')">
            <template #append>{{ $t('commons.units.core') }}</template>
        </el-input>
        <span v-if="cpu" class="input-help">
            {{ $t('container.limitHelper', [cpu + ' ' + $t('commons.units.core')]) }}
        </span>
    </el-form-item>
    <el-form-item :label="$t('container.memoryLimit')" prop="memoryLimit" :rules="memoryRule">
        <el-input type="number" v-model.number="form.memoryLimit" min="0" step="0.01">
            <template #append>
                <el-select
                    v-model="form.memoryUnit"
                    style="width: 82px"
                    @change="parent?.validateField('memoryLimit').catch(() => {})"
                >
                    <el-option label="MB" value="M" />
                    <el-option label="GB" value="G" />
                </el-select>
            </template>
        </el-input>
        <span v-if="memory" class="input-help">
            {{ $t('container.limitHelper', [maximum + ' ' + form.memoryUnit + 'B']) }}
        </span>
    </el-form-item>
</template>
<script lang="ts">
import type { Runtime } from '@/api/interface/runtime';
export function runtimeLimits(
    data?: Runtime.RuntimeResourceLimits & { resource?: string; id?: number },
): Runtime.RuntimeResourceLimits {
    if (data?.resource === 'local') return { cpuQuota: undefined, memoryLimit: undefined, memoryUnit: undefined };
    const preserveMissing =
        data !== undefined && ('id' in data || 'cpuQuota' in data || 'memoryLimit' in data || 'memoryUnit' in data);
    return {
        cpuQuota: preserveMissing ? data.cpuQuota : (data?.cpuQuota ?? 0),
        memoryLimit: preserveMissing ? data.memoryLimit : (data?.memoryLimit ?? 0),
        memoryUnit: data?.memoryUnit === 'G' ? 'G' : 'M',
    };
}
</script>
<script setup lang="ts">
import { ref, computed, onMounted, inject } from 'vue';
import { formContextKey, type FormItemRule } from 'element-plus';
import { loadResourceLimit } from '@/api/modules/container';
import i18n from '@/lang';
const props = defineProps<{ limits: Runtime.RuntimeResourceLimits }>();
const form = computed(() => props.limits);
const parent = inject(formContextKey);
const cpu = ref(0),
    memory = ref(0);
const scale = computed(() => (form.value.memoryUnit === 'G' ? 1024 : 1));
const maximum = computed(() => Math.floor((memory.value / 1048576 / scale.value) * 100) / 100);
const rule = (isMemory: boolean): FormItemRule => ({
    trigger: 'blur',
    validator: (_, v, done) => {
        if (v === undefined) return done();
        const max = isMemory ? maximum.value : cpu.value;
        const min = isMemory ? Math.ceil(600 / scale.value) / 100 : 0.01;
        if (!Number.isFinite(v) || Math.round(v * 100) / 100 !== v) {
            return done(new Error(i18n.global.t('commons.rule.formatErr')));
        }
        if (v !== 0 && (v < min || (max && v > max))) {
            return done(new Error(i18n.global.t('commons.rule.numberRange', [min, max || '∞'])));
        }
        done();
    },
});
const cpuRule = rule(false);
const memoryRule = rule(true);

onMounted(async () => {
    try {
        const { data } = await loadResourceLimit();
        cpu.value = data.cpu;
        memory.value = data.memory;
    } catch {
        return;
    }
});
</script>
