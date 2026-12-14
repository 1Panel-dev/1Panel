<template>
    <LayoutContent>
        <template #title>
            <div class="settings-heading">
                <h2>{{ $t('app.storeSettings.title') }}</h2>
                <span v-if="!switchStates.includes(undefined)">
                    {{ $t('app.storeSettings.enabled', [switchStates.filter(Boolean).length, switchStates.length]) }}
                </span>
            </div>
        </template>
        <template #main>
            <div v-loading="loading" class="settings-container">
                <div class="settings-grid">
                    <section v-for="group in groups" :key="group.key" class="settings-group">
                        <h3>
                            <el-icon><component :is="group.icon" /></el-icon>
                            {{ $t('app.storeSettings.' + group.key) }}
                        </h3>
                        <SettingRow
                            v-for="item in group.switches"
                            :key="item.key"
                            :label="$t('app.' + item.key)"
                            :description="$t('app.storeSettings.' + item.key)"
                            v-slot="{ id }"
                        >
                            <el-switch
                                :id="id"
                                v-permission
                                v-model="config[item.key]"
                                active-value="Enable"
                                inactive-value="Disable"
                                :loading="loading"
                                @change="updateConfig(item.scope, config[item.key])"
                            />
                        </SettingRow>
                        <LocalSyncSetting
                            v-if="group.key === 'install' && isXpackOrEE && isMaster"
                            ref="localSyncRef"
                        />
                        <template v-if="group.key === 'repository'">
                            <CustomSetting v-if="isXpackOrEE" ref="repositoryRef" />
                            <p v-else class="license-help">
                                {{ $t('xpack.customApp.licenseHelper') }}
                                <el-link @click="toUpload" type="primary">{{ $t('license.levelUpPro') }}</el-link>
                            </p>
                        </template>
                    </section>
                </div>
            </div>
        </template>
    </LayoutContent>
    <LicenseImport ref="licenseRef" />
</template>

<script setup lang="ts">
import { getCurrentNodeCustomAppConfig } from '@/api/modules/app';
import { getAppStoreConfig, updateAppStoreConfig } from '@/api/modules/setting';
import { Box, Connection, Delete, Upload } from '@element-plus/icons-vue';
import SettingRow from './setting-row.vue';
import { MsgSuccess } from '@/utils/message';
import i18n from '@/lang';
import { defineAsyncComponent } from 'vue';
import { loadOptionalComponent } from '@/extensions/optional';
import { useGlobalStore } from '@/composables/useGlobalStore';
const { isXpackOrEE, isMaster } = useGlobalStore();

const CustomSetting = defineAsyncComponent(() => loadOptionalComponent('/src/xpack/views/appstore/index.vue'));

const LocalSyncSetting = defineAsyncComponent(() => loadOptionalComponent('/src/xpack/views/appstore/local-sync.vue'));
const groups = [
    {
        key: 'upgrade',
        icon: Upload,
        switches: [
            { key: 'upgradeBackup', scope: 'UpgradeBackup' },
            { key: 'upgradeDeleteImage', scope: 'UpgradeDeleteImage' },
        ],
    },
    {
        key: 'uninstall',
        icon: Delete,
        switches: [
            { key: 'uninstallDeleteBackup', scope: 'UninstallDeleteBackup' },
            { key: 'uninstallDeleteImage', scope: 'UninstallDeleteImage' },
        ],
    },
    { key: 'install', icon: Connection, switches: [{ key: 'installAllowPort', scope: 'InstallAllowPort' }] },
    { key: 'repository', icon: Box, switches: [] },
] as const;
const config = ref({
    uninstallDeleteImage: '',
    uninstallDeleteBackup: '',
    upgradeBackup: '',
    upgradeDeleteImage: '',
    installAllowPort: '',
});
const loading = ref(false);
const localSyncRef = ref<{ enabled?: boolean }[]>([]);
const repositoryRef = ref<{ states: (boolean | undefined)[] }[]>([]);
const switchStates = computed(() => {
    const states: (boolean | undefined)[] = groups.flatMap((group) =>
        group.switches.map(({ key }) => (config.value[key] ? config.value[key] === 'Enable' : undefined)),
    );
    if (isXpackOrEE.value) {
        if (isMaster.value) states.push(localSyncRef.value[0]?.enabled);
        states.push(...(repositoryRef.value[0]?.states ?? [undefined, undefined]));
    }
    return states;
});
const useCustomApp = ref(false);
const isInitializing = ref(true);
const licenseRef = ref();

const search = async () => {
    loading.value = true;
    try {
        const res = await getAppStoreConfig();
        if (res && res.data) {
            isInitializing.value = true;
            config.value = res.data;
            setTimeout(() => {
                isInitializing.value = false;
            }, 0);
        }
    } catch (error) {
    } finally {
        loading.value = false;
    }
};

const toUpload = () => {
    licenseRef.value.acceptParams();
};

const getNodeConfig = async () => {
    if (isXpackOrEE.value) {
        return;
    }
    const res = await getCurrentNodeCustomAppConfig();
    if (res && res.data) {
        useCustomApp.value = res.data.status === 'enable';
    }
};

const updateConfig = async (scope: string, value: string) => {
    if (isInitializing.value) {
        return;
    }
    loading.value = true;
    try {
        const req = {
            scope: scope,
            status: value,
        };
        await updateAppStoreConfig(req);
        MsgSuccess(i18n.global.t('commons.msg.updateSuccess'));
        search();
    } catch (error) {
    } finally {
        loading.value = false;
    }
};

onMounted(() => {
    search();
    getNodeConfig();
});
</script>

<style scoped>
.settings-heading,
.settings-group h3 {
    display: flex;
    align-items: center;
    gap: 10px;
}
.settings-heading {
    justify-content: space-between;
    flex-wrap: wrap;
}
.settings-heading h2 {
    margin: 0;
    font-size: 20px;
    font-weight: 600;
}
.settings-heading span,
.license-help {
    font-size: 13px;
    color: var(--el-text-color-secondary);
}
.settings-container {
    container-type: inline-size;
}
.settings-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 16px;
}
@container (max-width: 640px) {
    .settings-grid {
        grid-template-columns: minmax(0, 1fr);
    }
}
.settings-group {
    padding: 0 18px;
    border: 1px solid var(--el-border-color-light);
    border-radius: 8px;
    background: var(--el-bg-color);
}
.settings-group h3 {
    margin: 0;
    padding: 14px 0;
    border-bottom: 1px solid var(--el-border-color-lighter);
    font-size: 16px;
    font-weight: 600;
}
.settings-group h3 .el-icon {
    width: 28px;
    height: 28px;
    border-radius: 6px;
    color: var(--el-color-primary);
    background: var(--el-color-primary-light-9);
}
</style>
