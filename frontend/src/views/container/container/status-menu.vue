<template>
    <el-dropdown placement="bottom" @visible-change="visible = $event">
        <Status v-permission :status="state" :operate="true" />
        <template #dropdown>
            <el-dropdown-menu v-if="visible">
                <el-dropdown-item
                    v-for="(label, operation) in containerActions"
                    :key="operation"
                    :disabled="isOperationDisabled(operation, state)"
                    @click="emit('operate', operation)"
                >
                    {{ $t(label) }}
                </el-dropdown-item>
            </el-dropdown-menu>
        </template>
    </el-dropdown>
</template>

<script setup lang="ts">
import { ref } from 'vue';
import Status from '@/components/status/index.vue';
import { containerActions, isOperationDisabled } from './operation';

defineProps<{ state: string }>();
const emit = defineEmits<{ operate: [operation: keyof typeof containerActions] }>();
const visible = ref(false);
</script>
