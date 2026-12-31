<template>
    <DrawerPro v-model="open" :header="$t('commons.button.' + mode)" size="large" @close="handleClose">
        <el-form v-loading="loading" ref="recordForm" label-position="top" :model="record" :rules="rules">
            <el-form-item :label="$t('commons.table.type')" prop="type">
                <el-select v-model="record.type" :disabled="record.deleteProtected">
                    <el-option v-for="t in recordTypes" :key="t" :label="t" :value="t"></el-option>
                </el-select>
            </el-form-item>
            <el-form-item :label="$t('website.dnsRecordHost')" prop="name">
                <el-input v-model.trim="record.name" :disabled="record.deleteProtected" />
                <span class="input-help">{{ $t('website.dnsRecordHostHelper') }}</span>
            </el-form-item>
            <el-form-item :label="$t('website.dnsRecordValue')" prop="value">
                <div class="flex w-full gap-2">
                    <el-input class="flex-1" v-model.trim="record.value" :type="multiValue ? 'textarea' : 'text'" />
                    <el-button v-if="['A', 'AAAA'].includes(record.type)" :loading="ipLoading" @click="useServerIP">
                        {{ $t('website.dnsRecordUseIP') }}
                    </el-button>
                    <el-tooltip
                        v-if="['A', 'AAAA'].includes(record.type)"
                        :content="$t('website.dnsRecordUseIPTip')"
                        placement="top"
                    >
                        <el-icon
                            class="cursor-pointer self-center"
                            tabindex="0"
                            :aria-label="$t('website.dnsRecordUseIPTip')"
                        >
                            <QuestionFilled />
                        </el-icon>
                    </el-tooltip>
                </div>
                <span class="input-help" v-if="multiValue">
                    {{
                        $t(multiValueMX ? 'website.dnsRecordMxHelper' : 'website.dnsRecordValueHelper', [
                            accountType === 'HuaweiCloud' ? $t('website.huaweicloud') : 'Route 53',
                        ])
                    }}
                </span>
            </el-form-item>
            <el-form-item :label="$t('website.dnsRecordTTL')" prop="ttl">
                <el-input-number v-model="record.ttl" :min="accountType === 'HuaweiCloud' ? 1 : 0" :max="2147483647" />
                <span class="input-help" v-if="accountType === 'CloudFlare'">
                    {{ $t('website.dnsRecordCfTTLHelper') }}
                </span>
            </el-form-item>
            <el-form-item
                :label="$t('website.dnsRecordPriority')"
                prop="priority"
                v-if="record.type === 'MX' && !multiValueMX"
            >
                <el-input-number v-model="record.priority" :min="0" :max="65535" />
            </el-form-item>
            <el-form-item :label="$t('website.dnsRecordProxied')" prop="proxied" v-if="canProxy">
                <el-switch v-model="record.proxied" />
            </el-form-item>
            <el-form-item :label="$t('website.dnsRecordRemark')" prop="remark" v-if="accountType === 'CloudFlare'">
                <el-input v-model.trim="record.remark">
                    <template #append>{{ commentLength(record.remark) }} / {{ commentLimit }}</template>
                </el-input>
            </el-form-item>
            <el-alert
                v-if="wasProxied && !canProxy"
                type="info"
                :closable="false"
                :title="$t('website.dnsRecordProxyChange')"
            />
        </el-form>
        <template #footer>
            <span class="dialog-footer">
                <el-button @click="handleClose" :disabled="loading">{{ $t('commons.button.cancel') }}</el-button>
                <el-button v-permission type="primary" @click="submit(recordForm)" :disabled="loading">
                    {{ $t('commons.button.confirm') }}
                </el-button>
            </span>
        </template>
    </DrawerPro>
</template>

<script lang="ts" setup>
import { createDnsRecord, updateDnsRecord } from '@/api/modules/website';
import { Website } from '@/api/interface/website';
import { Rules } from '@/global/form-rules';
import i18n from '@/lang';
import { MsgError, MsgSuccess, MsgWarning } from '@/utils/message';
import { getAgentSettingInfo, getDetectedSystemIP } from '@/api/modules/setting';
import { checkIp, checkIpV6 } from '@/utils/validate';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { QuestionFilled } from '@element-plus/icons-vue';
import { FormInstance, FormRules } from 'element-plus';
import { computed, ref } from 'vue';
import { commentLength, isPrivateIPAddress, validMultiValueMX } from '../validation';

interface RecordProps {
    mode: string;
    accountId: number;
    accountType: string;
    zone: Website.DnsZone;
    form?: Website.DnsRecord;
}

const commonTypes = ['A', 'AAAA', 'CNAME', 'TXT', 'MX', 'NS'];
const recordTypes = computed(() =>
    accountType.value === 'HuaweiCloud' ? [...commonTypes, 'SRV', 'CAA'] : commonTypes,
);
const open = ref(false);
const loading = ref(false);
const mode = ref('create');
const accountId = ref(0);
const accountType = ref('');
const zoneId = ref('');
const zoneName = ref('');
const recordForm = ref<FormInstance>();
const wasProxied = ref(false);
const commentLimit = ref(500);

const emptyRecord = (): Website.DnsRecord => ({
    id: '',
    name: '',
    type: 'A',
    value: '',
    ttl: 600,
    priority: 10,
    proxied: false,
    remark: '',
});
const record = ref<Website.DnsRecord>(emptyRecord());
const multiValue = computed(() => ['AWSRoute53', 'HuaweiCloud'].includes(accountType.value));
const multiValueMX = computed(() => multiValue.value && record.value.type === 'MX');
const canProxy = computed(
    () => accountType.value === 'CloudFlare' && ['A', 'AAAA', 'CNAME'].includes(record.value.type),
);
const rules: FormRules = {
    type: [Rules.requiredSelect],
    name: [Rules.requiredInput],
    value: [
        Rules.requiredInput,
        {
            validator: (_rule, value, done) => {
                if (multiValueMX.value && !validMultiValueMX(value))
                    return done(new Error(i18n.global.t('website.dnsRecordMxHelper')));
                done();
            },
            trigger: 'blur',
        },
    ],
    remark: [
        {
            validator: (_rule, value, done) => {
                if (commentLength(value) > commentLimit.value)
                    return done(new Error(i18n.global.t('commons.rule.maxLength', [commentLimit.value])));
                done();
            },
            trigger: 'change',
        },
    ],
};
const em = defineEmits(['saved']);

const { currentNodeAddr } = useGlobalStore();
const ipLoading = ref(false);

const isLoopbackAddr = (addr: string): boolean => {
    const value = addr
        .trim()
        .toLowerCase()
        .replace(/^\[(.*)\]$/, '$1');
    return value === 'localhost' || value === '::1' || (!checkIp(value) && value.startsWith('127.'));
};

const useServerIP = async () => {
    ipLoading.value = true;
    try {
        const res = await getAgentSettingInfo();
        let ip = res.data.systemIP;
        if (!ip && currentNodeAddr.value && !isLoopbackAddr(currentNodeAddr.value)) {
            ip = currentNodeAddr.value;
        }
        if (!ip) {
            ip = (await getDetectedSystemIP()).data || '';
        }
        if (!ip) {
            MsgError(i18n.global.t('website.dnsRecordUseIPEmpty'));
            return;
        }
        const isV4 = !checkIp(ip);
        const isV6 = !checkIpV6(ip);
        if ((record.value.type === 'A' && !isV4) || (record.value.type === 'AAAA' && !isV6)) {
            MsgError(i18n.global.t('website.dnsRecordUseIPMismatch', [ip]));
            return;
        }
        if (isPrivateIPAddress(ip)) {
            MsgWarning(i18n.global.t('website.dnsRecordUseIPPrivate', [ip]));
        }
        if (accountType.value === 'HuaweiCloud' && record.value.value) {
            record.value.value = [...new Set([...record.value.value.split('\n'), ip])].join('\n');
        } else {
            record.value.value = ip;
        }
        recordForm.value?.clearValidate('value');
    } finally {
        ipLoading.value = false;
    }
};

const handleClose = () => {
    recordForm.value?.resetFields();
    record.value = emptyRecord();
    open.value = false;
};

const acceptParams = (props: RecordProps) => {
    record.value = emptyRecord();
    mode.value = props.mode;
    accountId.value = props.accountId;
    accountType.value = props.accountType;
    zoneId.value = props.zone.id;
    zoneName.value = props.zone.name;
    commentLimit.value = props.zone.commentLimit || 500;
    wasProxied.value = props.accountType === 'CloudFlare' && props.mode === 'edit' && !!props.form?.proxied;
    if (props.mode === 'edit' && props.form) {
        record.value = { ...props.form };
    } else if (props.accountType === 'CloudFlare') {
        record.value.ttl = 1;
    }
    open.value = true;
};

const submit = async (formEl: FormInstance | undefined) => {
    if (!formEl || loading.value) return;
    loading.value = true;
    try {
        if (!(await formEl.validate().catch(() => false))) return;
        const req: Website.DnsRecordOperate = {
            ...record.value,
            accountId: accountId.value,
            zoneId: zoneId.value,
            zoneName: zoneName.value,
        };
        const save = mode.value === 'edit' ? updateDnsRecord : createDnsRecord;
        await save(req);
        MsgSuccess(i18n.global.t(mode.value === 'edit' ? 'commons.msg.updateSuccess' : 'commons.msg.createSuccess'));
        handleClose();
        em('saved');
    } finally {
        loading.value = false;
    }
};

defineExpose({
    acceptParams,
});
</script>
