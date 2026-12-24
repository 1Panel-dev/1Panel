<template>
    <div v-loading="firstLoading && !preload">
        <div v-if="defaultButton">
            <el-button icon="Refresh" v-if="!showTail" @click="getContent(false)">
                {{ $t('commons.button.refresh') }}
            </el-button>
            <el-checkbox
                border
                :disabled="isTailDisabled"
                v-model="tailLog"
                class="float-left"
                @change="changeTail(false)"
                v-if="showTail"
            >
                {{ $t('commons.button.watch') }}
            </el-checkbox>
            <el-button
                class="ml-2.5"
                v-if="showDownload"
                @click="onDownload"
                icon="Download"
                :disabled="logs.length === 0"
            >
                {{ $t('commons.button.download') }}
            </el-button>
            <span v-if="$slots.button" class="ml-2.5">
                <slot name="button"></slot>
            </span>
        </div>
        <div
            :class="['log-container', { 'task-mode': isTaskMode, 'selectable-log': useEditor }]"
            ref="logContainer"
            @scroll="onScroll"
            :style="containerStyle"
        >
            <div v-if="useEditor" ref="editorHost" class="log-editor"></div>
            <template v-else>
                <div class="log-spacer" :style="{ height: `${totalHeight}px` }"></div>
                <div class="log-viewport" :style="{ transform: `translateY(${offsetY}px)` }">
                    <div
                        v-for="(log, index) in visibleLogs"
                        :key="`${startIndex + index}-${log}`"
                        :class="['log-item', { 'task-mode': isTaskMode }]"
                        :style="{ height: `${logHeight}px` }"
                    >
                        <span v-if="selectable && log.length > MAX_HIGHLIGHT_LENGTH" class="whitespace-pre">
                            {{ log }}
                        </span>
                        <Highlight v-else :log="log" :type="config.colorMode ?? 'nginx'"></Highlight>
                    </div>
                </div>
            </template>
            <span v-if="useEditor && !logs.length" class="empty-log">{{ $t('commons.log.noLog') }}</span>
            <Highlight v-if="!useEditor && !logs.length" :log="$t('commons.log.noLog')" type="system"></Highlight>
        </div>
    </div>
</template>
<script lang="ts" setup>
import { nextTick, onMounted, onUnmounted, reactive, ref, computed } from 'vue';
import { downloadFile } from '@/utils/file';
import { readByLine } from '@/api/modules/files';
import { readTaskLogByLine } from '@/api/modules/log';
import { useGlobalStore } from '@/composables/useGlobalStore';
import bus from '@/global/bus';
import Highlight from '@/components/log/custom-highlight/index.vue';
import { MAX_HIGHLIGHT_LENGTH } from '../custom-highlight/highlight';
import { MAX_LOG_LINES, updateLogPages } from './pages';
import { translateTaskText } from '@/utils/task';
const { currentNode } = useGlobalStore();

interface LogProps {
    id?: number;
    type?: string;
    name?: string;
    tail?: boolean;
    taskID?: string;
    colorMode?: string;
    taskType?: string;
    taskOperate?: string;
    resourceID?: number;

    operateNode?: string;
}

const props = defineProps({
    config: {
        type: Object as () => LogProps | null,
        default: () => ({
            id: 0,
            type: '',
            name: '',
            tail: false,
            colorMode: 'nginx',
            taskType: '',
            taskOperate: '',
            resourceID: 0,
            taskID: '',

            operateNode: '',
        }),
    },
    defaultButton: {
        type: Boolean,
        default: true,
    },
    selectable: Boolean,
    preload: Boolean,
    loading: {
        type: Boolean,
        default: true,
    },
    hasContent: {
        type: Boolean,
        default: false,
    },
    heightDiff: {
        type: Number,
        default: 420,
    },
    showTail: {
        type: Boolean,
        default: true,
    },
    showDownload: {
        type: Boolean,
        default: true,
    },
});
const stopSignals = [
    'docker-compose up failed!',
    'docker-compose up successful!',
    'image build failed!',
    'image build successful!',
    'image pull failed!',
    'image pull successful!',
    'image push failed!',
    'image push successful!',
    '[TASK-END]',
];
const emit = defineEmits(['update:loading', 'update:hasContent', 'update:isReading', 'stop-reading', 'loaded']);
const tailLog = ref(true);
const loading = ref(props.loading);
const readReq = reactive({
    id: 0,
    type: '',
    name: '',
    page: 1,
    pageSize: 500,
    latest: false,
    taskID: '',
    taskType: '',
    taskOperate: '',
    resourceID: 0,
});
const isLoading = ref(false);
const end = ref(false);
const lastLogs = ref([]);
const maxPage = ref(0);
const minPage = ref(0);
let timer: ReturnType<typeof setInterval> | null = null;
const logPath = ref('');
const showTail = ref(false);
const isTailDisabled = ref();
const firstLoading = ref(false);
const logs = ref<string[]>([]);
const pages = new Map<number, string[]>();
const maxEditorChars = 4 * 1024 * 1024;
const editorFailed = ref(false);
const useEditor = computed(() => props.selectable && !editorFailed.value);
const editorHost = ref<HTMLElement>();
let editor: ReturnType<typeof import('./editor').createLogEditor>;
const logContainer = ref<HTMLElement | null>(null);
const isTaskMode = computed(() => props.config.colorMode === 'task');
const logHeight = computed(() => (isTaskMode.value ? 16 : 23));
const containerHeight = ref(500);
const scrollTop = ref(0);
const lastScrollTop = ref(0);
const totalLines = ref(0);
const totalPages = ref(0);
let resizeObserver: ResizeObserver | null = null;
const isEndOfFile = ref(false);

const totalHeight = computed(() => logs.value.length * logHeight.value);

const visibleCount = computed(() => {
    const buffer = 5;
    return Math.ceil(containerHeight.value / logHeight.value) + buffer * 2;
});

const startIndex = computed(() => {
    const buffer = 5;
    const index = Math.floor(scrollTop.value / logHeight.value) - buffer;
    return Math.max(0, index);
});

const endIndex = computed(() => {
    return Math.min(logs.value.length, startIndex.value + visibleCount.value);
});

const visibleLogs = computed(() => {
    return logs.value.slice(startIndex.value, endIndex.value);
});

const offsetY = computed(() => {
    return startIndex.value * logHeight.value;
});

const updateContainerHeight = () => {
    if (logContainer.value) {
        const rect = logContainer.value.getBoundingClientRect();
        containerHeight.value = rect.height;
    }
};

const onScroll = async (event: Event) => {
    const container = event.currentTarget as HTMLElement;

    scrollTop.value = container.scrollTop;
    const scrollHeight = container.scrollHeight;
    const clientHeight = container.clientHeight;

    lastScrollTop.value = scrollTop.value;

    if (isLoading.value || editor?.hasSelection()) return;

    if (props.selectable) {
        if (scrollTop.value <= 50 && minPage.value > 1) {
            await getContent(true, minPage.value - 1);
        } else if (scrollHeight - scrollTop.value - clientHeight <= 50 && maxPage.value < totalPages.value) {
            await getContent(false, maxPage.value + 1);
        }
        return;
    }

    if (scrollTop.value <= 50 && readReq.page > 1) {
        if (minPage.value <= 1) {
            return;
        }
        readReq.page = minPage.value - 1;
        minPage.value = readReq.page;
        await getContent(true);
        return;
    }
    if (scrollHeight - scrollTop.value - clientHeight <= 50 && !end.value && !isEndOfFile.value) {
        if (readReq.page < maxPage.value) {
            readReq.page = maxPage.value;
            await getContent(false);
        } else if (readReq.page < totalPages.value) {
            maxPage.value++;
            readReq.page = maxPage.value;
            await getContent(false);
        }
    }
};

const changeLoading = () => {
    loading.value = !loading.value;
    emit('update:loading', loading.value);
};

const onDownload = async () => {
    changeLoading();
    downloadFile(logPath.value, props.config.operateNode || currentNode.value);
    changeLoading();
};

const changeTail = (fromOutSide: boolean) => {
    if (fromOutSide) {
        tailLog.value = !tailLog.value;
    }
    if (tailLog.value) {
        timer = setInterval(() => {
            getContent(false);
        }, 1000 * 3);
    } else {
        onCloseLog();
    }
};

const clearLog = (): void => {
    logs.value = [];
    pages.clear();
    if (props.selectable) {
        minPage.value = maxPage.value = totalPages.value = 0;
        readReq.latest = true;
    }
    editor?.update([]);
    scrollTop.value = 0;
    readReq.page = 1;
    lastLogs.value = [];
};

const fallbackToList = async () => {
    editorFailed.value = true;
    initialScrollPending = true;
    await nextTick();
    scrollToEndOnFirstShow();
};

const applyLogPage = (page: number, lines: string[], total: number, browsing: boolean) => {
    if (readReq.latest || total < totalPages.value || !total) pages.clear();
    const result = updateLogPages(pages, page, lines, readReq.pageSize);
    minPage.value = result.first;
    maxPage.value = readReq.page = result.last;
    readReq.latest = false;
    totalPages.value = total;
    logs.value = result.lines;
    emit('update:hasContent', logs.value.length > 0);

    if (useEditor.value) {
        if (result.lines.reduce((size, line) => size + line.length + 1, 0) > maxEditorChars) {
            void fallbackToList();
            return;
        }
        editor?.update(result.lines, result.shift, browsing);
    } else {
        nextTick(() => {
            const container = logContainer.value;
            if (!container) return;
            if (browsing) container.scrollTop += result.shift * logHeight.value;
            else container.scrollTop = container.scrollHeight;
        });
    }
};

const getContent = async (pre: boolean, page?: number) => {
    if (isLoading.value) {
        return;
    }
    if (readReq.page < 1) {
        readReq.page = 1;
    }
    isLoading.value = true;
    emit('update:isReading', true);
    const requestedPage = page ?? readReq.page;
    const request = page ? { ...readReq, page } : readReq;

    let res;
    try {
        const operateNode = props.config.operateNode || currentNode.value;
        if (readReq.type === 'task') {
            res = await readTaskLogByLine(request, operateNode);
        } else {
            res = await readByLine(request, operateNode);
        }
    } catch (error) {
        isLoading.value = false;
        firstLoading.value = false;
        return;
    }

    totalLines.value = res.data.totalLines;

    if (res.data.scope == 'tail') {
        showTail.value = false;
    }

    if (res.data.taskStatus && res.data.taskStatus !== 'Executing') {
        isTailDisabled.value = true;
    }

    logPath.value = res.data.path;
    firstLoading.value = false;

    const newLogs: string[] = (res.data.lines ?? []).map((line: string) =>
        translateTaskText(line.replace(/\\u(\w{4})/g, (_, grp) => String.fromCharCode(parseInt(grp, 16)))),
    );
    const stopped = newLogs.length > 0 && stopSignals.some((signal) => newLogs[newLogs.length - 1].endsWith(signal));
    if (props.selectable) {
        const total = res.data.total || 0;
        const current = readReq.latest ? total || 1 : requestedPage;
        const finished = res.data.taskStatus && res.data.taskStatus !== 'Executing';
        // Catch up only when polling the live end, never while browsing older pages.
        const follow = !page && (current >= totalPages.value || current > maxPage.value);
        isLoading.value = false;
        if (total && (current > total || (follow && (total - current) * readReq.pageSize > MAX_LOG_LINES))) {
            readReq.latest = true;
            await getContent(false);
            return;
        }
        applyLogPage(current, newLogs, total, !!page);
        if (follow && current < total) {
            readReq.page = current + 1;
            await getContent(false);
        } else if (stopped || finished) {
            onCloseLog();
        }
        return;
    }

    if (!end.value && res.data.end) {
        lastLogs.value = [...logs.value];
    }
    if (newLogs.length) {
        if (tailLog.value && newLogs.length === readReq.pageSize && readReq.page < res.data.total) {
            readReq.page++;
        }
        if (
            readReq.type == 'php' &&
            logs.value.length > 0 &&
            newLogs.length > 0 &&
            newLogs[newLogs.length - 1] === logs.value[logs.value.length - 1]
        ) {
            isLoading.value = false;
            return;
        }

        if (stopped) {
            onCloseLog();
        }

        if (logs.value.length == 0) {
            logs.value = newLogs;
        } else {
            if (pre) {
                logs.value = [...newLogs, ...logs.value];
            } else {
                if (end.value) {
                    logs.value = [...lastLogs.value, ...newLogs];
                } else {
                    if (newLogs.length > logs.value.length) {
                        logs.value = newLogs;
                    } else {
                        logs.value = [...logs.value, ...newLogs];
                    }
                }
            }
        }

        nextTick(() => {
            if (logContainer.value) {
                if (pre) {
                    if (readReq.page > 1) {
                        const addedLines = newLogs.length;
                        const newScrollPosition = lastScrollTop.value + addedLines * logHeight.value;
                        logContainer.value.scrollTop = newScrollPosition;
                    }
                } else {
                    logContainer.value.scrollTop = logContainer.value.scrollHeight;
                }
            }
        });
    }

    end.value = res.data.end;
    totalPages.value = res.data.total;
    emit('update:hasContent', logs.value.length > 0);
    if (readReq.latest) {
        readReq.page = res.data.total;
        readReq.latest = false;
        maxPage.value = res.data.total;
        isEndOfFile.value = true;
        if (res.data.lines && res.data.lines.length > 500) {
            minPage.value = res.data.total - 1;
        } else {
            minPage.value = res.data.total;
        }
    } else {
        maxPage.value = Math.max(maxPage.value, readReq.page);
    }
    if (logs.value && logs.value.length > MAX_LOG_LINES) {
        const removedCount = readReq.pageSize;
        const currentScrollRatio = scrollTop.value / (logs.value.length * logHeight.value);

        if (pre) {
            logs.value.splice(logs.value.length - removedCount, removedCount);
            if (maxPage.value > 1) {
                maxPage.value--;
            }
        } else {
            isEndOfFile.value = false;
            logs.value.splice(0, removedCount);
            nextTick(() => {
                if (logContainer.value) {
                    const newScrollTop = currentScrollRatio * (logs.value.length * logHeight.value);
                    logContainer.value.scrollTop = Math.max(0, newScrollTop - removedCount * logHeight.value);
                }
            });
            if (minPage.value > 1) {
                minPage.value++;
            }
        }
    }
    isLoading.value = false;
    if (readReq.type === 'task' && res.data.taskStatus && res.data.taskStatus !== 'Executing') {
        if (!pre && !res.data.end && res.data.scope !== 'tail' && requestedPage < res.data.total) {
            readReq.page = requestedPage + 1;
            await getContent(false);
        } else {
            onCloseLog();
        }
    }
};

const onCloseLog = async () => {
    tailLog.value = false;
    if (timer) {
        clearInterval(Number(timer));
        timer = null;
    }
    timer = null;
    emit('stop-reading');
    isLoading.value = false;
    emit('update:isReading', false);
    bus.emit('refreshTask', true);
};

watch(
    () => props.loading,
    (newLoading) => {
        loading.value = newLoading;
    },
);

const init = async () => {
    tailLog.value = false;
    if (props.config.tail) {
        tailLog.value = props.config.tail;
    }
    if (tailLog.value) {
        changeTail(false);
    }
    readReq.latest = true;
    await getContent(false);
    if (readReq.page > 1 && totalPages.value == maxPage.value) {
        if (props.selectable) {
            await getContent(true, readReq.page - 1);
        } else {
            readReq.page--;
            await getContent(true);
        }
    }
};

const containerStyle = computed(() => ({
    height: `calc(100vh - ${props.heightDiff}px)`,
}));

let initialLoad: Promise<void> | undefined;
let initialScrollPending = true;
const scrollToEndOnFirstShow = () => {
    const container = useEditor.value ? editor?.scrollDOM : logContainer.value;
    if (initialScrollPending && container?.clientHeight) {
        container.scrollTop = container.scrollHeight;
        initialScrollPending = false;
    }
};

const waitForInitialLoad = async () => {
    await initialLoad;
    await nextTick();
    return !!logContainer.value;
};

watch(editorHost, async (host, _, onCleanup) => {
    if (!host) return;
    try {
        const { createLogEditor } = await import('./editor');
        if (editorHost.value !== host) return;
        editor = createLogEditor(host, props.config.colorMode ?? 'nginx', onScroll);
        onCleanup(() => {
            editor.destroy();
            editor = undefined;
        });
        editor.update(logs.value);
        scrollToEndOnFirstShow();
    } catch {
        if (editorHost.value !== host) return;
        // Keep logs readable if a deployment invalidates the lazy-loaded chunk.
        await fallbackToList();
    }
});

onMounted(async () => {
    showTail.value = props.showTail;
    logs.value = [];
    isTailDisabled.value = false;
    firstLoading.value = true;
    readReq.id = props.config.id;
    readReq.type = props.config.type;
    readReq.name = props.config.name;
    readReq.taskID = props.config.taskID;
    readReq.taskType = props.config.taskType;
    readReq.taskOperate = props.config.taskOperate;
    readReq.resourceID = props.config.resourceID;
    initialLoad = init();
    await initialLoad;
    if (logContainer.value) {
        emit('loaded', logs.value);
    }

    updateContainerHeight();

    if (logContainer.value) {
        resizeObserver = new ResizeObserver(() => {
            updateContainerHeight();
            scrollToEndOnFirstShow();
        });
        resizeObserver.observe(logContainer.value);
    }

    nextTick(scrollToEndOnFirstShow);
});

onUnmounted(() => {
    onCloseLog();
    resizeObserver?.disconnect();
});

defineExpose({ changeTail, onDownload, clearLog, waitForInitialLoad });
</script>
<style lang="scss" scoped>
.log-container {
    overflow-y: auto;
    overflow-x: auto;
    position: relative;
    background-color: var(--panel-logs-bg-color);
    margin-top: 10px;
}

.log-spacer {
    position: relative;
    width: 100%;
}

.log-viewport {
    position: absolute;
    top: 0;
    left: 0;
    right: 0;
    will-change: transform;
    width: max-content;
    min-width: 100%;
}

.log-item {
    min-width: 100%;
    padding: 5px;
    color: #f5f5f5;
    box-sizing: border-box;
    white-space: nowrap;
}

.log-item.task-mode {
    padding: 0 5px;
    font-family: 'SFMono-Regular', 'SF Mono', Menlo, Monaco, Consolas, 'Liberation Mono', 'Courier New', monospace;
    font-size: 14px;
    line-height: 16px;
    letter-spacing: 0;
    font-variant-ligatures: none;
}

.log-container.task-mode :deep(.token),
.log-container.task-mode :deep(.whitespace-pre) {
    font-family: inherit;
    line-height: inherit;
    letter-spacing: inherit;
    font-variant-ligatures: inherit;
}

.log-content {
    font-size: 14px;
    line-height: 20px;
}

.selectable-log {
    overflow: hidden;
    color: #666666;
    font-size: 14px;
    font-weight: 500;

    .log-editor,
    :deep(.cm-editor) {
        height: 100%;
        background: transparent;
    }

    :deep(.cm-scroller) {
        font-family: 'JetBrains Mono', Monaco, Menlo, Consolas, 'Courier New', monospace;
        line-height: 23px;
    }

    :deep(.cm-content) {
        padding: 0;
    }

    :deep(.ip) {
        text-decoration: underline dotted;
    }

    &.task-mode :deep(.cm-scroller) {
        font-family: 'SFMono-Regular', 'SF Mono', Menlo, Monaco, Consolas, 'Liberation Mono', monospace;
        line-height: 16px;
        font-variant-ligatures: none;
    }

    .empty-log {
        position: absolute;
        top: 0;
        pointer-events: none;
    }
}
</style>
