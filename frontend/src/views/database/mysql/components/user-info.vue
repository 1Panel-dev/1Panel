<template>
    <div class="mysql-user-info">
        <div class="user-name-row">
            <span class="user-name" :title="username">{{ username }}</span>
            <slot />
        </div>
        <div class="user-host" :title="hostLabel">{{ hostLabel }}</div>
    </div>
</template>

<script setup lang="ts">
import { computed } from 'vue';
import i18n from '@/lang';

const props = defineProps<{ username: string; host: string }>();
const hostLabel = computed(() => (props.host === '%' ? i18n.global.t('database.permissionAll') : props.host));
</script>

<style lang="scss" scoped>
.mysql-user-info {
    width: 100%;
    min-width: 0;
    line-height: 20px;
}
.user-name-row {
    display: flex;
    align-items: center;
}
.user-name,
.user-host {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}
.user-host {
    margin-top: 3px;
    color: var(--el-text-color-secondary);
    font-size: 12px;
    line-height: 16px;
}
</style>
