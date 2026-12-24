<template>
    <div v-if="showControl" class="log-toolbar">
        <el-select @change="searchLogs()" class="fetchClass" v-model="logSearch.mode">
            <template #prefix>{{ $t('container.fetch') }}</template>
            <el-option v-for="item in timeOptions" :key="item.label" :value="item.value" :label="item.label" />
        </el-select>
        <el-select @change="searchLogs()" class="tailClass" v-model.number="logSearch.tail">
            <template #prefix>{{ $t('container.lines') }}</template>
            <el-option :value="0" :label="$t('commons.table.all')" />
            <el-option :value="100" :label="100" />
            <el-option :value="200" :label="200" />
            <el-option :value="500" :label="500" />
            <el-option :value="1000" :label="1000" />
        </el-select>
        <div class="margin-button float-left">
            <el-checkbox border @change="searchLogs()" v-model="logSearch.isWatch">
                {{ $t('commons.button.watch') }}
            </el-checkbox>
        </div>
        <div class="margin-button float-left">
            <el-checkbox border @change="searchLogs()" v-model="logSearch.isShowTimestamp">
                {{ $t('commons.table.date') }}
            </el-checkbox>
        </div>
        <el-button
            class="margin-button"
            icon="CopyDocument"
            :disabled="!selectedText"
            @mousedown.prevent
            @click="copySelection()"
        >
            {{ $t('container.copySelection') }}
        </el-button>
        <el-button class="margin-button" :loading="downloading" @click="openDownloadDialog" icon="Download">
            {{ $t('commons.button.download') }}
        </el-button>
        <el-button v-permission="'container_manage'" class="margin-button" @click="onClean" icon="Delete">
            {{ $t('commons.button.clean') }}
        </el-button>
    </div>
    <div
        v-if="disconnected"
        class="log-connection-notice mt-2 flex w-fit max-w-full flex-wrap items-center gap-x-3 gap-y-1 rounded px-3 py-1 text-sm leading-5"
    >
        <span class="flex min-w-0 items-start gap-2" role="status">
            <el-icon class="mt-0.5 shrink-0" aria-hidden="true"><InfoFilled /></el-icon>
            <span class="min-w-0 break-words">{{ $t('container.logDisconnected') }}</span>
        </span>
        <el-button
            link
            type="primary"
            size="small"
            class="min-h-6 shrink-0"
            :loading="connecting"
            @click="searchLogs(true)"
        >
            {{ $t('commons.button.reconnect') }}
        </el-button>
    </div>
    <div class="log-container" :style="styleVars">
        <div v-if="previewStatus" class="preview-status" role="status">{{ previewStatus }}</div>
        <div
            class="xterm-log-viewer"
            ref="terminalElement"
            @mousedown.left.capture="startSelection"
            @copy="onCopy"
        ></div>
    </div>
    <DialogPro
        v-model="downloadDialogVisible"
        :title="$t('commons.button.download')"
        size="small"
        :close-on-click-modal="true"
    >
        <el-form label-position="top">
            <el-form-item :label="$t('container.fetch')">
                <el-select v-model="downloadForm.mode" class="w-full">
                    <el-option v-for="item in timeOptions" :key="item.label" :value="item.value" :label="item.label" />
                </el-select>
            </el-form-item>
            <el-form-item :label="$t('container.lines')">
                <el-select
                    v-model="downloadForm.tail"
                    class="w-full"
                    filterable
                    allow-create
                    default-first-option
                    :reserve-keyword="false"
                >
                    <el-option :value="0" :label="$t('commons.table.all')" />
                    <el-option :value="100" :label="100" />
                    <el-option :value="200" :label="200" />
                    <el-option :value="500" :label="500" />
                    <el-option :value="1000" :label="1000" />
                </el-select>
                <div class="download-tail-helper">{{ $t('container.downloadLinesHelper') }}</div>
            </el-form-item>
        </el-form>
        <template #footer>
            <el-button @click="downloadDialogVisible = false">{{ $t('commons.button.cancel') }}</el-button>
            <el-button type="primary" @click="onDownload">{{ $t('commons.button.confirm') }}</el-button>
        </template>
    </DialogPro>
</template>

<script lang="ts" setup>
import { cleanComposeLog, cleanContainerLog, DownloadFile } from '@/api/modules/container';
import { FitAddon } from '@xterm/addon-fit';
import { Terminal, type IMarker } from '@xterm/xterm';
import { Base64 } from 'js-base64';
import '@xterm/xterm/css/xterm.css';
import i18n from '@/lang';
import { downloadBlob } from '@/utils/file';
import { dateFormatForName } from '@/utils/date';
import { computed, nextTick, onMounted, onUnmounted, reactive, ref } from 'vue';
import { ElMessageBox } from 'element-plus';
import { MsgError, MsgSuccess } from '@/utils/message';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { checkStreamAuth } from '@/utils/stream-auth';
const { currentNode: globalCurrentNode } = useGlobalStore();

const em = defineEmits(['update:loading']);

const props = defineProps({
    container: {
        type: String,
        default: '',
    },
    compose: {
        type: String,
        default: '',
    },
    resource: {
        type: String,
        default: '',
    },
    highlightDiff: {
        type: Number,
        default: 320,
    },
    node: {
        type: String,
        default: '',
    },
    showControl: {
        type: Boolean,
        default: true,
    },
    defaultFollow: {
        type: Boolean,
        default: false,
    },
    defaultIsShowTimestamp: {
        type: Boolean,
        default: false,
    },
});

const styleVars = computed(() => ({
    '--custom-height': `${props.highlightDiff || 320}px`,
}));

const terminalElement = ref<HTMLDivElement | null>(null);
let eventSource: EventSource | null = null;
let searchVersion = 0;
const disconnected = ref(false);
const connecting = ref(false);
let term: Terminal | null = null;
const fitAddon = new FitAddon();
const MAX_VIEW_LINES = 20000;
const selectedText = ref('');
let selectionAnchor: IMarker | undefined;
let dragging = false;
let pinned = false;

const releaseAnchor = () => {
    selectionAnchor?.dispose();
    selectionAnchor = undefined;
    pinned = false;
};

const rememberViewport = () => {
    if (!term || selectionAnchor) return;
    const { viewportY, baseY, cursorY } = term.buffer.active;
    if (viewportY === baseY) selectionAnchor = term.registerMarker(-cursorY);
};

// Capture once on selection, before progress updates or scrollback trimming change the text.
const syncSelection = () => {
    if (!term || dragging) return;
    selectedText.value = term.getSelection();
    if (selectedText.value) {
        rememberViewport();
    } else if (selectionAnchor) {
        const resume = term.buffer.active.viewportY === selectionAnchor.line;
        releaseAnchor();
        if (resume) term.scrollToBottom();
    }
};

const removeDragListeners = () => {
    dragging = false;
    window.removeEventListener('mouseup', stopDrag);
    window.removeEventListener('blur', stopDrag);
};

const stopDrag = () => {
    removeDragListeners();
    syncSelection();
};

const resetSelection = () => {
    removeDragListeners();
    releaseAnchor();
    selectedText.value = '';
};

const startSelection = () => {
    // xterm reports a mouse selection only after the drag ends.
    dragging = true;
    selectedText.value = '';
    rememberViewport();
    window.addEventListener('mouseup', stopDrag);
    window.addEventListener('blur', stopDrag);
};

// Override xterm's live buffer text for native shortcuts and the context menu.
const onCopy = (event: ClipboardEvent) => {
    if (!event.clipboardData || !selectedText.value) return;
    event.clipboardData.setData('text/plain', selectedText.value);
    event.preventDefault();
};

const copySelection = async (native = false) => {
    const text = selectedText.value;
    if (!term || !text) return;
    try {
        if (!native && navigator.clipboard?.writeText) {
            await navigator.clipboard.writeText(text);
        } else {
            term.focus();
            if (document.activeElement !== term.textarea || !document.execCommand('copy')) {
                throw new Error('Copy failed');
            }
        }
        MsgSuccess(i18n.global.t('commons.msg.copySuccess'));
    } catch {
        MsgError(i18n.global.t('commons.msg.copyFailed'));
    }
};

const bindSelection = (terminal: Terminal) => {
    terminal.attachCustomKeyEventHandler((event) => {
        const copy =
            event.ctrlKey && !event.metaKey && !event.altKey && !event.shiftKey && event.key.toLowerCase() === 'c';
        if (event.type !== 'keydown' || !copy || !selectedText.value) return true;
        // Let the browser issue its native copy event. macOS only does this for Cmd+C.
        if (/mac/i.test(navigator.platform)) {
            event.preventDefault();
            if (!event.repeat) void copySelection(true);
        }
        return false;
    });
    terminal.onSelectionChange(syncSelection);
    terminal.onScroll(() => {
        if (!selectionAnchor) return;
        const { viewportY, baseY } = terminal.buffer.active;
        // Once pinned, any movement away from the marker is a manual scroll.
        if ((pinned || viewportY < baseY) && viewportY !== selectionAnchor.line) releaseAnchor();
    });
    terminal.onWriteParsed(() => {
        if (!selectionAnchor && !selectedText.value) return;
        if (selectionAnchor?.isDisposed) releaseAnchor();
        // Eviction doesn't fire onSelectionChange. Keep the snapshot until the whole selection is gone.
        if (selectedText.value && !terminal.hasSelection()) syncSelection();
        if (!selectionAnchor || pinned) return;
        const { viewportY, baseY } = terminal.buffer.active;
        if (viewportY === baseY && viewportY !== selectionAnchor.line) {
            pinned = true;
            terminal.scrollToLine(selectionAnchor.line);
        }
    });
};

const logSearch = reactive({
    isWatch: true,
    isShowTimestamp: props.defaultIsShowTimestamp,
    container: '',
    mode: 'all',
    tail: props.defaultFollow ? 0 : 100,
    compose: '',
    resource: '',
});
const previewStatus = ref('');
const downloading = ref(false);
const downloadDialogVisible = ref(false);
const downloadForm = reactive<{ mode: string; tail: number | string }>({
    mode: 'all',
    tail: 0,
});

const timeOptions = ref([
    { label: i18n.global.t('commons.table.all'), value: 'all' },
    {
        label: i18n.global.t('container.lastDay'),
        value: '24h',
    },
    {
        label: i18n.global.t('container.last4Hour'),
        value: '4h',
    },
    {
        label: i18n.global.t('container.lastHour'),
        value: '1h',
    },
    {
        label: i18n.global.t('container.last10Min'),
        value: '10m',
    },
]);

const stopListening = () => {
    searchVersion++;
    connecting.value = false;
    if (eventSource) {
        eventSource.close();
        eventSource = null;
    }
};

const clearTerminal = () => {
    // Queue the reset after pending writes so old logs cannot appear in a new search.
    resetSelection();
    term?.clearSelection();
    term?.write('\x1bc');
};

const showStreamError = (message: string) => {
    previewStatus.value = '';
    MsgError(message);
    term?.writeln(message);
};

const initTerminal = () => {
    if (!terminalElement.value || term) return;
    term = new Terminal({
        cursorBlink: false,
        cursorStyle: 'block',
        disableStdin: true,
        rightClickSelectsWord: false,
        convertEol: true,
        scrollback: MAX_VIEW_LINES,
        fontSize: 14,
        fontFamily: "'JetBrains Mono', Monaco, Menlo, Consolas, 'Courier New', monospace",
        fontWeight: '500',
        lineHeight: 1.2,
        theme: {
            background: '#111827',
            foreground: '#e5e7eb',
            cursor: '#e5e7eb',
            black: '#111827',
            brightBlack: '#6b7280',
            red: '#f87171',
            green: '#34d399',
            yellow: '#fbbf24',
            blue: '#60a5fa',
            magenta: '#c084fc',
            cyan: '#22d3ee',
            white: '#e5e7eb',
            brightWhite: '#f9fafb',
            selectionBackground: 'rgba(102, 178, 255, 0.30)',
            selectionInactiveBackground: 'rgba(102, 178, 255, 0.20)',
        },
    });
    term.open(terminalElement.value);
    term.loadAddon(fitAddon);
    fitAddon.fit();
    bindSelection(term);
};

const searchLogs = async (preserveLogs = false) => {
    if (Number(logSearch.tail) < 0) {
        MsgError(i18n.global.t('container.linesHelper'));
        return;
    }
    stopListening();
    const version = searchVersion;
    if (!preserveLogs) {
        clearTerminal();
        disconnected.value = false;
    }
    connecting.value = true;
    previewStatus.value = '';

    let currentNode = globalCurrentNode.value;
    if (props.node && props.node !== '') {
        currentNode = props.node;
    }

    let url = `/api/v2/containers/search/log?container=${logSearch.container}&since=${logSearch.mode}&tail=${logSearch.tail}&follow=${logSearch.isWatch}&timestamp=${logSearch.isShowTimestamp}&operateNode=${currentNode}`;
    if (logSearch.compose !== '') {
        url = `/api/v2/containers/search/log?compose=${logSearch.compose}&since=${logSearch.mode}&tail=${logSearch.tail}&follow=${logSearch.isWatch}&timestamp=${logSearch.isShowTimestamp}&operateNode=${currentNode}`;
    }

    const authError = await checkStreamAuth(url, currentNode);
    if (version !== searchVersion) return;
    if (authError) {
        connecting.value = false;
        disconnected.value = true;
        showStreamError(authError);
        return;
    }
    let hasLogs = preserveLogs;
    const source = new EventSource(url);
    eventSource = source;
    source.onopen = () => {
        if (version !== searchVersion) return;
        connecting.value = false;
        disconnected.value = false;
        previewStatus.value = '';
    };
    source.addEventListener('complete', () => {
        if (version !== searchVersion) return;
        if (!hasLogs) previewStatus.value = i18n.global.t('commons.log.noLog');
        stopListening();
        disconnected.value = logSearch.isWatch;
    });
    source.addEventListener('container-missing', () => {
        if (version !== searchVersion) return;
        stopListening();
        previewStatus.value = '';
        const message = i18n.global.t('container.logsUnavailable');
        term?.writeln(message);
        MsgError(message);
    });
    source.onmessage = (event: MessageEvent) => {
        if (version !== searchVersion) return;
        hasLogs = true;
        previewStatus.value = '';
        term?.write(Base64.toUint8Array(event.data));
    };
    source.onerror = (event: MessageEvent) => {
        if (version !== searchVersion) return;
        stopListening();
        disconnected.value = true;
        showStreamError(event.data || i18n.global.t('commons.res.paramError'));
    };
};

const openDownloadDialog = () => {
    downloadForm.mode = logSearch.mode;
    downloadForm.tail = logSearch.tail;
    downloadDialogVisible.value = true;
};

const onDownload = async () => {
    if (downloading.value) return;
    const customTail = Number(downloadForm.tail);
    if (Number.isNaN(customTail) || customTail < 0) {
        MsgError(i18n.global.t('container.linesHelper'));
        return;
    }
    const container = logSearch.compose === '' ? logSearch.container : logSearch.compose;
    const resource = props.resource || container;
    const containerType = logSearch.compose === '' ? 'container' : 'compose';
    const params = {
        container: container,
        since: downloadForm.mode,
        tail: customTail,
        timestamp: logSearch.isShowTimestamp,
        containerType: containerType,
    };
    const filename = resource + '-' + dateFormatForName(new Date()) + '.log';
    downloading.value = true;
    downloadDialogVisible.value = false;
    try {
        const res = await DownloadFile(params, props.node);
        if (!(res instanceof Blob)) return;
        if (res.type.includes('application/json')) {
            const error = await new Response(res).json().catch(() => null);
            MsgError(error?.message || i18n.global.t('commons.res.paramError'));
            return;
        }
        downloadBlob(res, filename);
    } finally {
        downloading.value = false;
    }
};

const onClean = async () => {
    ElMessageBox.confirm(i18n.global.t('container.cleanLogHelper'), i18n.global.t('container.cleanLog'), {
        confirmButtonText: i18n.global.t('commons.button.confirm'),
        cancelButtonText: i18n.global.t('commons.button.cancel'),
        type: 'info',
    }).then(async () => {
        let currentNode = globalCurrentNode.value;
        if (props.node && props.node !== '') {
            currentNode = props.node;
        }
        if (logSearch.compose !== '') {
            em('update:loading', true);
            await cleanComposeLog(logSearch.resource, logSearch.compose, currentNode)
                .then(() => {
                    em('update:loading', false);
                    searchLogs();
                    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
                })
                .finally(() => {
                    em('update:loading', false);
                });
            return;
        }
        await cleanContainerLog(logSearch.container, currentNode);
        searchLogs();
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    });
};

const resizeObserver = ref<ResizeObserver | null>(null);

onMounted(() => {
    logSearch.container = props.container;
    logSearch.compose = props.compose;
    logSearch.resource = props.resource;

    logSearch.tail = 100;

    nextTick(() => {
        initTerminal();
        if (terminalElement.value) {
            resizeObserver.value = new ResizeObserver(() => {
                fitAddon.fit();
            });
            resizeObserver.value.observe(terminalElement.value);
        }
        searchLogs();
    });
});

onUnmounted(() => {
    stopListening();
    resetSelection();
    if (term) {
        term.dispose();
        term = null;
    }
    resizeObserver.value?.disconnect();
});
</script>

<style scoped lang="scss">
.margin-button {
    margin-left: 0;
}
.fullScreen {
    border: none;
}
.tailClass {
    width: 160px;
}
.fetchClass {
    width: 220px;
}

.log-toolbar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 10px;
}

.log-toolbar :deep(.el-button),
.log-toolbar :deep(.el-checkbox) {
    white-space: nowrap;
    flex-shrink: 0;
}

.log-connection-notice {
    border: 1px solid var(--el-border-color-lighter);
    background-color: var(--el-fill-color-lighter);
    color: var(--el-text-color-regular);
}

.preview-status {
    position: absolute;
    z-index: 1;
    padding: 4px 8px;
    color: #e5e7eb;
}

.download-tail-helper {
    margin-top: 6px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
}

.log-container {
    height: calc(100vh - var(--custom-height, 320px));
    overflow: hidden;
    position: relative;
    background-color: #111827;
    border: 1px solid #374151;
    border-radius: 6px;
    box-shadow: inset 0 0 0 1px rgba(255, 255, 255, 0.03);
    margin-top: 10px;
}

.xterm-log-viewer {
    width: 100%;
    height: 100%;
}

:deep(.xterm) {
    padding: 6px 8px !important;
}

:deep(.xterm-viewport) {
    background-color: #111827 !important;
}
</style>
