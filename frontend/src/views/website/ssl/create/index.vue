<template>
    <DrawerPro v-model="open" :header="$t('ssl.' + operate)" size="large" @close="handleClose">
        <el-form
            ref="sslForm"
            label-position="top"
            :model="ssl"
            label-width="100px"
            :rules="rules"
            :disabled="loading"
            v-loading="loading"
        >
            <el-form-item :label="$t('commons.table.type')" v-if="operate === 'create'">
                <el-radio-group v-model="certificateType" @change="changeCertificateType">
                    <el-radio-button value="acme">ACME</el-radio-button>
                    <el-radio-button value="selfSigned">{{ $t('ssl.selfSigned') }}</el-radio-button>
                </el-radio-group>
            </el-form-item>
            <el-form-item
                v-if="ssl.provider === 'selfSigned' && operate === 'create'"
                :label="$t('ssl.ca')"
                prop="caId"
            >
                <el-select v-model="ssl.caId" filterable :loading="caLoading">
                    <el-option v-for="ca in cas" :key="ca.id" :label="ca.name" :value="ca.id" />
                </el-select>
            </el-form-item>
            <el-form-item v-if="ssl.provider === 'selfSigned'" :label="$t('website.domain')" prop="domains">
                <el-input v-model="ssl.domains" type="textarea" :rows="4" :placeholder="$t('ssl.domainHelper')" />
            </el-form-item>
            <el-row v-else :gutter="20">
                <el-col :span="12">
                    <el-form-item :label="$t('website.primaryDomain')" prop="primaryDomain">
                        <el-input v-model.trim="ssl.primaryDomain"></el-input>
                    </el-form-item>
                </el-col>
                <el-col :span="12">
                    <el-form-item :label="$t('ssl.fromWebsite')">
                        <el-select v-model="websiteID" @change="changeWebsite">
                            <el-option
                                v-for="(site, key) in websites"
                                :key="key"
                                :value="site.id"
                                :label="site.primaryDomain"
                            ></el-option>
                        </el-select>
                    </el-form-item>
                </el-col>
            </el-row>
            <el-form-item :label="''" prop="isIP" v-if="ssl.provider !== 'selfSigned'">
                <el-checkbox v-model="ssl.isIP" :label="$t('ssl.isIP')" @change="changeIP" />
            </el-form-item>
            <el-form-item
                :label="$t('website.otherDomains')"
                prop="otherDomains"
                v-if="ssl.provider !== 'selfSigned' && !ssl.isIP"
            >
                <el-input type="textarea" :rows="3" v-model="ssl.otherDomains"></el-input>
            </el-form-item>
            <el-form-item :label="$t('website.remark')" prop="description">
                <el-input v-model="ssl.description"></el-input>
            </el-form-item>
            <el-form-item :label="$t('website.acmeAccount')" prop="acmeAccountId" v-if="ssl.provider != 'selfSigned'">
                <el-select v-model="ssl.acmeAccountId">
                    <el-option
                        v-for="(acme, index) in acmeAccounts"
                        :key="index"
                        :label="acme.email + ' [' + getAccountName(acme.type) + '] '"
                        :value="acme.id"
                        :disabled="ssl.isIP && acme.type !== 'letsencrypt'"
                    >
                        <el-row>
                            <el-col :span="20">
                                <span class="dns-name">{{ acme.email }}</span>
                            </el-col>
                            <el-col :span="4">
                                <span>
                                    <el-tag type="success">{{ getAccountName(acme.type) }}</el-tag>
                                </span>
                            </el-col>
                        </el-row>
                    </el-option>
                </el-select>
            </el-form-item>
            <el-form-item :label="$t('website.keyType')" prop="keyType">
                <el-select v-model="ssl.keyType" :disabled="operate == 'edit'">
                    <el-option
                        v-for="(keyType, index) in KeyTypes"
                        :key="index"
                        :label="keyType.label"
                        :value="keyType.value"
                    ></el-option>
                </el-select>
            </el-form-item>
            <el-form-item
                v-if="ssl.provider === 'selfSigned' && operate === 'create'"
                :label="$t('ssl.days')"
                prop="time"
            >
                <el-input type="number" v-model.number="ssl.time">
                    <template #append>
                        <el-select v-model="ssl.unit" style="width: 100px">
                            <el-option :label="$t('commons.units.day')" value="day" />
                            <el-option :label="$t('commons.units.year')" value="year" />
                        </el-select>
                    </template>
                </el-input>
            </el-form-item>
            <el-form-item :label="$t('website.provider')" prop="provider" v-if="ssl.provider != 'selfSigned'">
                <el-radio-group v-model="ssl.provider" @change="changeProvider()">
                    <el-radio value="dnsAccount" :disabled="ssl.isIP">{{ $t('website.dnsAccount') }}</el-radio>
                    <el-radio value="dnsManual" :disabled="ssl.isIP">{{ $t('website.dnsManual') }}</el-radio>
                    <el-radio value="http">HTTP</el-radio>
                </el-radio-group>
                <span class="input-help" v-if="ssl.provider === 'dnsManual'">
                    {{ $t('ssl.dnsMauanlHelper') }}
                </span>
                <span class="input-help ssl-http-helper" v-if="ssl.provider === 'http'">
                    {{ $t('ssl.httpHelper') }}
                </span>
            </el-form-item>
            <el-form-item :label="$t('website.dnsAccount')" prop="dnsAccountId" v-if="ssl.provider === 'dnsAccount'">
                <el-select v-model="ssl.dnsAccountId">
                    <el-option
                        v-for="(dns, index) in dnsAccounts"
                        :key="index"
                        :label="dns.name + ' [' + getDNSName(dns.type) + '] '"
                        :value="dns.id"
                    >
                        <el-row>
                            <el-col :span="20">
                                <span class="dns-name">{{ dns.name }}</span>
                            </el-col>
                            <el-col :span="4">
                                <span>
                                    <el-tag type="success">{{ getDNSName(dns.type) }}</el-tag>
                                </span>
                            </el-col>
                        </el-row>
                    </el-option>
                </el-select>
            </el-form-item>
            <el-form-item :label="''" prop="autoRenew" v-if="ssl.provider !== 'dnsManual'">
                <el-checkbox v-model="ssl.autoRenew" :label="$t('ssl.autoRenew')" />
            </el-form-item>
            <div v-if="ssl.provider != 'selfSigned'">
                <el-form-item :label="''" prop="disableCNAME">
                    <el-checkbox v-model="ssl.disableCNAME" :label="$t('ssl.disableCNAME')" />
                    <span class="input-help">
                        {{ $t('ssl.disableCNAMEHelper') }}
                    </span>
                </el-form-item>
                <el-form-item :label="''" prop="skipDNS">
                    <el-checkbox v-model="ssl.skipDNS" :label="$t('ssl.skipDNSCheck')" />
                    <span class="input-help">
                        {{ $t('ssl.skipDNSCheckHelper') }}
                    </span>
                </el-form-item>
                <el-form-item :label="$t('ssl.nameserver') + '1'" prop="nameserver1">
                    <el-input v-model.trim="ssl.nameserver1"></el-input>
                    <span class="input-help">
                        {{ $t('ssl.nameserverHelper') }}
                    </span>
                </el-form-item>
                <el-form-item :label="$t('ssl.nameserver') + '2'" prop="nameserver1">
                    <el-input v-model.trim="ssl.nameserver2"></el-input>
                    <span class="input-help">
                        {{ $t('ssl.nameserverHelper') }}
                    </span>
                </el-form-item>
            </div>
            <div v-if="ssl.provider !== 'selfSigned' || operate === 'create'">
                <el-form-item :label="''" prop="pushDir">
                    <el-checkbox v-model="ssl.pushDir" :label="$t('ssl.pushDir')" />
                </el-form-item>
                <el-form-item :label="$t('ssl.dir')" prop="dir" v-if="ssl.pushDir">
                    <el-button
                        icon="Folder"
                        class="mb-2"
                        @click="
                            fileRef.acceptParams({
                                path: ssl.dir.split('\n')[0],
                                dir: true,
                                multiple: true,
                                selectedPaths: ssl.dir.split('\n').filter(Boolean),
                            })
                        "
                    >
                        {{ $t('ssl.dir') }}
                    </el-button>
                    <el-input v-model.trim="ssl.dir" type="textarea" :rows="3" />
                    <span class="input-help">
                        {{ $t('ssl.pushDirHelper') }}
                    </span>
                </el-form-item>
                <el-form-item v-if="!isEnterprise || isAdminOrNodeAdmin" :label="''" prop="execShell">
                    <el-checkbox v-model="ssl.execShell" :label="$t('ssl.execShell')" />
                </el-form-item>
                <el-form-item
                    :label="$t('ssl.shell')"
                    prop="shell"
                    v-if="ssl.execShell && (!isEnterprise || isAdminOrNodeAdmin)"
                >
                    <el-input type="textarea" :rows="4" v-model="ssl.shell" />
                    <span class="input-help">
                        {{ $t('ssl.shellHelper') }}
                    </span>
                </el-form-item>
                <PushToNode
                    v-if="isMaster && isXpackOrEE"
                    :push-node="ssl.pushNode"
                    :nodes="ssl.pushNodes"
                    type="ssl"
                    @update:push-node="ssl.pushNode = $event"
                    @update:nodes="ssl.pushNodes = $event"
                />
            </div>
        </el-form>
        <template #footer>
            <span class="dialog-footer">
                <el-button @click="handleClose" :disabled="loading">{{ $t('commons.button.cancel') }}</el-button>
                <el-button
                    v-permission="'website_cert_manage'"
                    type="primary"
                    @click="submit(sslForm)"
                    :disabled="loading"
                >
                    {{ $t('commons.button.confirm') }}
                </el-button>
            </span>
        </template>
    </DrawerPro>
    <FileList ref="fileRef" @choose="getPath" />
</template>

<script lang="ts" setup>
import { Website } from '@/api/interface/website';
import {
    createSSL,
    listWebsites,
    searchAcmeAccount,
    searchDnsAccount,
    updateSSL,
    searchCAs,
    obtainSSLByCA,
} from '@/api/modules/website';
import { Rules, checkMaxLength, checkNumberRange } from '@/global/form-rules';
import FileList from '@/components/file-list/index.vue';
import i18n from '@/lang';
import { FormInstance } from 'element-plus';
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { MsgSuccess } from '@/utils/message';
import { KeyTypes } from '@/global/mimetype';
import { getDNSName, getAccountName } from '@/utils/ssl';
import { defineAsyncComponent } from 'vue';
import { useGlobalStore } from '@/composables/useGlobalStore';
const { isMaster, isXpackOrEE, isEnterprise, isAdminOrNodeAdmin } = useGlobalStore();

const PushToNode = defineAsyncComponent(async () => {
    const modules = import.meta.glob('@/xpack/views/ssl/index.vue');
    const loader = modules['/src/xpack/views/ssl/index.vue'];
    if (loader) {
        return ((await loader()) as any).default;
    }
    return { template: '<div></div>' };
});

const props = defineProps({
    id: {
        type: Number,
        default: 0,
    },
});

const id = computed(() => {
    return props.id;
});

const open = ref(false);
const fileRef = ref();
const loading = ref(false);
const dnsReq = reactive({
    page: 1,
    pageSize: 20,
});
const acmeReq = reactive({
    page: 1,
    pageSize: 20,
});
const dnsAccounts = ref<Website.DnsAccount[]>();
const acmeAccounts = ref<Website.AcmeAccount[]>();
const sslForm = ref<FormInstance>();
const websites = ref();
const certificateType = ref('acme');
const cas = ref<Website.CA[]>([]);
const caLoading = ref(false);
let caRequestVersion = 0;
const rules = computed(() => ({
    caId: [Rules.requiredSelectBusiness],
    time: [Rules.requiredInput, Rules.integerNumber, checkNumberRange(1, 10000)],
    domains: [Rules.requiredInput],
    primaryDomain: [Rules.requiredInput, Rules.domainOrIP],
    acmeAccountId: [Rules.requiredSelectBusiness],
    dnsAccountId: [Rules.requiredSelectBusiness],
    provider: [Rules.requiredInput],
    autoRenew: [Rules.requiredInput],
    keyType: [Rules.requiredInput],
    dir: [Rules.requiredInput],
    nameserver1: [Rules.ipv4],
    nameserver2: [Rules.ipv4],
    shell: [Rules.requiredInput],
    description: [checkMaxLength(128)],
    pushNodes: [Rules.requiredSelect],
}));
const websiteID = ref();

const initData = () => ({
    domains: '',
    caId: undefined as number | undefined,
    time: 10,
    unit: 'year',
    id: 0,
    primaryDomain: '',
    otherDomains: '',
    provider: 'dnsAccount',
    websiteId: 0,
    acmeAccountId: undefined,
    dnsAccountId: undefined,
    autoRenew: true,
    keyType: 'EC256',
    pushDir: false,
    dir: '',
    description: '',
    disableCNAME: false,
    skipDNS: false,
    nameserver1: '',
    nameserver2: '',
    execShell: false,
    shell: '',
    pushNode: false,
    pushNodes: [],
    nodes: '',
    isIP: false,
});

const ssl = ref(initData());
const operate = ref('create');
watch([() => ssl.value.acmeAccountId, acmeAccounts], () => {
    if (operate.value !== 'create' || ssl.value.provider === 'selfSigned') {
        return;
    }
    const account = acmeAccounts.value?.find((item) => item.id === ssl.value.acmeAccountId);
    if (account?.keyType) {
        ssl.value.keyType = account.keyType;
    }
});
const dnsResolve = ref<Website.DNSResolve[]>([]);
const em = defineEmits(['close', 'submit']);

const handleClose = () => {
    resetForm();
    open.value = false;
    em('close', false);
};
const resetForm = () => {
    sslForm.value?.resetFields();
    dnsResolve.value = [];
    ssl.value = initData();
    websiteID.value = undefined;
    certificateType.value = 'acme';
    cas.value = [];
    caRequestVersion++;
    caLoading.value = false;
};

const changeIP = () => {
    if (ssl.value.isIP) {
        ssl.value.provider = 'http';
        for (const acmeAccount of acmeAccounts.value!) {
            if (acmeAccount.type == 'letsencrypt') {
                ssl.value.acmeAccountId = acmeAccount.id;
                break;
            }
        }
    } else {
        ssl.value.provider = 'dnsAccount';
    }
};

const acceptParams = (op: string, websiteSSL?: Website.SSLDTO) => {
    operate.value = op;
    if (op == 'create') {
        resetForm();
    }
    if (op == 'edit' && websiteSSL) {
        ssl.value.acmeAccountId = websiteSSL.acmeAccountId;
        if (websiteSSL.dnsAccountId > 0) {
            ssl.value.dnsAccountId = websiteSSL.dnsAccountId;
        }
        ssl.value.primaryDomain = websiteSSL.primaryDomain;
        ssl.value.pushDir = websiteSSL.pushDir;
        ssl.value.dir = websiteSSL.dir;
        ssl.value.otherDomains = websiteSSL.domains?.replace(/,/g, '\n');
        ssl.value.autoRenew = websiteSSL.autoRenew;
        ssl.value.description = websiteSSL.description;
        ssl.value.id = websiteSSL.id;
        ssl.value.provider = websiteSSL.provider;
        ssl.value.domains = [websiteSSL.primaryDomain, ...(websiteSSL.domains || '').split(',')]
            .filter(Boolean)
            .join('\n');
        ssl.value.skipDNS = websiteSSL.skipDNS;
        ssl.value.disableCNAME = websiteSSL.disableCNAME;
        ssl.value.nameserver1 = websiteSSL.nameserver1;
        ssl.value.nameserver2 = websiteSSL.nameserver2;
        ssl.value.keyType = websiteSSL.keyType;
        ssl.value.execShell = websiteSSL.execShell;
        ssl.value.shell = websiteSSL.shell;
        ssl.value.pushNode = websiteSSL.pushNode;
        if (websiteSSL.nodes != '') {
            ssl.value.pushNodes = websiteSSL.nodes
                .split(',')
                .map((item) => item.trim())
                .filter((item) => item !== '');
        }
        ssl.value.isIP = websiteSSL.isIP;
    }
    ssl.value.websiteId = Number(id.value);
    getAcmeAccounts();
    getDnsAccounts();
    getwebsites();
    open.value = true;
};

const changeCertificateType = async () => {
    ssl.value.provider = certificateType.value === 'selfSigned' ? 'selfSigned' : 'dnsAccount';
    ssl.value.isIP = false;
    await nextTick();
    sslForm.value?.clearValidate();
    if (certificateType.value !== 'selfSigned' || cas.value.length || caLoading.value) return;
    caLoading.value = true;
    const requestVersion = ++caRequestVersion;
    try {
        const items: Website.CA[] = [];
        let page = 1;
        while (true) {
            const res = await searchCAs({ page, pageSize: 100 });
            if (requestVersion !== caRequestVersion) return;
            const batch = res.data.items || [];
            items.push(...batch);
            if (!batch.length || items.length >= res.data.total) break;
            page++;
        }
        if (!open.value) return;
        cas.value = items;
        ssl.value.caId = items[0]?.id;
    } finally {
        if (requestVersion === caRequestVersion) caLoading.value = false;
    }
};

const getPath = (dirs: string[]) => {
    ssl.value.dir = dirs.join('\n');
};

const getAcmeAccounts = async () => {
    const res = await searchAcmeAccount(acmeReq);
    acmeAccounts.value = res.data.items || [];
    if (acmeAccounts.value.length > 0 && ssl.value.acmeAccountId == undefined) {
        ssl.value.acmeAccountId = res.data.items[0].id;
    }
};

const getDnsAccounts = async () => {
    const res = await searchDnsAccount({ ...dnsReq, summaryOnly: true });
    dnsAccounts.value = res.data.items || [];
    if (dnsAccounts.value.length > 0 && ssl.value.dnsAccountId == undefined) {
        ssl.value.dnsAccountId = res.data.items[0].id;
    }
};

const changeProvider = () => {
    dnsResolve.value = [];
};

const getwebsites = async () => {
    const res = await listWebsites();
    websites.value = res.data;
};

const changeWebsite = () => {
    if (websiteID.value > 0) {
        const selectedWebsite = websites.value.find((website) => website.id == websiteID.value);

        if (selectedWebsite && selectedWebsite.domains && selectedWebsite.domains.length > 0) {
            const primaryDomain = selectedWebsite.domains[0].domain;
            const otherDomains = selectedWebsite.domains
                .slice(1)
                .map((domain) => domain.domain)
                .join('\n');

            ssl.value.primaryDomain = primaryDomain;
            ssl.value.otherDomains = otherDomains;
        }
    }
};

const submit = async (formEl: FormInstance | undefined) => {
    if (!formEl || loading.value) return;
    await formEl.validate((valid) => {
        if (!valid || loading.value) {
            return;
        }
        let nodes = '';
        if (ssl.value.pushNode) {
            nodes = ssl.value.pushNodes.join(',');
        }
        loading.value = true;
        if (operate.value == 'create') {
            ssl.value.nodes = nodes;
            if (ssl.value.provider === 'selfSigned') {
                obtainSSLByCA({
                    id: ssl.value.caId!,
                    domains: ssl.value.domains
                        .split('\n')
                        .map((domain) => domain.trim())
                        .filter(Boolean)
                        .join('\n'),
                    keyType: ssl.value.keyType,
                    time: ssl.value.time,
                    unit: ssl.value.unit,
                    autoRenew: ssl.value.autoRenew,
                    description: ssl.value.description,
                    pushDir: ssl.value.pushDir,
                    dir: ssl.value.dir,
                    execShell: ssl.value.execShell,
                    shell: ssl.value.shell,
                    pushNode: ssl.value.pushNode,
                    nodes,
                })
                    .then(() => {
                        handleClose();
                        MsgSuccess(i18n.global.t('commons.msg.createSuccess'));
                    })
                    .finally(() => {
                        loading.value = false;
                    });
                return;
            }
            createSSL(ssl.value)
                .then((res: any) => {
                    if (ssl.value.provider != 'dnsManual') {
                        em('submit', res.data.id);
                    }
                    handleClose();
                    MsgSuccess(i18n.global.t('commons.msg.createSuccess'));
                })
                .finally(() => {
                    loading.value = false;
                });
        }
        if (operate.value == 'edit') {
            if (ssl.value.provider === 'selfSigned') {
                const domains = ssl.value.domains
                    .split('\n')
                    .map((domain) => domain.trim())
                    .filter(Boolean);
                ssl.value.primaryDomain = domains[0];
                ssl.value.otherDomains = domains.slice(1).join('\n');
            }
            const sslUpdate = {
                id: ssl.value.id,
                primaryDomain: ssl.value.primaryDomain,
                otherDomains: ssl.value.otherDomains,
                acmeAccountId: ssl.value.acmeAccountId,
                dnsAccountId: ssl.value.dnsAccountId,
                autoRenew: ssl.value.autoRenew,
                keyType: ssl.value.keyType,
                pushDir: ssl.value.pushDir,
                dir: ssl.value.dir,
                description: ssl.value.description,
                provider: ssl.value.provider,
                disableCNAME: ssl.value.disableCNAME,
                skipDNS: ssl.value.skipDNS,
                nameserver1: ssl.value.nameserver1,
                nameserver2: ssl.value.nameserver2,
                execShell: ssl.value.execShell,
                shell: ssl.value.shell,
                pushNode: ssl.value.pushNode,
                nodes: nodes,
                isIP: ssl.value.isIP,
            };
            updateSSL(sslUpdate)
                .then(() => {
                    handleClose();
                    MsgSuccess(i18n.global.t('commons.msg.updateSuccess'));
                })
                .finally(() => {
                    loading.value = false;
                });
        }
    });
};

defineExpose({
    acceptParams,
});
</script>
<style lang="scss" scoped>
.dns-name {
    display: inline-block;
    max-width: 300px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    vertical-align: top;
}

.ssl-http-helper {
    color: var(--el-color-danger);
}
</style>
