<template>
    <DrawerPro v-model="dialogVisible" :header="$t('terminal.addHost')" @close="handleClose" size="large">
        <el-form
            v-loading="!!loading"
            ref="hostRef"
            label-width="100px"
            label-position="top"
            :model="form"
            :rules="rules"
        >
            <el-alert
                v-if="form.isLocal"
                class="common-prompt"
                center
                :title="$t('terminal.connLocalErr')"
                :closable="false"
                type="warning"
            />
            <el-form-item :label="$t('terminal.ip')" prop="addr">
                <el-input @change="isOK = false" clearable v-model.trim="form.addr" />
            </el-form-item>
            <el-form-item :label="$t('commons.login.username')" prop="user">
                <el-input @change="isOK = false" clearable v-model="form.user" />
            </el-form-item>
            <el-form-item :label="$t('terminal.authMode')" prop="authMode">
                <el-radio-group @change="isOK = false" v-model="form.authMode">
                    <el-radio value="password">{{ $t('terminal.passwordMode') }}</el-radio>
                    <el-radio value="key">{{ $t('terminal.keyMode') }}</el-radio>
                    <el-radio v-if="!form.isLocal" value="passwordless">{{ $t('terminal.passwordless') }}</el-radio>
                </el-radio-group>
                <span v-if="form.authMode === 'passwordless' && !form.isLocal" class="input-help">
                    {{ $t('terminal.passwordlessSetupHelper') }}
                </span>
            </el-form-item>
            <PasswordlessAuth
                ref="passwordlessRef"
                v-if="form.authMode === 'passwordless' && !form.isLocal"
                :connection="form"
                @change="isOK = false"
            />
            <el-form-item :label="$t('commons.login.password')" v-if="form.authMode === 'password'" prop="password">
                <el-input @change="isOK = false" clearable show-password type="password" v-model="form.password" />
            </el-form-item>
            <el-form-item :label="$t('terminal.key')" v-if="form.authMode === 'key'" prop="privateKey">
                <el-input @change="isOK = false" clearable type="textarea" v-model="form.privateKey" />
            </el-form-item>
            <el-form-item :label="$t('terminal.keyPassword')" v-if="form.authMode === 'key'" prop="passPhrase">
                <el-input @change="isOK = false" type="password" show-password clearable v-model="form.passPhrase" />
            </el-form-item>
            <el-checkbox v-if="form.authMode !== 'passwordless'" clearable v-model.number="form.rememberPassword">
                {{ $t('terminal.rememberPassword') }}
            </el-checkbox>
            <el-form-item class="mt-2.5" :label="$t('commons.table.port')" prop="port">
                <el-input @change="isOK = false" clearable v-model.number="form.port" />
            </el-form-item>
            <el-form-item v-if="!form.isLocal" :label="$t('commons.table.group')" prop="groupID">
                <el-select filterable v-model="form.groupID" clearable style="width: 100%">
                    <el-option v-for="item in groupList" :key="item.id" :label="item.name" :value="item.id" />
                </el-select>
            </el-form-item>
            <el-form-item v-if="!form.isLocal" :label="$t('commons.table.title')" prop="name">
                <el-input clearable v-model="form.name" />
            </el-form-item>
            <el-form-item v-if="!form.isLocal" :label="$t('commons.table.description')" prop="description">
                <el-input clearable v-model="form.description" />
            </el-form-item>
        </el-form>
        <template #footer>
            <span class="dialog-footer">
                <el-button @click="dialogVisible = false">{{ $t('commons.button.cancel') }}</el-button>
                <el-button
                    :loading="loading === 'testConn'"
                    :disabled="!!loading"
                    @click="submitAddHost(hostRef, 'testConn')"
                >
                    {{ $t('terminal.testConn') }}
                </el-button>
                <el-button
                    type="primary"
                    :loading="loading === 'saveAndConn'"
                    :disabled="!isOK || !!loading"
                    @click="submitAddHost(hostRef, 'saveAndConn')"
                >
                    {{ $t('terminal.saveAndConn') }}
                </el-button>
            </span>
        </template>
    </DrawerPro>
</template>

<script setup lang="ts">
import PasswordlessAuth from '@/components/terminal/passwordless-auth.vue';
import { ElForm } from 'element-plus';
import { Host } from '@/api/interface/host';
import { Rules } from '@/global/form-rules';
import { addHost, editHost, testByInfo } from '@/api/modules/terminal';
import i18n from '@/lang';
import { reactive, ref } from 'vue';
import { MsgError, MsgSuccess } from '@/utils/message';
import { getAgentGroupList } from '@/api/modules/group';
import { useGlobalStore } from '@/composables/useGlobalStore';

const { currentNode } = useGlobalStore();
const targetNode = ref('local');

const dialogVisible = ref();
const isOK = ref(false);
type HostAction = 'testConn' | 'saveAndConn';
const loading = ref<HostAction>();
type FormInstance = InstanceType<typeof ElForm>;
const hostRef = ref<FormInstance>();
const passwordlessRef = ref<InstanceType<typeof PasswordlessAuth>>();

const groupList = ref();
const defaultGroup = ref();

let form = reactive<Host.HostOperate>({
    id: 0,
    name: '',
    groupID: 0,
    addr: '',
    port: 22,
    user: '',
    authMode: 'password',
    password: '',
    privateKey: '',
    passPhrase: '',
    rememberPassword: false,
    description: '',
    isLocal: false,
});

const rules = reactive({
    addr: [Rules.ipV4V6OrDomain],
    port: [Rules.requiredInput, Rules.port],
    user: [Rules.requiredInput],
    authMode: [Rules.requiredSelect],
    password: [Rules.requiredInput],
    privateKey: [Rules.requiredInput],
});

interface DialogProps {
    isLocal: boolean;
    nodeName?: string;
}
const acceptParams = (props: DialogProps) => {
    isOK.value = false;
    form.isLocal = props.isLocal;
    targetNode.value = props.isLocal ? props.nodeName || currentNode.value || 'local' : 'local';
    loadGroups();
    dialogVisible.value = true;
};

const handleClose = () => {
    dialogVisible.value = false;
};

const emit = defineEmits(['on-conn-terminal', 'on-new-local', 'load-host-tree']);

const loadGroups = async () => {
    const res = await getAgentGroupList('host', targetNode.value);
    groupList.value = res.data;
    for (const item of groupList.value) {
        if (item.isDefault) {
            defaultGroup.value = item.id;
            break;
        }
    }
    if (form.isLocal) {
        loadLocal();
    } else {
        setDefault();
    }
};
const loadLocal = async () => {
    form.id = 0;
    form.addr = '127.0.0.1';
    form.port = 22;
    form.user = 'root';
    form.authMode = 'password';
    form.password = '';
    form.privateKey = '';
    form.passPhrase = '';
    form.rememberPassword = false;
};

const setDefault = () => {
    form.id = 0;
    form.addr = '';
    form.name = '';
    form.groupID = defaultGroup.value;
    form.port = 22;
    form.user = '';
    form.authMode = 'password';
    form.password = '';
    form.privateKey = '';
    form.passPhrase = '';
    form.rememberPassword = false;
    form.description = '';
};

const submitAddHost = (formEl: FormInstance | undefined, ops: HostAction) => {
    if (!formEl) return;
    formEl.validate(async (valid) => {
        if (!valid || loading.value) return;
        loading.value = ops;
        switch (ops) {
            case 'testConn':
                isOK.value = false;
                await testByInfo({ ...form, ...passwordlessRef.value?.getAuthParams() }, targetNode.value)
                    .then((res) => {
                        if (res.data) {
                            isOK.value = true;
                            MsgSuccess(i18n.global.t('terminal.connTestOk'));
                        } else {
                            isOK.value = false;
                            MsgError(i18n.global.t('terminal.connTestFailed'));
                        }
                    })
                    .finally(() => {
                        loading.value = undefined;
                    });
                break;
            case 'saveAndConn':
                const params = { ...form, ...passwordlessRef.value?.getAuthParams() };
                let res;
                try {
                    if (form.id == 0) {
                        res = await addHost(params, targetNode.value);
                    } else {
                        res = await editHost(params);
                    }
                } finally {
                    loading.value = undefined;
                }
                dialogVisible.value = false;
                if (form.isLocal) {
                    emit('on-new-local', targetNode.value);
                    emit('load-host-tree');
                    return;
                }
                let title = res.data.user + '@' + res.data.addr + ':' + res.data.port;
                if (res.data.name.length !== 0) {
                    title = res.data.name + '-' + title;
                }
                emit('on-conn-terminal', title, res.data.id);
                emit('load-host-tree');
                break;
        }
    });
};

defineExpose({
    acceptParams,
});
</script>
