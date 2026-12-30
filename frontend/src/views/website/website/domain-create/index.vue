<template>
    <div>
        <el-row
            class="domain-create-row"
            :class="{ 'with-firewall': showFirewall }"
            :gutter="22"
            v-for="(domain, index) of create.domains"
            :key="index"
        >
            <el-col class="domain-create-field domain-create-domain" :span="6" :xs="24">
                <el-form-item
                    :label="index == 0 ? $t('website.domain') : ''"
                    :prop="`domains.${index}.domain`"
                    :rules="rules.domain"
                >
                    <el-input
                        type="string"
                        v-model="create.domains[index].domain"
                        :placeholder="index > 0 ? $t('website.domain') : ''"
                        @blur="handleDomainBlur(index)"
                    ></el-input>
                    <span class="input-help" v-if="domainWarnings[index]">{{ $t('website.domainNotFQDN') }}</span>
                </el-form-item>
            </el-col>
            <el-col class="domain-create-field domain-create-host" :span="6" :xs="24">
                <el-form-item :label="index == 0 ? $t('toolbox.device.hostname') : ''">
                    <el-input
                        type="string"
                        :model-value="create.domains[index].host"
                        :placeholder="index > 0 ? $t('toolbox.device.hostname') : ''"
                        disabled
                    ></el-input>
                </el-form-item>
            </el-col>
            <el-col class="domain-create-field domain-create-port" :span="4" :xs="12">
                <el-form-item
                    :label="index == 0 ? $t('commons.table.port') : ''"
                    :prop="`domains.${index}.port`"
                    :rules="rules.port"
                >
                    <el-input type="number" v-model.number="domain.port" @input="onPortInput(domain)"></el-input>
                </el-form-item>
            </el-col>
            <el-col v-if="showFirewall" class="domain-create-field" :span="3">
                <el-form-item :label="index == 0 ? $t('website.allowFirewall') : ''">
                    <el-tooltip :content="$t('website.allowFirewallHelp')" placement="top">
                        <el-checkbox v-model="domain.allowFirewall" :aria-label="$t('website.allowFirewall')" />
                    </el-tooltip>
                </el-form-item>
            </el-col>
            <el-col class="domain-create-field domain-create-ssl" :span="2" :xs="6">
                <el-form-item :label="index == 0 ? 'SSL' : ''" :prop="`domains.${index}.ssl`">
                    <el-checkbox
                        class="domain-create-ssl-control"
                        v-model="create.domains[index].ssl"
                        :disabled="create.domains[index].port == 80"
                    ></el-checkbox>
                </el-form-item>
            </el-col>
            <el-col
                class="domain-create-field domain-create-operation"
                :span="showFirewall ? 3 : 4"
                :xs="6"
                v-if="index == 0"
            >
                <el-form-item :label="$t('commons.table.operate')">
                    <el-button v-permission :aria-label="$t('commons.button.add')" @click="addDomain">
                        <el-icon><Plus /></el-icon>
                    </el-button>
                </el-form-item>
            </el-col>
            <el-col class="domain-create-field domain-create-operation" :span="showFirewall ? 3 : 4" :xs="6" v-else>
                <el-form-item>
                    <el-button v-permission :aria-label="$t('commons.button.delete')" @click="removeDomain(index)">
                        <el-icon><Delete /></el-icon>
                    </el-button>
                </el-form-item>
            </el-col>
        </el-row>
        <el-button v-permission @click="openBatchDialog" type="primary" plain>
            {{ $t('website.batchInput') }}
        </el-button>

        <DialogPro v-model="batchDialogVisible" :title="$t('website.batchAdd')" size="large">
            <el-input
                type="textarea"
                :rows="8"
                v-model="create.domainStr"
                :placeholder="$t('website.domainBatchHelper')"
            ></el-input>
            <template #footer>
                <el-button @click="batchDialogVisible = false">{{ $t('commons.button.cancel') }}</el-button>
                <el-button v-permission type="primary" @click="saveBatchInput" :disabled="create.domainStr == ''">
                    {{ $t('commons.button.confirm') }}
                </el-button>
            </template>
        </DialogPro>
    </div>
</template>

<script lang="ts" setup>
import { checkAppInstalled } from '@/api/modules/app';
import { Rules, checkNumberRange } from '@/global/form-rules';
import { MsgError } from '@/utils/message';
import { useFormItem } from 'element-plus';
import { toASCII } from 'punycode';
import { computed, ref, onMounted, nextTick, toRaw, watch } from 'vue';
import { useI18n } from 'vue-i18n';

const i18n = useI18n();

const props = defineProps({
    showFirewall: Boolean,
    form: {
        type: Object,
        default: function () {
            return {};
        },
    },
});

const emit = defineEmits(['gengerate', 'domain-blur']);

const ipv4Regex = /^(?:(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)\.){3}(?:25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)$/;

const ipv6Regex =
    /^(?:(?:[0-9a-fA-F]{1,4}:){7}[0-9a-fA-F]{1,4}|(?:[0-9a-fA-F]{1,4}:){1,7}:|(?:[0-9a-fA-F]{1,4}:){1,6}:[0-9a-fA-F]{1,4}|(?:[0-9a-fA-F]{1,4}:){1,5}(?::[0-9a-fA-F]{1,4}){1,2}|(?:[0-9a-fA-F]{1,4}:){1,4}(?::[0-9a-fA-F]{1,4}){1,3}|(?:[0-9a-fA-F]{1,4}:){1,3}(?::[0-9a-fA-F]{1,4}){1,4}|(?:[0-9a-fA-F]{1,4}:){1,2}(?::[0-9a-fA-F]{1,4}){1,5}|[0-9a-fA-F]{1,4}:(?:(?::[0-9a-fA-F]{1,4}){1,6})|:(?:(?::[0-9a-fA-F]{1,4}){1,7}|:)|fe80:(?::[0-9a-fA-F]{0,4}){0,4}%[0-9a-zA-Z]{1,}|::(?:ffff(?::0{1,4}){0,1}:){0,1}(?:(?:25[0-5]|(?:2[0-4]|1{0,1}[0-9]){0,1}[0-9])\.){3}(?:25[0-5]|(?:2[0-4]|1{0,1}[0-9]){0,1}[0-9])|(?:[0-9a-fA-F]{1,4}:){1,4}:(?:(?:25[0-5]|(?:2[0-4]|1{0,1}[0-9]){0,1}[0-9])\.){3}(?:25[0-5]|(?:2[0-4]|1{0,1}[0-9]){0,1}[0-9]))$/;

const singleDomainRegex = /^(?:\*|[\w\u4e00-\u9fa5-]{1,63})(?:\.(?:\*|[\w\u4e00-\u9fa5-]{1,63}))*$/;
const FQDNDomainRegex =
    /^(?:\*\.)?(?:[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,63}(?::(6553[0-5]|655[0-2]\d|65[0-4]\d{2}|6[0-4]\d{3}|[1-5]?\d{1,4}))?$/;

const isIPv4 = (str: string): boolean => {
    return ipv4Regex.test(str);
};

const isIPv6 = (str: string): boolean => {
    const cleanStr = str.replace(/^\[|\]$/g, '');
    return ipv6Regex.test(cleanStr);
};

const isFQDN = (domain: string): boolean => {
    if (!domain) return true;
    return FQDNDomainRegex.test(domain);
};

function toPunycode(hostname: string): string {
    try {
        if (isIPv4(hostname) || isIPv6(hostname.replace(/^\[|\]$/g, ''))) {
            return hostname;
        }

        const convertLabels = (value: string): string => {
            return value
                .split('.')
                .map((label) => (label === '*' || label === '' ? label : toASCII(label)))
                .join('.');
        };

        if (hostname.startsWith('*.')) {
            const domainPart = hostname.substring(2);
            return `*.${convertLabels(domainPart)}`;
        }
        if (hostname.endsWith('.*')) {
            const domainPart = hostname.slice(0, -2);
            return `${convertLabels(domainPart)}.*`;
        }
        return convertLabels(hostname);
    } catch {
        return hostname;
    }
}

const handleDomainBlur = (index: number) => {
    const originalDomain = create.value.domains[index].domain;
    if (!originalDomain) {
        create.value.domains[index].host = '';
        domainWarnings.value[index] = false;
        emit('domain-blur', index);
        return;
    }

    const cleanDomain = originalDomain.replace(/^\[|\]$/g, '');
    if (isIPv4(cleanDomain) || isIPv6(cleanDomain)) {
        create.value.domains[index].host = originalDomain;
        create.value.domains[index].domain = originalDomain;
        domainWarnings.value[index] = false;
        emit('domain-blur', index);
        return;
    }

    let singleRegexChecked = singleDomainRegex.test(originalDomain);
    if (!singleRegexChecked) {
        domainWarnings.value[index] = false;
        emit('domain-blur', index);
        return;
    }

    const punycoded = toPunycode(originalDomain);
    if (punycoded !== originalDomain) {
        create.value.domains[index].host = originalDomain;
        create.value.domains[index].domain = punycoded;
    } else {
        create.value.domains[index].host = originalDomain;
    }

    if (singleRegexChecked) {
        domainWarnings.value[index] = !isFQDN(create.value.domains[index].domain);
    } else {
        domainWarnings.value[index] = false;
    }
    emit('domain-blur', index);
};

const validateSingleDomain = (rule: { field: string }, value: string, callback: (error?: Error) => void) => {
    if (!value) {
        return callback();
    }

    const cleanValue = value.replace(/^\[|\]$/g, '');

    if (!isIPv4(cleanValue) && !isIPv6(cleanValue) && !singleDomainRegex.test(value)) {
        return callback(new Error(i18n.t('website.domainInvalid')));
    }

    const conflict = conflicts.value[Number(rule.field.split('.')[1])];
    if (conflict) {
        return callback(new Error(i18n.t('website.domainOptionsConflict', [conflict])));
    }
    callback();
};

const rules = ref({
    port: [Rules.requiredInput, Rules.paramPort, checkNumberRange(1, 65535)],
    domain: [Rules.requiredInput, { validator: validateSingleDomain, trigger: 'blur' }],
    domains: {
        type: Array,
    },
});
const defaultPort = ref(80);
const batchDialogVisible = ref(false);
const domainWarnings = ref<boolean[]>([]);

const initDomain = () => ({
    domain: '',
    host: '',
    port: defaultPort.value,
    ssl: false,
    allowFirewall: false,
});
const create = ref({
    websiteID: 0,
    domains: [initDomain()],
    domainStr: '',
});

const explicitPorts = new WeakSet<object>();
const onPortInput = (row: ReturnType<typeof initDomain>) => {
    explicitPorts.add(toRaw(row));
    row.allowFirewall = false;
    if (row.port === 80) row.ssl = false;
};

const domainToString = ({ domain, port }: { domain: string; port: number }): string => {
    if (!domain || !port) return domain;
    const host = domain.replace(/^\[|\]$/g, '');
    return isIPv6(host) ? `[${host}]:${port}` : `${domain}:${port}`;
};

const bindingKey = (row: { domain: string; port: number }) => domainToString(row).toLowerCase();

// A null entry marks conflicting choices. Never pick one row's settings implicitly.
const bindings = computed(() => {
    const entries = new Map<string, ReturnType<typeof initDomain> | null>();
    for (const row of create.value.domains) {
        if (!row.domain || !row.port) continue;
        const key = bindingKey(row);
        const previous = entries.get(key);
        if (previous === undefined) {
            entries.set(key, row);
        } else if (previous && (previous.ssl !== row.ssl || previous.allowFirewall !== row.allowFirewall)) {
            entries.set(key, null);
        }
    }
    return entries;
});

const { form } = useFormItem();
const conflicts = computed(() =>
    create.value.domains.map((row) => {
        const key = bindingKey(row);
        return bindings.value.get(key) === null ? key : undefined;
    }),
);

// Changing one row can also resolve the error on its duplicate.
watch(
    conflicts,
    (current, previous) => {
        const fields = current.flatMap((key, index) => (key !== previous[index] ? [`domains.${index}.domain`] : []));
        if (fields.length) form?.validateField(fields, () => {});
    },
    { flush: 'post' },
);

const stringToDomain = (line: string) => {
    const str = line.trim();
    let domainRaw = '';
    let portStr = '';

    const ipv6Match = str.match(/^\[([^\]]+)\](?::(\d+))?$/);
    if (ipv6Match) {
        domainRaw = ipv6Match[1];
        portStr = ipv6Match[2] || '';
    } else {
        const parts = str.split(':');
        if (parts.length === 2) {
            domainRaw = parts[0];
            portStr = parts[1];
            if (!portStr) return null;
        } else if (parts.length === 1) {
            domainRaw = parts[0];
        } else {
            if (isIPv6(str)) {
                domainRaw = str;
            } else {
                return null;
            }
        }
    }

    if (!domainRaw || (portStr && !/^\d+$/.test(portStr))) return null;

    const cleanDomain = domainRaw.replace(/^\[|\]$/g, '');
    let domain: string;
    let host: string;

    if (isIPv4(cleanDomain) || isIPv6(cleanDomain)) {
        domain = domainRaw;
        host = domainRaw;
    } else {
        domain = toPunycode(domainRaw);
        host = domain !== domainRaw ? domainRaw : domain;
    }

    const port = portStr ? Number(portStr) : defaultPort.value;

    if (port < 1 || port > 65535) return null;
    return { domain, host, port, ssl: port === 443, explicitPort: !!portStr };
};

const openBatchDialog = () => {
    const lines = create.value.domains.map(domainToString).filter((line) => line !== '');
    create.value.domainStr = lines.join('\n');
    batchDialogVisible.value = true;
};

const addDomain = () => {
    create.value.domains.push(initDomain());
};

const removeDomain = (index: number) => {
    create.value.domains.splice(index, 1);
    domainWarnings.value.splice(index, 1);
};

const saveBatchInput = () => {
    if (create.value.domainStr.trim() === '') {
        return true;
    }
    const lines = create.value.domainStr.split(/\r?\n/);
    const newDomains: ReturnType<typeof initDomain>[] = [];
    const seen = new Set<string>();

    const isFirstBatchInput = create.value.domains.length === 1 && !create.value.domains[0].domain;

    for (const line of lines) {
        if (!line.trim()) continue;
        const parsed = stringToDomain(line);
        if (!parsed || (!isIPv4(parsed.domain) && !isIPv6(parsed.domain) && !singleDomainRegex.test(parsed.domain))) {
            MsgError(line + ' ' + i18n.t('website.domainInvalid'));
            return false;
        }

        const key = bindingKey(parsed);
        if (seen.has(key)) continue;
        seen.add(key);
        const previous = bindings.value.get(key);
        if (previous === null) {
            MsgError(i18n.t('website.domainOptionsConflict', [key]));
            return false;
        }
        const { domain, host, port, ssl } = parsed;
        const row = {
            domain,
            host,
            port,
            ssl: port !== 80 && (previous?.ssl ?? ssl),
            allowFirewall: previous?.allowFirewall ?? false,
        };
        if (parsed.explicitPort) explicitPorts.add(row);
        newDomains.push(row);
    }

    if (isFirstBatchInput && props.form.alias !== undefined) {
        props.form.alias = newDomains[0].domain.split(':')[0].replace(/^\[|\]$/g, '');
    }
    create.value.domains = newDomains;
    domainWarnings.value = [];
    handleParams();
    nextTick(() => emit('gengerate'));

    batchDialogVisible.value = false;
    return true;
};

const handleParams = () => {
    props.form.domains = create.value.domains;
};

const loadDefaultPort = async () => {
    try {
        const res = await checkAppInstalled('openresty', '');
        defaultPort.value = res.data.httpPort || 80;
        for (const row of create.value.domains) {
            if (!explicitPorts.has(toRaw(row)) && !row.allowFirewall) {
                row.port = defaultPort.value;
                if (row.port === 80) row.ssl = false;
            }
        }
    } catch {
        // Keep the initial HTTP port if OpenResty settings are unavailable.
    }
};

onMounted(() => {
    loadDefaultPort();
    handleParams();
});
</script>

<style lang="scss" scoped>
@media only screen and (max-width: 1024px) {
    .domain-create-row {
        display: grid;
        grid-template-columns: minmax(0, 1fr) minmax(64px, 84px) minmax(64px, 84px);
    }

    .domain-create-row.with-firewall {
        grid-template-columns: minmax(0, 1fr) auto auto auto;

        .domain-create-ssl {
            grid-column: 3;
        }

        .domain-create-operation {
            grid-column: 4;
        }
    }

    .domain-create-field {
        flex: none;
        width: auto;
        min-width: 0;
        max-width: none;
    }

    .domain-create-domain,
    .domain-create-host {
        grid-column: 1 / -1;
    }

    .domain-create-port {
        grid-column: 1;
    }

    .domain-create-ssl {
        grid-column: 2;
    }

    .domain-create-operation {
        grid-column: 3;
    }

    .domain-create-ssl-control {
        min-width: 40px;
        min-height: 32px;
        margin-right: 0;
    }
}
</style>
