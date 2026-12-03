<template>
    <el-button
        v-if="confirmationText"
        native-type="button"
        @keydown.enter.stop
        @keyup.enter.stop
        :disabled="disabled || modelValue === confirmationText"
        @click="emit('update:modelValue', confirmationText)"
    >
        {{ $t('commons.button.autoFill') }}
    </el-button>
</template>

<script setup lang="ts">
defineProps<{ modelValue: string; confirmationText: string; disabled?: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [value: string] }>();
</script>
