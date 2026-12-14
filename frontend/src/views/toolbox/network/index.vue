<template>
    <div>
        <LayoutContent :title="$t('networkCheck.title')" :divider="true">
            <template #main>
                <el-row class="network-form-row">
                    <el-col :span="1"><br /></el-col>
                    <el-col :xs="24" :sm="20" :md="20" :lg="10" :xl="10">
                        <el-form :label-position="isMobile ? 'top' : 'left'" label-width="130px">
                            <el-form-item v-for="tool in tools" :key="tool.type" :label="tool.label">
                                <el-input
                                    :model-value="targets[tool.type]"
                                    disabled
                                    :placeholder="$t('networkCheck.target')"
                                >
                                    <template #append>
                                        <el-button icon="Setting" @click="open(tool.type)">
                                            {{ $t('commons.button.set') }}
                                        </el-button>
                                    </template>
                                </el-input>
                            </el-form-item>
                        </el-form>
                    </el-col>
                </el-row>
            </template>
        </LayoutContent>
        <DrawerPro v-model="drawerVisible" :header="activeLabel" size="large">
            <el-form :model="form" label-position="top" @submit.prevent="run">
                <el-form-item :label="$t('networkCheck.target')">
                    <el-input
                        v-model="targets[form.type]"
                        :maxlength="2048"
                        :disabled="loading"
                        :placeholder="form.type === 'http' ? 'https://example.com' : 'example.com'"
                    />
                </el-form-item>
                <el-form-item v-if="form.type === 'ping'" :label="$t('networkCheck.count')">
                    <el-input-number v-model="form.count" :min="1" :max="20" :disabled="loading" />
                </el-form-item>
                <el-form-item v-if="form.type === 'dns'" :label="$t('networkCheck.record')">
                    <el-select v-model="form.recordType" :disabled="loading">
                        <el-option v-for="record in records" :key="record" :label="record" :value="record" />
                    </el-select>
                </el-form-item>
                <el-form-item>
                    <el-button
                        native-type="submit"
                        type="primary"
                        :loading="loading"
                        :disabled="!targets[form.type].trim()"
                    >
                        {{ $t('networkCheck.run') }}
                    </el-button>
                    <span class="input-help">{{ $t('networkCheck.hint') }}</span>
                </el-form-item>
                <el-form-item :label="$t('networkCheck.result')">
                    <div class="network-result" aria-live="polite">
                        <p v-if="result" class="mb-2">
                            {{ result.node }} · {{ result.target }} · {{ result.duration }} ms ·
                            {{ $t('networkCheck.' + result.status) }}
                        </p>
                        <el-input
                            :model-value="output"
                            type="textarea"
                            :rows="16"
                            readonly
                            :placeholder="$t('networkCheck.empty')"
                        />
                    </div>
                </el-form-item>
            </el-form>
        </DrawerPro>
    </div>
</template>
<script setup lang="ts">
import axios from 'axios';
import i18n from '@/lang';
import { Toolbox } from '@/api/interface/toolbox';
import { computed, reactive, ref, watch, onDeactivated, onBeforeUnmount } from 'vue';
import { checkNetwork } from '@/api/modules/toolbox';
import { useGlobalStore } from '@/composables/useGlobalStore';
const { currentNode, isMobile } = useGlobalStore();
type Tool = Toolbox.NetworkTool;
const tools: { type: Tool; label: string }[] = [
    { type: 'ping', label: 'Ping' },
    { type: 'traceroute', label: 'Traceroute' },
    { type: 'dns', label: 'DNS' },
    { type: 'http', label: 'HTTP' },
];
const targets = reactive<Record<Tool, string>>({ ping: '', traceroute: '', dns: '', http: '' });
const records = ['A', 'CNAME', 'MX', 'NS', 'TXT'];
const form = reactive({ type: 'ping' as Tool, count: 4, recordType: 'A' });
const drawerVisible = ref(false);
const activeLabel = computed(() => tools.find((tool) => tool.type === form.type)?.label || '');
const loading = ref(false);
const result = ref<Toolbox.NetworkResult & { node: string; target: string }>();
const output = computed(() =>
    result.value ? [result.value.output, result.value.error].filter(Boolean).join('\n\n') : '',
);
let generation = 0;
let controller: AbortController | undefined;
const reset = () => {
    generation++;
    controller?.abort();
    controller = undefined;
    loading.value = false;
    result.value = undefined;
};
watch(
    drawerVisible,
    (visible) => {
        if (!visible) reset();
    },
    { flush: 'sync' },
);
const close = () => {
    drawerVisible.value = false;
};
const open = (type: Tool) => {
    reset();
    form.type = type;
    drawerVisible.value = true;
};
watch(currentNode, () => {
    close();
    for (const tool of tools) targets[tool.type] = '';
});
onDeactivated(close);
onBeforeUnmount(close);
const run = async () => {
    if (loading.value || !targets[form.type].trim()) return;
    const id = ++generation;
    const node = currentNode.value;
    const params = { ...form, target: targets[form.type].trim() };
    targets[form.type] = params.target;
    loading.value = true;
    result.value = undefined;
    controller = new AbortController();
    const started = performance.now();
    try {
        const response = await checkNetwork(params, controller.signal);
        if (id === generation) result.value = { ...response.data, node, target: params.target };
    } catch (error: unknown) {
        if (id !== generation || axios.isCancel(error)) return;
        let message = i18n.global.t('commons.res.commonError');
        if (axios.isAxiosError(error)) message = error.response?.data?.message || error.message;
        else if (error && typeof error === 'object' && 'message' in error && typeof error.message === 'string')
            message = error.message;
        result.value = {
            node,
            target: params.target,
            duration: Math.round(performance.now() - started),
            status: 'failed',
            output: '',
            error: message,
        };
    } finally {
        if (id === generation) {
            loading.value = false;
            controller = undefined;
        }
    }
};
</script>
<style scoped>
.network-form-row {
    margin-top: 20px;
}
.network-result {
    width: 100%;
    min-width: 0;
}
</style>
