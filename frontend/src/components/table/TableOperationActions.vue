<template>
    <div class="fu-table-operations" @click.stop>
        <span
            v-for="(button, index) in actions.inline"
            :key="getButtonKey(button, index)"
            class="fu-table-operations__action"
        >
            <el-button
                class="fu-table-operations__button"
                link
                :type="button.type || 'primary'"
                :disabled="isOperationDisabled(button, row)"
                @click.stop="handleButtonClick(button)"
            >
                <el-icon v-if="button.icon" class="mr-1"><component :is="button.icon" /></el-icon>
                <el-badge is-dot :hidden="!hasDot(button)">
                    <span>{{ button.label }}</span>
                </el-badge>
            </el-button>
        </span>
        <span v-if="actions.more.length" class="fu-table-operations__action">
            <el-dropdown
                class="fu-table-more-button"
                :trigger="trigger"
                :max-height="dropdownMaxHeight"
                @visible-change="updateDropdownHeight"
                @command="handleButtonClick"
            >
                <span ref="dropdownTrigger" class="fu-table-operations__dropdown-trigger">
                    <el-button class="fu-table-operations__button" link type="primary">
                        <el-badge is-dot :hidden="!actions.more.some(hasDot)">{{ t('fu.table.more') }}</el-badge>
                    </el-button>
                </span>
                <template #dropdown>
                    <el-dropdown-menu>
                        <el-dropdown-item
                            v-for="(button, index) in actions.more"
                            :key="getButtonKey(button, index)"
                            :command="button"
                            :disabled="isOperationDisabled(button, row)"
                            :divided="isOperationDivided(button, actions.more[index - 1])"
                        >
                            <el-icon v-if="button.icon" class="mr-1"><component :is="button.icon" /></el-icon>
                            <el-badge is-dot :hidden="!hasDot(button)">
                                <span :class="{ 'is-danger': button.type === 'danger' }">{{ button.label }}</span>
                            </el-badge>
                        </el-dropdown-item>
                    </el-dropdown-menu>
                </template>
            </el-dropdown>
        </span>
    </div>
</template>

<script setup lang="ts">
import { computed, ref, type PropType } from 'vue';
import { useI18n } from 'vue-i18n';

import { isOperationDisabled, isOperationDivided, isOperationVisible, type FuTableOperationButton } from './shared';

defineOptions({ name: 'FuTableOperationActions' });

type DropdownTrigger = 'hover' | 'click' | 'contextmenu';
type DropdownTriggerValue = DropdownTrigger | DropdownTrigger[];

const { t } = useI18n();
const props = defineProps({
    buttons: { type: Array as PropType<FuTableOperationButton[]>, default: () => [] },
    row: { type: Object, required: true },
    ellipsis: { type: Number, default: 2 },
    extra: { type: Number, default: 0 },
    trigger: {
        type: [String, Array] as PropType<DropdownTriggerValue>,
        default: 'hover',
    },
    maxHeight: { type: [Number, String], default: undefined },
});

const dropdownTrigger = ref<HTMLElement>();
const availableHeight = ref<number>();
const dropdownMaxHeight = computed(() => {
    if (props.maxHeight === undefined || props.maxHeight === null || props.maxHeight === '') {
        return undefined;
    }
    const requested = String(props.maxHeight).trim();
    if (requested === 'none') return requested;
    const height = /^\d+(\.\d+)?$/.test(requested) ? `${requested}px` : requested;
    const limits = [height, 'calc(100vh - 24px)'];
    if (availableHeight.value !== undefined) limits.push(`${availableHeight.value}px`);
    return `min(${limits.join(', ')})`;
});

const updateDropdownHeight = (visible: boolean) => {
    if (!visible || dropdownMaxHeight.value === undefined || dropdownMaxHeight.value === 'none') return;
    const rect = dropdownTrigger.value?.getBoundingClientRect();
    if (!rect) return;
    const space = Math.max(rect.top, window.innerHeight - rect.bottom);
    availableHeight.value = Math.max(1, Math.floor(space - 24));
};

const actions = computed(() => {
    const visible = props.buttons.filter((button) => isOperationVisible(button, props.row));
    const limit = Math.max(props.ellipsis + props.extra, 0);
    return {
        inline: limit > 0 ? visible.slice(0, limit) : [],
        more: visible.slice(limit),
    };
});

const hasDot = (button: FuTableOperationButton) =>
    typeof button.dot === 'function' ? button.dot(props.row) : Boolean(button.dot);

const handleButtonClick = (button: FuTableOperationButton) => {
    if (!isOperationDisabled(button, props.row)) {
        button.click?.(props.row);
    }
};

const getButtonKey = (button: FuTableOperationButton, index: number) =>
    button.key ?? `${button.label || button.command || button.type || button.icon?.name || 'button'}-${index}`;
</script>

<style scoped>
.el-dropdown-menu__item:not(.is-disabled) .is-danger {
    color: var(--el-color-danger);
}
</style>
