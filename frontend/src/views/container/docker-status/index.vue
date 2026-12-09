<template>
    <div>
        <el-card v-if="isExist && !isActive && !prop.isHide" class="mask-prompt">
            <span v-if="remote">Docker · {{ $t('commons.status.stopped') }}</span>
            <span v-else>{{ $t('container.serviceUnavailable') }}</span>
            <el-button v-if="!remote" type="primary" link class="bt" @click="goSetting">
                【 {{ $t('container.setting') }} 】
            </el-button>
            <span v-if="!remote">{{ $t('container.startIn') }}</span>
        </el-card>
        <NoSuchService v-if="!isExist" name="Docker">
            <template v-if="remote" #default>{{ $t('cronjob.library.noSuchApp', ['Docker']) }}</template>
        </NoSuchService>
    </div>
</template>

<script lang="ts" setup>
import { useGlobalStore } from '@/composables/useGlobalStore';
import { computed, onMounted, ref } from 'vue';
import { loadDockerStatus } from '@/api/modules/container';
import NoSuchService from '@/components/layout-content/no-such-service.vue';
import { routerToName } from '@/utils/router';

const prop = defineProps({
    isHide: Boolean,
    node: String,
});

const { currentNode } = useGlobalStore();
const remote = computed(() => !!prop.node && prop.node !== currentNode.value);
const em = defineEmits(['error', 'search', 'mounted', 'update:is-active', 'update:is-exist', 'update:loading']);
const isActive = ref(true);
const isExist = ref(true);
const loadStatus = async () => {
    em('update:loading', true);
    await loadDockerStatus(prop.node)
        .then((res) => {
            isActive.value = res.data.isActive;
            isExist.value = res.data.isExist;
            em('update:loading', false);
            em('update:is-active', isActive.value);
            em('update:is-exist', isExist.value);
            em('search');
            em('mounted');
        })
        .catch(() => {
            em('error');
            em('update:loading', false);
            em('update:is-active', false);
            em('update:is-exist', false);
        });
};

const goSetting = async () => {
    routerToName('ContainerSetting');
};

onMounted(() => {
    loadStatus();
});
</script>
