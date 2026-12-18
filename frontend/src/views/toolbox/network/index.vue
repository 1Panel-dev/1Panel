<template>
    <div>
        <LayoutContent :title="$t('networkCheck.title')" :divider="true">
            <template #main>
                <el-row class="network-form-row">
                    <el-col :span="1"><br /></el-col>
                    <el-col :xs="24" :sm="20" :md="20" :lg="10" :xl="10">
                        <el-form :label-position="isMobile ? 'top' : 'left'" label-width="130px">
                            <el-form-item v-for="tool in forms" :key="tool.type" :label="labels[tool.type]">
                                <el-input :model-value="tool.target" readonly :placeholder="$t('networkCheck.target')">
                                    <template #append>
                                        <el-button v-permission v-node-admin icon="Search" @click="open(tool.type)">
                                            {{ $t('networkCheck.run') }}
                                        </el-button>
                                    </template>
                                </el-input>
                            </el-form-item>
                        </el-form>
                    </el-col>
                </el-row>
                <template v-if="recent.length">
                    <div class="flex items-center gap-3 mb-2">
                        <strong>{{ $t('networkCheck.recent') }}</strong>
                        <el-button link type="primary" @click="recent = []">{{ $t('networkCheck.clear') }}</el-button>
                    </div>
                    <div v-for="entry in recent" :key="entry.id" class="history-row">
                        <span>{{ entry.time }}</span>
                        <strong>{{ labels[entry.params.type] }}</strong>
                        <el-button link type="primary" class="history-target" @click="restore(entry.params)">
                            {{ entry.params.target }}
                            {{ entry.params.type === 'tcp' ? ' · ' + entry.params.port : '' }}
                            {{
                                entry.params.type === 'dns'
                                    ? ' · ' + entry.params.recordType + ' ' + entry.params.dnsServer
                                    : ''
                            }}
                        </el-button>
                        <span>{{ entry.code || $t('networkCheck.' + entry.status) }} · {{ entry.duration }} ms</span>
                    </div>
                </template>
            </template>
        </LayoutContent>
        <DrawerPro v-model="drawerVisible" :header="labels[active]" size="large">
            <el-form :model="form" label-position="top" @submit.prevent="run">
                <el-form-item :label="$t('networkCheck.target')" :error="targetError">
                    <el-input
                        v-model="form.target"
                        :maxlength="2048"
                        :disabled="loading"
                        :placeholder="form.type === 'http' ? 'https://example.com' : 'example.com'"
                    />
                </el-form-item>
                <el-form-item v-if="form.type === 'ping'" :label="$t('networkCheck.count')">
                    <el-input-number v-model="form.count" :precision="0" :min="1" :max="20" :disabled="loading" />
                </el-form-item>
                <el-form-item v-if="form.type === 'dns'" :label="$t('networkCheck.record')">
                    <el-select v-model="form.recordType" :disabled="loading">
                        <el-option v-for="record in records" :key="record" :label="record" :value="record" />
                    </el-select>
                </el-form-item>
                <el-form-item v-if="form.type === 'dns'" :label="$t('networkCheck.server')" :error="serverError">
                    <el-input
                        v-model="form.dnsServer"
                        :disabled="loading"
                        :placeholder="$t('commons.table.default')"
                        clearable
                        maxlength="45"
                    />
                </el-form-item>
                <el-form-item v-if="form.type === 'tcp'" :label="$t('commons.table.port')">
                    <el-input-number v-model="form.port" :min="1" :max="65535" :precision="0" :disabled="loading" />
                </el-form-item>
                <el-form-item v-if="form.type === 'http'" :label="$t('networkCheck.redirect')">
                    <el-switch v-model="form.followRedirects" :disabled="loading" />
                </el-form-item>
                <el-form-item>
                    <el-button
                        v-permission
                        v-node-admin
                        native-type="submit"
                        type="primary"
                        :loading="loading"
                        :disabled="!canRun"
                    >
                        {{ $t('networkCheck.run') }}
                    </el-button>
                    <el-button v-if="loading" native-type="button" @click="reset">
                        {{ $t('commons.button.cancel') }}
                    </el-button>
                    <span class="input-help">{{ $t('networkCheck.hint') }}</span>
                </el-form-item>
                <el-form-item :label="$t('networkCheck.result')">
                    <div class="network-result" aria-live="polite">
                        <p v-if="result" class="mb-2">
                            {{ result.node }} · {{ result.target }} · {{ result.duration }} ms ·
                            <el-tag :type="resultTag">
                                {{
                                    result.statusCode
                                        ? result.protocol + ' ' + result.statusCode
                                        : $t('networkCheck.' + result.status)
                                }}
                            </el-tag>
                            <el-button v-if="copyable" type="primary" link @click="copyText(copyable)">
                                {{ $t('commons.button.copy') }}
                            </el-button>
                        </p>
                        <div v-for="(hop, index) in result?.hops" :key="index" class="hop">
                            <strong>{{ hop.host }} {{ hop.statusCode || '' }}</strong>
                            <span>DNS {{ hop.dns }} ms</span>
                            <span>TCP {{ hop.tcp }} ms</span>
                            <span>TLS {{ hop.tls }} ms</span>
                            <span>TTFB {{ hop.ttfb }} ms</span>
                        </div>
                        <el-input
                            ref="outputBox"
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
import { computed, ref, shallowRef, watch, nextTick, onDeactivated, onBeforeUnmount } from 'vue';
import { checkNetwork } from '@/api/modules/toolbox';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { getErrorMessage } from '@/utils/misc';
import { copyText } from '@/utils/clipboard';
import { validNetworkTarget, validResolver, historyParams, copyableOutput } from './validation';
const { currentNode, isMobile, isAdminOrNodeAdmin } = useGlobalStore();
type Tool = Toolbox.NetworkTool;
const labels: Record<Tool, string> = { ping: 'Ping', traceroute: 'Traceroute', tcp: 'TCP', dns: 'DNS', http: 'HTTP' };
const records = ['A', 'AAAA', 'CNAME', 'MX', 'NS', 'TXT', 'PTR', 'SRV', 'CAA'];
const initialForms = (): Record<Tool, Toolbox.NetworkCheck> => ({
    ping: { type: 'ping', target: '', count: 4 },
    traceroute: { type: 'traceroute', target: '' },
    tcp: { type: 'tcp', target: '', port: 443 },
    dns: { type: 'dns', target: '', recordType: 'A', dnsServer: '' },
    http: { type: 'http', target: '', followRedirects: false },
});
const forms = ref(initialForms());
const active = ref<Tool>('ping');
const form = computed(() => forms.value[active.value]);
const drawerVisible = ref(false);
const controller = shallowRef<AbortController>();
const loading = computed(() => !!controller.value);
const result = ref<Toolbox.NetworkResult & { node: string; target: string }>();
const recent = ref<
    { id: number; params: Toolbox.NetworkCheck; time: string; status: string; code?: number; duration: number }[]
>([]);
const live = ref('');
const outputBox = ref<{ textarea?: HTMLTextAreaElement }>();
const serverError = computed(() => {
    const server = form.value.type === 'dns' ? form.value.dnsServer.trim() : '';
    return server && !validResolver(server) ? i18n.global.t('commons.rule.formatErr') : '';
});
const targetError = computed(() => {
    const value = form.value.target.trim();
    if (form.value.type === 'dns' && form.value.recordType === 'PTR' && validResolver(value)) return '';
    return value && !validNetworkTarget(form.value.type, value) ? i18n.global.t('commons.rule.formatErr') : '';
});
const canRun = computed(() => {
    const current = form.value;
    if (!isAdminOrNodeAdmin.value || !current.target.trim() || targetError.value || serverError.value) return false;
    if (current.type === 'tcp') return Number.isInteger(current.port) && current.port >= 1 && current.port <= 65535;
    if (current.type === 'ping') return Number.isInteger(current.count) && current.count >= 1 && current.count <= 20;
    return true;
});
const resultTag = computed(() => {
    const code = result.value?.statusCode || 0;
    if (result.value?.status !== 'completed' || code >= 400) return 'danger';
    return code >= 300 ? 'warning' : 'success';
});
const output = computed(() =>
    result.value ? [result.value.output, result.value.error].filter(Boolean).join('\n\n') : live.value,
);
const copyable = computed(() => (result.value ? copyableOutput(form.value.type, output.value) : ''));
let historyID = 0;
const reset = () => {
    live.value = '';
    controller.value?.abort();
    controller.value = undefined;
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
    active.value = type;
    drawerVisible.value = true;
};
const restore = (params: Toolbox.NetworkCheck) => {
    open(params.type);
    forms.value[params.type] = { ...params };
};
watch(
    form,
    () => {
        result.value = undefined;
    },
    { deep: true, flush: 'sync' },
);
watch([currentNode, isAdminOrNodeAdmin], () => {
    close();
    recent.value = [];
    forms.value = initialForms();
});
onDeactivated(close);
onBeforeUnmount(close);
const run = async () => {
    if (loading.value || !canRun.value) return;
    const request = new AbortController();
    controller.value = request;
    const node = currentNode.value;
    form.value.target = form.value.target.trim();
    const params = { ...form.value };
    if (params.type === 'dns') params.dnsServer = params.dnsServer.trim();
    result.value = undefined;
    const started = performance.now();
    let data: Toolbox.NetworkResult;
    try {
        const response = await checkNetwork(params, request.signal, (chunk) => {
            if (controller.value !== request) return;
            live.value += chunk;
            nextTick(() => {
                const box = outputBox.value?.textarea;
                if (box) box.scrollTop = box.scrollHeight;
            });
        });
        if (!response?.data) throw new Error(i18n.global.t('commons.res.commonError'));
        data = response.data;
    } catch (error: unknown) {
        if (request.signal.aborted || axios.isCancel(error)) return;
        const message = axios.isAxiosError(error) ? error.response?.data?.message : undefined;
        data = {
            duration: Math.round(performance.now() - started),
            status: 'failed',
            output: live.value,
            error: message || getErrorMessage(error) || i18n.global.t('commons.res.commonError'),
        };
    } finally {
        if (controller.value === request) {
            controller.value = undefined;
            live.value = '';
        }
    }
    if (request.signal.aborted) return;
    const target = params.type === 'tcp' ? params.target + ' · ' + params.port : params.target;
    result.value = { ...data, node, target };
    recent.value.unshift({
        id: ++historyID,
        params: historyParams(params),
        status: data.status,
        code: data.statusCode,
        duration: data.duration,
        time: new Date().toLocaleTimeString(),
    });
    if (recent.value.length > 10) recent.value.pop();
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
.network-result :deep(textarea) {
    font-family: monospace;
}
.network-result p {
    overflow-wrap: anywhere;
}
.history-row,
.hop {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 12px;
    padding: 8px 0;
    border-bottom: 1px solid var(--el-border-color-lighter);
    font-size: var(--el-font-size-small);
    overflow-wrap: anywhere;
}
.history-target {
    white-space: normal;
    max-width: 100%;
    height: auto;
}
.hop {
    margin-bottom: 8px;
}
</style>
