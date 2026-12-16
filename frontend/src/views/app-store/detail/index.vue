<template>
    <DrawerPro v-model="open" :header="$t('app.detail')" @close="handleClose" size="large">
        <template #content>
            <div class="brief" v-loading="loadingApp">
                <div class="detail flex">
                    <div class="w-12 h-12 rounded p-1 shadow-md icon">
                        <el-avatar
                            :src="getAppIconUrl(app.key, currentNode, app.icon)"
                            alt="App Icon"
                            shape="square"
                            fit="contain"
                            class="!w-full !h-full rounded"
                        >
                            <SvgIcon iconName="p-appstore" />
                        </el-avatar>
                    </div>
                    <div class="ml-4">
                        <div class="name mb-2">
                            <span>{{ app.name }}</span>
                        </div>
                        <div class="description mb-4">
                            <span>
                                {{ app.description }}
                            </span>
                        </div>
                        <br />
                        <div v-if="!loadingApp && !loadingDetail && app.key" class="mb-2">
                            <el-alert
                                v-if="app.clusterOnly"
                                :title="$t('xpack.cluster.appStoreOnly')"
                                type="warning"
                                show-icon
                                :closable="false"
                            />
                            <el-alert
                                v-else-if="!installEnabled"
                                :title="$t('app.limitHelper')"
                                type="warning"
                                show-icon
                                :closable="false"
                            />
                        </div>
                        <el-button
                            v-if="canInstall"
                            round
                            v-permission
                            @click="openInstall"
                            type="primary"
                            class="brief-button"
                        >
                            {{ $t('commons.button.install') }}
                        </el-button>
                    </div>
                </div>
                <div v-if="!app.clusterOnly" class="descriptions">
                    <el-descriptions border size="large" direction="vertical">
                        <el-descriptions-item :label="$t('app.appOfficeWebsite')">
                            <el-link @click="toLink(app.website)">
                                {{ $t('app.link') }}
                                <el-icon class="ml-1.5"><Promotion /></el-icon>
                            </el-link>
                        </el-descriptions-item>
                        <el-descriptions-item :label="$t('app.github')">
                            <el-link @click="toLink(app.github)">
                                {{ $t('app.link') }}
                                <el-icon class="ml-1.5"><Promotion /></el-icon>
                            </el-link>
                        </el-descriptions-item>
                        <el-descriptions-item :label="$t('app.requireMemory')" v-if="memoryRequired > 0">
                            <span>{{ computeSizeFromMB(memoryRequired) }}</span>
                        </el-descriptions-item>
                        <el-descriptions-item :label="$t('app.supportedArchitectures')" v-if="architectures.length > 0">
                            <el-tag v-for="(arch, index) in architectures" :key="index" class="mx-1">
                                {{ arch }}
                            </el-tag>
                        </el-descriptions-item>
                    </el-descriptions>
                </div>
            </div>
            <MarkDownEditor :content="app.readMe" />
        </template>
    </DrawerPro>
    <Install ref="installRef" />
</template>

<script lang="ts" setup>
import MarkDownEditor from '@/components/mkdown-editor/index.vue';

import { getAppByKey, getAppDetail, getAppIconUrl } from '@/api/modules/app';
import { computed, ref } from 'vue';
import Install from './install/index.vue';
import { computeSizeFromMB } from '@/utils/size';
import { jumpToInstall, PANEL_MCP_APP_KEY } from '@/utils/app';
import { useGlobalStore } from '@/composables/useGlobalStore';
const { currentNode } = useGlobalStore();

const app = ref<any>({});
const appDetail = ref<any>({});
const loadingDetail = ref(false);
const loadingApp = ref(false);
const installRef = ref();
const open = ref(false);
const operate = ref();
const isPanelMCP = computed(() => app.value.key === PANEL_MCP_APP_KEY);
const metadata = computed(() => (isPanelMCP.value ? app.value : appDetail.value));
const memoryRequired = computed(() => metadata.value.memoryRequired || 0);
const architectures = computed<string[]>(() => metadata.value.architectures?.split(',').filter(Boolean) || []);
const installEnabled = computed(() => (isPanelMCP.value ? app.value.status !== 'TakeDown' : appDetail.value.enable));
const canInstall = computed(() => operate.value === 'install' && !app.value.clusterOnly && installEnabled.value);
let requestID = 0;

const acceptParams = async (key: string, op: string) => {
    const request = ++requestID;
    app.value = {};
    appDetail.value = {};
    loadingDetail.value = false;
    operate.value = op;
    open.value = true;
    loadingApp.value = true;
    try {
        const res = await getAppByKey(key);
        if (request !== requestID) return;
        app.value = res.data;
    } finally {
        if (request === requestID) loadingApp.value = false;
    }
    const version = app.value.versions?.[0];
    if (app.value.clusterOnly || isPanelMCP.value || !version) return;
    loadingDetail.value = true;
    try {
        const res = await getAppDetail(app.value.id, version, 'app');
        if (request === requestID) appDetail.value = res.data;
    } finally {
        if (request === requestID) loadingDetail.value = false;
    }
};

const handleClose = () => {
    requestID++;
    open.value = false;
};

const toLink = (link: string) => {
    window.open(link, '_blank');
};

const openInstall = () => {
    if (!canInstall.value) return;
    if (!jumpToInstall(app.value.type, app.value.key)) {
        const params = {
            app: app.value,
        };
        installRef.value.acceptParams(params);
        handleClose();
    }
};

defineExpose({
    acceptParams,
});
</script>

<style scoped lang="scss">
.brief {
    .name {
        span {
            font-weight: 500;
            font-size: 18px;
            color: var(--el-text-color-regular);
        }
    }

    .description {
        margin-top: 10px;
        span {
            font-size: 14px;
            color: var(--el-text-color-regular);
        }
    }

    .icon {
        flex-shrink: 0;
        width: 180px;
        height: 180px;
        background-color: #ffffff;
    }

    .version {
        margin-top: 10px;
    }

    .descriptions {
        margin-top: 20px;
    }
}
:deep(.md-editor-dark) {
    background-color: var(--panel-main-bg-color-9);
}
</style>
