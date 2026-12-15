<template>
    <DrawerPro
        v-model="visible"
        :header="'Docker Engine · ' + $t('commons.button.log')"
        :resource="service"
        :size="isMobile ? '100%' : '70%'"
        @close="close"
    >
        <template #content>
            <div class="flex flex-wrap items-center gap-3 mb-3">
                <el-select v-model="limit" class="p-w-150" @change="refresh">
                    <template #prefix>{{ $t('container.lines') }}</template>
                    <el-option v-for="size in [50, 100, 200, 500]" :key="size" :value="size" :label="String(size)" />
                </el-select>
                <el-input
                    v-model="keyword"
                    class="p-w-200"
                    clearable
                    :placeholder="$t('logs.filter')"
                    prefix-icon="Search"
                />
                <el-select
                    v-model="levels"
                    class="p-w-200"
                    multiple
                    clearable
                    collapse-tags
                    collapse-tags-tooltip
                    :placeholder="$t('commons.table.all')"
                >
                    <template #prefix>{{ $t('container.daemonLogLevel') }}</template>
                    <el-option v-for="level in logLevels" :key="level" :value="level" :label="level.toUpperCase()" />
                </el-select>
                <el-checkbox v-model="follow" @change="toggleFollow">{{ $t('commons.button.watch') }}</el-checkbox>
                <el-button :loading="loading" @click="refresh" icon="Refresh">
                    {{ $t('commons.button.refresh') }}
                </el-button>
                <el-button :disabled="!filtered.length" @click="download" icon="Download">
                    {{ $t('commons.button.download') }}
                </el-button>
            </div>
            <div class="flex items-center gap-2 mb-2 text-xs text-gray-500">
                <span>{{ $t('container.lastDay') }}</span>
                <span>{{ filtered.length }} / {{ rows.length }}</span>
                <span v-if="source">{{ source }}</span>
                <span v-if="follow">· 3s</span>
            </div>
            <el-alert
                v-if="failed"
                type="error"
                :closable="false"
                :title="$t('commons.button.refresh') + ' · ' + $t('commons.status.failed')"
            />
            <div class="daemon-output" v-loading="loading && !rows.length">
                <div v-if="!filtered.length && !loading && !failed" class="py-10 text-center">
                    {{ $t('commons.log.noLog') }}
                </div>
                <div v-for="(row, index) in filtered" :key="index" class="entry">
                    <time>{{ row.time }}</time>
                    <span :class="row.level">{{ row.level.toUpperCase() }}</span>
                    <span>{{ row.message }}</span>
                </div>
            </div>
        </template>
    </DrawerPro>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onDeactivated, ref, watch } from 'vue';
import { readSystemLogs } from '@/api/modules/log';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { downloadBlob } from '@/utils/file';

const props = defineProps<{ service: string }>();
const { currentNode, isMobile } = useGlobalStore();
const visible = ref(false);
const loading = ref(false);
const failed = ref(false);
const follow = ref(true);
const logLevels = ['debug', 'info', 'warn', 'error', 'fatal', 'panic'];
const levels = ref<string[]>([]);
const priorities = ['error', 'error', 'error', 'error', 'warn', 'info', 'info', 'debug'];
const getLogLevel = (message: string, priority: string) => {
    const match = message.match(/\blevel["']?\s*[:=]\s*["']?(debug|info|warn(?:ing)?|error|fatal|panic)\b/i);
    const level = match?.[1].toLowerCase() ?? priorities[Number.parseInt(priority, 10)] ?? 'info';
    return level === 'warning' ? 'warn' : level;
};
const keyword = ref('');
const limit = ref(100);
const source = ref('');
const rows = ref<{ time: string; level: string; message: string }[]>([]);
const filtered = computed(() => {
    const query = keyword.value.trim().toLowerCase();
    return rows.value.filter(
        (row) =>
            (!levels.value.length || levels.value.includes(row.level)) &&
            (!query || [row.time, row.level, row.message].some((value) => value.toLowerCase().includes(query))),
    );
});
let fileService = '';
let generation = 0;
let timer: ReturnType<typeof setTimeout> | undefined;

const refresh = async () => {
    clearTimeout(timer);
    const id = ++generation;
    loading.value = true;
    const node = currentNode.value;
    const params = {
        pageSize: limit.value,
        startTime: new Date(Date.now() - 86400000),
        service: fileService || props.service,
    };
    try {
        let { data } = await readSystemLogs(params, node);
        if (id !== generation) return;
        // Syslog identifies the executable instead of the systemd unit.
        if (data.source === 'file' && !fileService) {
            fileService = data.items?.length ? props.service : 'dockerd';
            if (fileService === 'dockerd') {
                ({ data } = await readSystemLogs({ ...params, service: fileService }, node));
            }
        }
        if (id !== generation) return;
        source.value = data.source;
        rows.value = (data.items || []).map(({ time, message, priority }) => ({
            time,
            message,
            level: getLogLevel(message, priority),
        }));
        failed.value = false;
    } catch {
        if (id !== generation) return;
        failed.value = true;
        follow.value = false;
    } finally {
        if (id === generation) {
            loading.value = false;
            if (visible.value && follow.value) timer = setTimeout(refresh, 3000);
        }
    }
};
const toggleFollow = () => {
    clearTimeout(timer);
    if (follow.value && !loading.value) refresh();
};
const close = () => {
    generation++;
    clearTimeout(timer);
    visible.value = false;
    rows.value = [];
    source.value = '';
    fileService = '';
};
const open = () => {
    keyword.value = '';
    levels.value = [];
    failed.value = false;
    follow.value = true;
    visible.value = true;
    refresh();
};
const download = () => {
    const text = filtered.value.map((row) => row.time + ' ' + row.message).join('\n');
    downloadBlob(text, 'docker-engine.log', 'text/plain;charset=utf-8');
};
watch([currentNode, () => props.service], close);
onDeactivated(close);
onBeforeUnmount(close);
defineExpose({ open });
</script>

<style scoped>
.daemon-output {
    height: 65vh;
    overflow: auto;
    background: #141821;
    color: #dce3ed;
    padding: 12px;
    border-radius: 6px;
    font: 13px/1.65 monospace;
}
.entry {
    display: grid;
    grid-template-columns: max-content 8ch 1fr;
    gap: 12px;
    padding: 4px 0;
    border-bottom: 1px solid #ffffff12;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
}
time {
    color: #a4afc1;
}
.debug {
    color: #69d6fa;
}
.warn {
    color: #ffca69;
}
.error,
.fatal,
.panic {
    color: #ff8989;
}
.info {
    color: #8ddcb1;
}
@media (max-width: 768px) {
    .entry {
        grid-template-columns: 1fr auto;
        gap: 4px;
    }
    .entry span:last-child {
        grid-column: 1 / -1;
    }
}
</style>
