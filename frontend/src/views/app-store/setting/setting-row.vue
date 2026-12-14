<template>
    <div class="setting-row">
        <div class="row-heading">
            <label :for="id">{{ label }}</label>
            <div class="row-controls"><slot :id="id" /></div>
        </div>
        <p>{{ description }}</p>
    </div>
</template>

<script setup lang="ts">
import { useId } from 'vue';

defineProps<{ label: string; description: string }>();
const id = useId();
</script>

<style scoped>
.setting-row {
    padding: 12px 0;
}
.setting-row + .setting-row {
    border-top: 1px solid var(--el-border-color-lighter);
}
.row-heading,
.row-controls {
    display: flex;
    align-items: center;
}
.row-heading {
    justify-content: space-between;
    gap: 12px;
}
.row-heading label {
    font-size: 14px;
    font-weight: 500;
    overflow-wrap: anywhere;
    color: var(--el-text-color-primary);
}
.row-controls {
    flex-shrink: 0;
}
.setting-row p {
    margin: 2px 0 0;
    color: var(--el-text-color-secondary);
    font-size: 13px;
    line-height: 1.6;
}
</style>
