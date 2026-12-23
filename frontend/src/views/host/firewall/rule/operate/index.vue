<template>
    <DrawerPro
        v-model="drawerVisible"
        :header="$t(mode === 'edit' ? 'firewall.edit' : 'firewall.create')"
        size="large"
        :auto-close="!loading"
        @close="handleClose"
    >
        <el-alert
            v-if="editAccess === 'metadata'"
            class="!mb-4"
            type="info"
            show-icon
            :closable="false"
            :title="$t('firewall.whitelistRuleProtected')"
        />
        <el-form ref="formRef" v-loading="loading" label-position="top" :model="form" :rules="rules">
            <el-form-item :label="$t('firewall.action')" prop="action">
                <el-radio-group v-model="form.action" :disabled="contentReadonly">
                    <el-radio-button value="accept">
                        {{ $t('firewall.accept') }}
                    </el-radio-button>
                    <el-radio-button value="drop">
                        {{ $t('firewall.drop') }}
                    </el-radio-button>
                </el-radio-group>
            </el-form-item>
            <el-form-item :label="$t('commons.table.protocol')" prop="protocol">
                <el-select v-model="form.protocol" :disabled="contentReadonly" class="w-full" @change="changeProtocol">
                    <el-option v-if="mode === 'create' || provider === 'ufw'" label="TCP/UDP" value="tcp/udp" />
                    <el-option label="TCP" value="tcp" />
                    <el-option label="UDP" value="udp" />
                    <el-option label="ALL" value="all">
                        <div class="protocol-option">
                            <span>ALL</span>
                            <span class="protocol-option-description">{{ $t('firewall.allProtocolHelper') }}</span>
                        </div>
                    </el-option>
                </el-select>
            </el-form-item>
            <el-form-item v-if="!descriptionOnly || editingRule?.sourceAddress" label="IP" prop="sourceAddresses">
                <el-radio-group
                    v-model="form.sourceMode"
                    :disabled="contentReadonly"
                    :validate-event="false"
                    @change="formRef?.clearValidate(['sourceAddresses', 'destinationPorts'])"
                >
                    <el-radio-button
                        v-for="family in sourceFamilies"
                        :key="family"
                        :value="family"
                        :disabled="mode === 'create' && !portProtocol"
                    >
                        {{ $t(sourceLabels[family]) }}
                    </el-radio-button>
                    <el-radio-button value="custom">{{ $t('firewall.customSource') }}</el-radio-button>
                </el-radio-group>
                <template v-if="form.sourceMode === 'custom'">
                    <div v-for="(_, index) of form.sourceAddresses" :key="index" class="source-address-row mt-2">
                        <el-input
                            ref="sourceAddressRefs"
                            v-model.trim="form.sourceAddresses[index]"
                            class="source-address-select"
                            :disabled="contentReadonly"
                            clearable
                            :placeholder="
                                props.ipv6Enabled
                                    ? $t('firewall.sourceAddressPlaceholder')
                                    : '172.16.10.11, 172.16.0.0/24'
                            "
                            @keyup.enter.prevent="addSourceAddressOnEnter(index)"
                        >
                            <template #append>
                                <el-button v-if="mode === 'create'" icon="Delete" @click="removeSourceAddress(index)" />
                            </template>
                        </el-input>
                    </div>
                    <el-button v-if="mode === 'create'" class="mt-2" @click="addSourceAddress">
                        {{ $t('commons.button.add') }}
                    </el-button>
                </template>
            </el-form-item>
            <el-form-item :label="$t('commons.table.port')" prop="destinationPorts">
                <div v-for="(_, index) of form.destinationPorts" :key="index" class="destination-port-row mt-2">
                    <el-input
                        ref="destinationPortRefs"
                        v-model.trim="form.destinationPorts[index]"
                        class="destination-port-input"
                        clearable
                        :disabled="contentReadonly || !portProtocol"
                        :placeholder="$t('firewall.destinationPortPlaceholder')"
                        @keyup.enter.prevent="addDestinationPortOnEnter(index)"
                    >
                        <template #append>
                            <el-button
                                v-if="mode === 'create'"
                                icon="Delete"
                                :disabled="contentReadonly || !portProtocol"
                                @click="removeRuleRow(index)"
                            />
                        </template>
                    </el-input>
                </div>
                <el-button
                    v-if="mode === 'create'"
                    class="mt-2"
                    :disabled="contentReadonly || !portProtocol"
                    @click="addRuleRow"
                >
                    {{ $t('commons.button.add') }}
                </el-button>
            </el-form-item>
            <el-form-item v-if="showPriorityField" :label="priorityFieldLabel">
                <el-input-number
                    v-model="form.priority"
                    :disabled="descriptionOnly"
                    :min="priorityMin"
                    :max="priorityMax"
                    controls-position="right"
                />
                <span v-if="!descriptionOnly" class="priority-range">{{ priorityMin }} ~ {{ priorityMax }}</span>
            </el-form-item>
            <el-form-item :label="$t('commons.table.description')">
                <el-input v-model.trim="form.description" clearable />
            </el-form-item>
        </el-form>

        <template #footer>
            <el-button :disabled="loading" @click="drawerVisible = false">
                {{ $t('commons.button.cancel') }}
            </el-button>
            <el-button type="primary" :disabled="loading" @click="onSubmit">
                {{ $t('commons.button.submit') }}
            </el-button>
        </template>
    </DrawerPro>
</template>

<script lang="ts" setup>
import { Firewall } from '@/api/interface/firewall';
import { createFirewallRules, updateFirewallRule } from '@/api/modules/firewall';
import { Rules } from '@/global/form-rules';
import i18n from '@/lang';
import { MsgError, MsgSuccess } from '@/utils/message';
import { computed, nextTick, reactive, ref, watch } from 'vue';
import { ElMessageBox, type FormInstance, type FormRules } from 'element-plus';
import {
    FIREWALL_BATCH_LIMIT,
    formatHostAddress,
    inferAddressFamily,
    isValidIPOrCIDR,
    isValidPortRange,
    normalizePortRange,
    splitTagValues,
} from '@/views/host/firewall/utils/validation';

const props = defineProps<{ ipv6Enabled: boolean }>();
const provider = ref<Firewall.Provider>('iptables');
const mode = ref<'create' | 'edit'>('create');
const editingTarget = ref<Firewall.RuleTarget>();
const editAccess = ref<'rule' | 'metadata' | 'description'>('rule');
const descriptionOnly = computed(() => editAccess.value === 'description');
const contentReadonly = computed(() => editAccess.value !== 'rule');
const editingRule = ref<Firewall.Rule>();
const originalFormRule = ref<Firewall.Rule>();
const drawerVisible = ref(false);
const loading = ref(false);
const formRef = ref<FormInstance>();
const sourceAddressRefs = ref<Array<{ focus: () => void }>>([]);
const destinationPortRefs = ref<Array<{ focus: () => void }>>([]);
const previewRules = ref<Firewall.Rule[]>([]);

const positionRanges = ref<Partial<Record<Firewall.Family, Firewall.PositionRange>>>({});
const firewalldPrioritySupported = ref(true);

interface SourceAddressItem {
    family: Firewall.Family;
    address: string;
}

const form = reactive({
    protocol: 'tcp',
    sourceMode: 'ipv4' as Firewall.Family | 'custom',
    sourceAddresses: [''],
    sourcePort: '',
    destinationAddress: '',
    destinationPorts: [''] as string[],
    action: 'accept' as Firewall.Action,
    priority: undefined as number | undefined,
    description: '',
});

const sourceLabels = {
    ipv4: 'firewall.allIPv4',
    ipv6: 'firewall.allIPv6',
    inet: 'firewall.allIPv4AndIPv6',
};
const sourceFamilies = computed<Firewall.Family[]>(() => {
    if (editingRule.value) return [editingRule.value.scope.family];
    return props.ipv6Enabled ? ['ipv4', 'ipv6', 'inet'] : ['ipv4'];
});
const ruleSources = computed<SourceAddressItem[]>(() => {
    if (form.sourceMode === 'custom') {
        return splitTagValues(form.sourceAddresses).map((address) => ({
            family: inferAddressFamily(address),
            address,
        }));
    }
    if (form.sourceMode === 'inet' && provider.value !== 'firewalld') {
        return [
            { family: 'ipv4', address: '' },
            { family: 'ipv6', address: '' },
        ];
    }
    return [{ family: form.sourceMode, address: '' }];
});

type ValidationCallback = (error?: Error) => void;
const validateSourceAddresses = (_rule: unknown, _value: string[], callback: ValidationCallback) => {
    const addresses = ruleSources.value;
    if (
        !props.ipv6Enabled &&
        addresses.some(({ family }) => family !== 'ipv4' && family !== editingRule.value?.scope.family)
    ) {
        callback(new Error(i18n.global.t('firewall.ipv6Disabled')));
        return;
    }
    if (form.sourceMode !== 'custom') {
        callback();
        return;
    }
    if (!addresses.length) {
        callback(new Error(i18n.global.t('commons.rule.requiredInput')));
        return;
    }
    if (addresses.some(({ address }) => !isValidIPOrCIDR(address))) {
        callback(new Error(i18n.global.t('commons.rule.ip')));
        return;
    }
    if (
        editingRule.value &&
        (addresses.length > 1 ||
            (provider.value !== 'firewalld' && addresses[0].family !== editingRule.value.scope.family))
    ) {
        callback(
            new Error(`${i18n.global.t('firewall.sourceIP')}: ${i18n.global.t('commons.msg.notSupportOperation')}`),
        );
        return;
    }
    callback();
};

const validateDestinationPorts = (_rule: unknown, value: string[], callback: ValidationCallback) => {
    const ports = splitTagValues(value || []);
    if (form.sourceMode !== 'custom' && !ports.length && !form.sourcePort && !form.destinationAddress) {
        callback(new Error(i18n.global.t('firewall.ruleTargetRequired')));
        return;
    }
    if (ports.some((port) => !isValidPortRange(port))) {
        callback(new Error(i18n.global.t('commons.rule.port')));
        return;
    }
    callback();
};

const rules = reactive<FormRules>({
    protocol: [Rules.requiredSelect],
    action: [Rules.requiredSelect],
    sourceAddresses: [{ validator: validateSourceAddresses, trigger: ['blur', 'change'] }],
    destinationPorts: [{ validator: validateDestinationPorts, trigger: ['blur', 'change'] }],
});

const portProtocol = computed(() => ['tcp', 'udp', 'tcp/udp'].includes(form.protocol));
const priorityFieldLabel = computed(() => i18n.global.t('firewall.priority'));
const showPriorityField = computed(() => {
    if (provider.value !== 'firewalld') return mode.value === 'edit';
    return (
        firewalldPrioritySupported.value && (mode.value === 'create' || editingRule.value?.nativeKind === 'rich_rule')
    );
});
const priorityRange = computed(() => positionRanges.value[editingRule.value?.scope.family || 'ipv4']);
const priorityMin = computed(() => priorityRange.value?.min ?? 1);
const priorityMax = computed(() => priorityRange.value?.max ?? 1);
const addSourceAddress = () => {
    form.sourceAddresses.push('');
};
const addSourceAddressOnEnter = async (index: number) => {
    await nextTick();
    if (mode.value !== 'create' || !form.sourceAddresses[index]?.trim()) return;
    if (index < form.sourceAddresses.length - 1) {
        sourceAddressRefs.value[index + 1]?.focus();
        return;
    }
    addSourceAddress();
    await nextTick();
    sourceAddressRefs.value.at(-1)?.focus();
};
const removeSourceAddress = (index: number) => {
    if (form.sourceAddresses.length === 1) form.sourceAddresses[0] = '';
    else form.sourceAddresses.splice(index, 1);
};
const addRuleRow = () => {
    form.destinationPorts.push('');
};
const addDestinationPortOnEnter = async (index: number) => {
    if (mode.value !== 'create' || !portProtocol.value || !form.destinationPorts[index]?.trim()) return;
    if (index < form.destinationPorts.length - 1) {
        destinationPortRefs.value[index + 1]?.focus();
        return;
    }
    addRuleRow();
    await nextTick();
    destinationPortRefs.value.at(-1)?.focus();
};
const removeRuleRow = (index: number) => {
    form.destinationPorts.splice(index, 1);
};

const resetForm = () => {
    form.protocol = 'tcp';
    form.sourceMode = 'ipv4';
    form.sourceAddresses = [''];
    form.sourcePort = '';
    form.destinationAddress = '';
    form.destinationPorts = [''];
    form.action = 'accept';
    form.priority = undefined;
    form.description = '';
    editingTarget.value = undefined;
    editAccess.value = 'rule';
    editingRule.value = undefined;
    originalFormRule.value = undefined;
    resetBatch();
    formRef.value?.clearValidate();
};

const acceptParams = (
    value: Firewall.Provider,
    item?: Firewall.InventoryItem,
    ranges: Partial<Record<Firewall.Family, Firewall.PositionRange>> = {},
    supportsExplicitPriority = true,
) => {
    provider.value = value;
    firewalldPrioritySupported.value = supportsExplicitPriority;
    positionRanges.value = ranges;
    mode.value = item?.observed?.instanceKey ? 'edit' : 'create';
    resetForm();
    if (mode.value === 'edit') {
        editAccess.value =
            item.observed.parseStatus !== 'supported' ? 'description' : item.isWhitelist ? 'metadata' : 'rule';
    }
    if (mode.value === 'edit' && item?.observed?.instanceKey) {
        const rule = item.rule;
        const currentPosition = item.observed?.locator.position || rule.orderIndex;
        editingTarget.value = { scope: item.rule.scope, instanceKey: item.observed.instanceKey };
        editingRule.value = {
            ...rule,
            scope: { ...rule.scope },
            orderIndex: provider.value === 'firewalld' ? undefined : currentPosition,
        };
        form.protocol =
            provider.value === 'ufw' && rule.protocol === 'all' && rule.destinationPort ? 'tcp/udp' : rule.protocol;
        form.sourceMode = rule.sourceAddress ? 'custom' : rule.scope.family;
        form.sourceAddresses = [formatHostAddress(rule.sourceAddress, rule.scope.family)];
        form.sourcePort = rule.sourcePort || '';
        form.destinationAddress = formatHostAddress(rule.destinationAddress, rule.scope.family);
        form.destinationPorts = [rule.destinationPort || ''];
        if (form.destinationPorts.length === 0) form.destinationPorts = [''];
        form.action = rule.action === 'reject' ? 'drop' : rule.action;
        form.priority = provider.value === 'firewalld' ? rule.priority : currentPosition || priorityMax.value;
        form.description = rule.description || '';
        originalFormRule.value = buildRule();
    }
    drawerVisible.value = true;
};

watch(priorityMax, (max) => {
    if (form.priority !== undefined && form.priority > max) form.priority = max;
});
watch(priorityMin, (min) => {
    if (form.priority !== undefined && form.priority < min) form.priority = min;
});
const handleClose = () => {
    drawerVisible.value = false;
    mode.value = 'create';
    resetBatch();
};

const resetBatch = () => {
    previewRules.value = [];
};

const changeProtocol = () => {
    if (!portProtocol.value) {
        if (mode.value === 'create') form.sourceMode = 'custom';
        formRef.value?.clearValidate('destinationPorts');
        form.sourcePort = '';
        form.destinationPorts = [''];
    }
};

const buildRule = (
    source: SourceAddressItem = ruleSources.value[0],
    destinationPort = form.destinationPorts[0] || '',
    protocol = form.protocol,
): Firewall.Rule => {
    const { family, address } = source;
    const action =
        mode.value === 'edit' && editingRule.value?.action === 'reject' && form.action === 'drop'
            ? 'reject'
            : form.action;
    return {
        ...(editingRule.value || {}),
        scope:
            provider.value === 'iptables' || provider.value === 'nftables'
                ? {
                      provider: provider.value,
                      family,
                      table: 'filter',
                      chain: mode.value === 'edit' ? editingRule.value?.scope.chain || '1PANEL_BASIC' : '1PANEL_BASIC',
                      direction: 'input',
                  }
                : provider.value === 'firewalld'
                  ? {
                        provider: provider.value,
                        family,
                        zone: 'public',
                        direction: 'input',
                    }
                  : {
                        provider: provider.value,
                        family,
                        chain: 'incoming',
                        direction: 'input',
                    },
        protocol: mode.value === 'edit' && provider.value === 'ufw' && protocol === 'tcp/udp' ? 'all' : protocol,
        sourceAddress: address,
        sourcePort: form.sourcePort,
        destinationAddress: form.destinationAddress,
        destinationPort,
        action,
        priority: provider.value === 'firewalld' && firewalldPrioritySupported.value ? form.priority : undefined,
        orderIndex: provider.value === 'firewalld' || mode.value === 'create' ? undefined : form.priority,
        description: form.description,
    };
};

const editableFieldLabels: Array<[keyof Firewall.Rule, string]> = [
    ['protocol', 'commons.table.protocol'],
    ['sourceAddress', 'firewall.sourceIP'],
    ['sourcePort', 'firewall.sourcePort'],
    ['destinationAddress', 'firewall.destIP'],
    ['destinationPort', 'firewall.destPort'],
    ['action', 'firewall.action'],
    ['priority', 'firewall.priority'],
    ['orderIndex', 'firewall.priority'],
    ['description', 'commons.table.description'],
];

const changedRuleFields = (before: Firewall.Rule, after: Firewall.Rule) =>
    editableFieldLabels
        .filter(([field]) => JSON.stringify(before[field] ?? '') !== JSON.stringify(after[field] ?? ''))
        .map(([field]) => field);

const isMetadataOnlyEdit = (before: Firewall.Rule, after: Firewall.Rule) =>
    changedRuleFields(before, after).every((field) => ['description', 'orderIndex', 'priority'].includes(field));

const prepareRulesFromForm = async () => {
    const valid = await formRef.value?.validate().catch(() => false);
    if (!valid) return false;
    const addresses = ruleSources.value;
    let ports = splitTagValues(form.destinationPorts).map(normalizePortRange);
    if (provider.value === 'ufw' || provider.value === 'iptables') ports = [ports.join(',')];
    if (!ports.length) ports = [''];
    const protocolCount = (port: string) => {
        if (form.protocol === 'tcp/udp') {
            return provider.value === 'ufw' && port && !/[,-]/.test(port) ? 1 : 2;
        }
        return provider.value === 'ufw' && form.protocol === 'all' && /[,-]/.test(port) ? 2 : 1;
    };
    const count = addresses.length * ports.reduce((total, port) => total + protocolCount(port), 0);
    if (count > FIREWALL_BATCH_LIMIT) {
        MsgError(i18n.global.t('firewall.batchLimit', [FIREWALL_BATCH_LIMIT]));
        return false;
    }
    const rules = addresses.flatMap((address) =>
        ports.flatMap((port) =>
            (form.protocol === 'tcp/udp'
                ? provider.value === 'ufw' && port && !port.includes(',')
                    ? ['all']
                    : ['tcp', 'udp']
                : [form.protocol]
            ).map((protocol) => buildRule(address, port, protocol)),
        ),
    );
    if (mode.value === 'edit' && rules.length !== 1) {
        MsgError(i18n.global.t('commons.msg.notSupportOperation'));
        return false;
    }
    previewRules.value = rules;
    return true;
};

const submitCreateTask = async () => {
    if (!(await prepareRulesFromForm())) return;
    const result = (
        await createFirewallRules({ items: previewRules.value.map((rule) => ({ rule, sourceKind: 'user' })) })
    ).data;
    if (!result.taskID || !result.queued) {
        MsgError(i18n.global.t('commons.msg.operationFailed'));
        return;
    }
    drawerVisible.value = false;
    emit('created', result.taskID);
};

const executeEdit = async () => {
    if (!editingTarget.value || previewRules.value.length === 0) return;
    const updatedRule = previewRules.value[0];
    const before = originalFormRule.value || editingRule.value;
    const changed = before ? changedRuleFields(before, updatedRule) : [];
    if (changed.length === 0) {
        drawerVisible.value = false;
        return;
    }
    try {
        await ElMessageBox.confirm(i18n.global.t('firewall.editRuleConfirm'), i18n.global.t('firewall.edit'), {
            confirmButtonText: i18n.global.t('commons.button.confirm'),
            cancelButtonText: i18n.global.t('commons.button.cancel'),
            type: 'warning',
        });
    } catch {
        return;
    }
    let request: Firewall.UpdateRequest = { rule: updatedRule };
    if (before && isMetadataOnlyEdit(before, updatedRule)) {
        const description = changed.includes('description') ? updatedRule.description || '' : undefined;
        if (changed.includes('priority')) {
            request = { priority: updatedRule.priority!, description };
        } else if (changed.includes('orderIndex')) {
            request = { orderIndex: updatedRule.orderIndex!, description };
        } else {
            request = { description: description || '' };
        }
    }
    await updateFirewallRule(editingTarget.value!, request);
    MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
    emit('search');
    drawerVisible.value = false;
};

const onSubmit = async () => {
    if (loading.value) return;
    loading.value = true;
    try {
        if (mode.value === 'create') {
            await submitCreateTask();
        } else if (
            originalFormRule.value &&
            (descriptionOnly.value ||
                (ruleSources.value.length === 1 && isMetadataOnlyEdit(originalFormRule.value, buildRule())))
        ) {
            const rule = descriptionOnly.value
                ? { ...originalFormRule.value, description: form.description }
                : buildRule();
            const changed = changedRuleFields(originalFormRule.value, rule);
            if (changed.some((field) => field === 'priority' || field === 'orderIndex')) {
                const value = rule.priority ?? rule.orderIndex;
                if (
                    typeof value !== 'number' ||
                    !Number.isInteger(value) ||
                    value < priorityMin.value ||
                    value > priorityMax.value
                ) {
                    MsgError(i18n.global.t('commons.rule.numberRange', [priorityMin.value, priorityMax.value]));
                    return;
                }
            }
            previewRules.value = [rule];
            await executeEdit();
        } else if (await prepareRulesFromForm()) {
            await executeEdit();
        }
    } finally {
        loading.value = false;
    }
};

const emit = defineEmits<{
    (event: 'search'): void;
    (event: 'created', taskID: string): void;
}>();

defineExpose({ acceptParams });
</script>

<style lang="scss" scoped>
.protocol-option {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
}

.protocol-option-description {
    color: var(--el-text-color-secondary);
    font-size: 12px;
}

.source-address-row,
.destination-port-row {
    display: flex;
    align-items: center;
    width: 100%;
    gap: 8px;
}

.source-address-select {
    flex: 1;
}

.destination-port-input {
    flex: 1;
}

.priority-range {
    margin-left: 12px;
    color: var(--el-text-color-secondary);
}
</style>
