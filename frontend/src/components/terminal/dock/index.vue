<template>
    <div v-if="isAdmin && terminalStore.showTerminalButton" class="terminal-dock-handle" @click="show">
        <el-badge
            :value="store.entries.length"
            :hidden="store.entries.length === 0"
            type="primary"
            class="terminal-dock-badge"
        >
            <svg-icon iconName="p-terminal2" class="terminal-dock-icon" />
        </el-badge>
        <span class="terminal-dock-label">{{ $t('menu.terminal') }}</span>
    </div>

    <DialogPro
        v-if="isAdmin"
        v-model="open"
        :title="$t('menu.terminal')"
        size="w-70"
        :show-close="false"
        :modal="false"
        modal-penetrable
        @opened="claim"
    >
        <template #header>
            <div class="flex items-center">
                <div class="terminal-dock-title flex-1">
                    <span class="el-dialog__title">{{ $t('menu.terminal') }}</span>
                    <el-popover placement="bottom-start" :width="380" trigger="hover" :show-after="200">
                        <template #reference>
                            <el-icon class="terminal-rules-icon" tabindex="0"><InfoFilled /></el-icon>
                        </template>
                        <div class="terminal-rules-title">{{ $t('terminal.sessionRules') }}</div>
                        <ul class="terminal-rules-list">
                            <li>{{ $t('terminal.sessionRuleClose') }}</li>
                            <li>{{ $t('terminal.sessionRuleDisconnect') }}</li>
                            <li>{{ $t('terminal.sessionRuleRevalidate') }}</li>
                            <li>{{ $t('terminal.sessionRuleResources') }}</li>
                            <li>{{ $t('terminal.sessionRuleDisableShortcut') }}</li>
                        </ul>
                    </el-popover>
                </div>
                <el-tooltip :content="$t('terminal.minimize')" placement="top">
                    <el-button link icon="Minus" @click="open = false" />
                </el-tooltip>
                <el-tooltip :content="$t('terminal.closeAllSessions')" placement="top">
                    <el-button link icon="Close" @click="closeAll" />
                </el-tooltip>
            </div>
        </template>

        <template #content>
            <el-tabs
                v-model="active"
                type="card"
                class="terminal-tabs"
                addable
                @tab-add="showConnections = !showConnections"
                @tab-remove="store.remove"
            >
                <el-tab-pane v-for="item in store.entries" :key="item.key" :name="item.key" closable>
                    <template #label>
                        <span class="terminal-tab-label" :title="item.title">
                            <span
                                class="terminal-status-dot"
                                :class="{ 'is-offline': item.status !== 'online' }"
                                aria-hidden="true"
                            />
                            <span class="terminal-tab-title sle">{{ item.title }}</span>
                            <span
                                v-if="item.key === active && item.status === 'online' && item.latency > 0"
                                class="terminal-tab-latency"
                            >
                                {{ item.latency }} ms
                            </span>
                        </span>
                    </template>
                </el-tab-pane>
                <template #add-icon>
                    <ConnectionMenu v-model="showConnections" :open-session="openConnection" />
                </template>
            </el-tabs>

            <el-empty
                v-if="store.entries.length === 0"
                class="terminal-dock-empty"
                :description="$t('terminal.emptyTerminal')"
            />
            <div
                v-for="item in store.entries"
                v-show="item.key === active"
                :key="item.key"
                class="terminal-dock-slot"
                :ref="(el: any) => onSlot(item.key, el)"
                @click="store.instances[item.key]?.refit()"
            ></div>
        </template>
    </DialogPro>
</template>

<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, watch } from 'vue';
import i18n from '@/lang';
import { TerminalDockSessionStore, TerminalStore } from '@/store';
import { ElMessageBox } from 'element-plus';
import ConnectionMenu from '@/components/terminal/connection-menu/index.vue';
import type { TerminalConnectionOptions } from '@/components/terminal/connection-menu/types';
import { useGlobalStore } from '@/composables/useGlobalStore';

const store = TerminalDockSessionStore();
const terminalStore = TerminalStore();
const { isAdmin } = useGlobalStore();

const open = ref(false);
const active = ref('');
const showConnections = ref(false);
let timer: ReturnType<typeof setInterval> | null = null;

const openConnection = async (options: TerminalConnectionOptions) => {
    if (!isAdmin.value) return;
    active.value = await store.open(options);
};

const show = async () => {
    if (!isAdmin.value) return;
    if (!store.find(active.value)) active.value = store.entries[0]?.key || '';
    open.value = true;
    await nextTick();
    if (!open.value || !isAdmin.value) return;
    claim();
    store.sync();
    if (timer) clearInterval(timer);
    timer = setInterval(store.sync, 5000);
};

const park = () => {
    showConnections.value = false;
    if (timer) clearInterval(timer);
    timer = null;
    claim();
};
watch(open, (value) => {
    if (!value) park();
});
watch(isAdmin, (allowed) => {
    if (!allowed) open.value = false;
});
watch(
    () => terminalStore.showTerminalButton,
    (visible) => {
        if (!visible) open.value = false;
    },
);
onBeforeUnmount(() => {
    if (timer) clearInterval(timer);
});

const slotEls: Record<string, HTMLElement> = {};
const onSlot = (key: string, el: HTMLElement | null) => {
    if (el) slotEls[key] = el;
    else {
        if (store.slots[key] === slotEls[key]) store.setSlot(key, null);
        delete slotEls[key];
    }
};
const claim = () => {
    for (const item of store.entries) {
        if (open.value && item.key === active.value) {
            store.setSlot(item.key, slotEls[item.key] || null);
        } else if (store.slots[item.key] && store.slots[item.key] === slotEls[item.key]) {
            store.setSlot(item.key, null);
        }
    }
};
watch(active, () => nextTick(claim));
watch(
    () => store.entries.length,
    () => {
        if (!store.find(active.value)) active.value = store.entries[0]?.key || '';
    },
);

const closeAll = async () => {
    if (store.entries.length > 0) {
        await ElMessageBox.confirm(
            i18n.global.t('terminal.closeAllConfirm'),
            i18n.global.t('terminal.closeAllSessions'),
            {
                confirmButtonText: i18n.global.t('commons.button.confirm'),
                cancelButtonText: i18n.global.t('commons.button.cancel'),
                type: 'warning',
            },
        );
        store.closeAll();
    }
    open.value = false;
};
</script>

<style scoped lang="scss">
.terminal-dock-handle {
    position: fixed;
    right: 0;
    bottom: 96px;
    z-index: 100;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 4px;
    padding: 10px 6px;
    border-radius: 8px 0 0 8px;
    background: var(--el-bg-color);
    box-shadow: var(--el-box-shadow-light);
    color: var(--el-color-primary);
    cursor: pointer;
    user-select: none;
    transition: background-color 0.2s;

    &:hover {
        background-color: var(--el-fill-color-light);
    }
}

.terminal-dock-icon {
    width: 20px;
    height: 20px;
}

.terminal-dock-badge {
    --el-badge-size: 14px;
    --el-badge-font-size: 10px;
    --el-badge-padding: 4px;
    --el-badge-radius: 7px;
}

.terminal-dock-label {
    writing-mode: vertical-rl;
    font-size: 12px;
    letter-spacing: 2px;
}

.terminal-dock-title {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
}

.terminal-rules-icon {
    color: var(--el-text-color-secondary);
    font-size: 15px;
    cursor: help;

    &:hover,
    &:focus {
        color: var(--el-color-primary);
        outline: none;
    }
}

.terminal-rules-title {
    margin-bottom: 6px;
    color: var(--el-text-color-primary);
    font-weight: 500;
}

.terminal-rules-list {
    margin: 0;
    padding-left: 18px;
    color: var(--el-text-color-regular);
    line-height: 1.7;

    li + li {
        margin-top: 4px;
    }
}

.terminal-tabs {
    background-color: var(--panel-terminal-tag-bg-color);

    :deep(.el-tabs__header) {
        justify-content: flex-start;
        margin-bottom: 3px;
    }
    :deep(.el-tabs__nav-wrap) {
        flex: 0 1 auto;
        min-width: 0;
    }

    :deep(.el-tabs__new-tab) {
        width: auto;
        height: auto;
        margin: 0;
        border: 0;
    }
    :deep(.el-tabs__item.is-active) {
        color: var(--panel-terminal-tag-active-text-color);
        background-color: var(--panel-terminal-tag-active-bg-color);
    }
    :deep(.el-tabs__item:hover) {
        color: var(--panel-terminal-tag-hover-text-color);
    }
    :deep(.el-tabs__item.is-active:hover) {
        color: var(--panel-terminal-tag-active-text-color);
    }
    :deep(.el-tabs__header .el-tabs__item.is-closable) {
        padding: 0 12px;

        .is-icon-close {
            width: 14px;
            margin-left: 6px;
            right: 0;
            opacity: 0;
            pointer-events: none;
            transition: opacity var(--el-transition-duration);
        }

        &.is-active,
        &:hover,
        &:focus-within {
            .is-icon-close {
                opacity: 1;
                pointer-events: auto;
            }
        }

        @media (hover: none), (pointer: coarse) {
            .is-icon-close {
                opacity: 1;
                pointer-events: auto;
            }
        }
    }
}

.terminal-tab-label {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
    max-width: 220px;
}

.terminal-status-dot {
    width: 6px;
    height: 6px;
    flex-shrink: 0;
    margin: 0 4px;
    border-radius: 50%;
    background-color: var(--el-color-success);

    &.is-offline {
        background-color: var(--el-color-danger);
    }
}

.terminal-tab-title {
    max-width: 140px;
}

.terminal-tab-latency {
    flex-shrink: 0;
    font-size: 12px;
    font-weight: 400;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
    opacity: 0.7;
}

.terminal-dock-slot,
.terminal-dock-empty {
    height: 60vh;
    overflow: hidden;
    border-radius: 6px;
}

.terminal-dock-slot {
    background-color: var(--panel-logs-bg-color);
}

.terminal-dock-empty {
    background-color: #000;
}

@media (max-width: 768px) {
    .terminal-dock-slot,
    .terminal-dock-empty {
        height: 70vh;
    }
}
</style>
