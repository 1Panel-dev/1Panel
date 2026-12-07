<template>
    <DrawerPro
        v-model="terminalVisible"
        :header="$t('menu.terminal')"
        @close="handleClose"
        size="large"
        :autoClose="false"
        :fullScreen="true"
    >
        <template #content>
            <div class="terminal-container">
                <el-alert :closable="false" :title="$t('terminal.localConnJump')" type="info" />
                <Terminal class="terminal-content" ref="terminalRef"></Terminal>
                <div class="quick-command">
                    <el-cascader
                        v-model="quickCmd"
                        :options="commandTree"
                        @change="quickInput"
                        :show-all-levels="false"
                        class="w-full"
                        placeholder=" "
                        filterable
                    >
                        <template #prefix>{{ $t('terminal.quickCommand') }}</template>
                    </el-cascader>
                </div>
            </div>
        </template>
    </DrawerPro>
</template>

<script lang="ts" setup>
import { ref, nextTick } from 'vue';
import Terminal from '@/components/terminal/index.vue';
import { getCommandTree } from '@/api/modules/command';

const terminalVisible = ref(false);
const terminalRef = ref<InstanceType<typeof Terminal> | null>(null);

const quickCmd = ref<string[]>();
const commandTree = ref();

interface DialogProps {
    cwd: string;
    command: string;
}
const acceptParams = async (params: DialogProps): Promise<void> => {
    terminalVisible.value = true;
    loadCommandTree();
    await initTerm(params.cwd);
};

const initTerm = async (cwd: string) => {
    await nextTick();
    terminalRef.value!.acceptParams({
        endpoint: '/api/v2/hosts/terminal/local',
        args: `command=${encodeURIComponent(`clear && cd "${cwd}"`)}`,
        error: '',
        initCmd: '',
    });
};

const loadCommandTree = async () => {
    const res = await getCommandTree('command');
    commandTree.value = res.data || [];
};

async function quickInput(val: string[]) {
    if (!val?.length) {
        return;
    }
    terminalRef.value?.sendMsg(val[val.length - 1] + '\n');
    await nextTick();
    quickCmd.value = undefined;
}

const onClose = () => {
    terminalRef.value?.onClose();
};

function handleClose() {
    onClose();
    terminalVisible.value = false;
}

defineExpose({
    acceptParams,
});
</script>

<style scoped>
.terminal-container {
    display: flex;
    flex-direction: column;
    height: calc(100vh - 140px);
}

.terminal-content {
    flex: 1;
    overflow: hidden;
    margin-top: 8px;
}

.quick-command {
    flex-shrink: 0;
    margin-top: 1px;
}
</style>
