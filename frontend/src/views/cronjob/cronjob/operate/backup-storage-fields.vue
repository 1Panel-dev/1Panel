<template>
    <el-row v-if="showAccounts" :gutter="20">
        <LayoutCol>
            <el-form-item
                :label="$t('setting.backupAccount')"
                :prop="fields?.accounts"
                :required="required || undefined"
            >
                <el-select
                    v-model="accounts"
                    multiple
                    :multiple-limit="maxAccounts"
                    :filterable="filterAccounts"
                    class="w-full"
                    @change="emit('accounts-change')"
                >
                    <el-option
                        v-for="option in options"
                        :key="option.value"
                        :value="option.value"
                        :label="option.label"
                    >
                        {{ option.label }}
                        <el-tag v-if="option.typeLabel" class="account-type" type="primary">
                            {{ option.typeLabel }}
                        </el-tag>
                    </el-option>
                </el-select>
                <span class="input-help account-help">
                    {{ $t('cronjob.targetHelper') }}
                    <el-link icon="Position" @click="routerToPath('/settings/backupaccount')" type="primary">
                        {{ $t('firewall.quickJump') }}
                    </el-link>
                </span>
            </el-form-item>
        </LayoutCol>
        <LayoutCol>
            <el-form-item
                :label="$t('cronjob.default_download_path')"
                :prop="fields?.defaultAccount"
                :required="required || undefined"
            >
                <el-select v-model="defaultAccount" class="w-full">
                    <el-option
                        v-for="option in downloadOptions"
                        :key="option.value"
                        :value="option.value"
                        :label="option.label"
                    >
                        {{ option.label }}
                        <el-tag v-if="option.typeLabel" class="account-type" type="primary">
                            {{ option.typeLabel }}
                        </el-tag>
                    </el-option>
                </el-select>
            </el-form-item>
        </LayoutCol>
    </el-row>
    <el-row v-if="showPassword || showRetention" :gutter="20">
        <LayoutCol v-if="showPassword">
            <el-form-item :label="$t('setting.compressPassword')" :prop="fields?.password">
                <el-input v-model="password" type="password" show-password v-bind="passwordOptions" />
                <slot name="password-extra" />
            </el-form-item>
        </LayoutCol>
        <LayoutCol v-if="showRetention">
            <el-form-item
                :label="$t('cronjob.retainCopies')"
                :prop="fields?.retainCopies"
                :required="required || undefined"
            >
                <el-input-number
                    v-model="retainCopies"
                    class="!w-full"
                    :min="1"
                    :max="maxRetainCopies"
                    :precision="0"
                    step-strictly
                    :step="1"
                />
                <span class="input-help">
                    {{ $t(showAccounts ? 'cronjob.retainCopiesHelper1' : 'cronjob.retainCopiesHelper') }}
                </span>
            </el-form-item>
        </LayoutCol>
    </el-row>
</template>

<script setup lang="ts" generic="Account extends number | string">
import { computed } from 'vue';
import LayoutCol from '@/components/layout-col/form.vue';
import { routerToPath } from '@/utils/router';

const props = defineProps<{
    options: { value: Account; label: string; typeLabel?: string }[];
    fields?: { accounts: string; defaultAccount: string; password: string; retainCopies: string };
    passwordOptions?: { placeholder?: string; autocomplete?: string; maxlength?: number; disabled?: boolean };
    required?: true;
    showAccounts: boolean;
    showPassword: boolean;
    showRetention: boolean;
    filterAccounts?: boolean;
    maxAccounts?: number;
    maxRetainCopies?: number;
}>();
const emit = defineEmits<{ 'accounts-change': [] }>();
const accounts = defineModel<Account[]>('accounts', { required: true });
const defaultAccount = defineModel<Account>('defaultAccount');
const password = defineModel<string>('password');
const retainCopies = defineModel<number>('retainCopies');

const downloadOptions = computed(() => props.options.filter((option) => accounts.value.includes(option.value)));
</script>

<style scoped lang="scss">
.account-type {
    float: right;
    margin-top: 5px;
    margin-right: 10px;
    font-size: 12px;
}

.account-help {
    font-size: 12px;
    line-height: 22px;

    .el-link {
        margin-top: -3px;
        font-size: 12px;
    }
}
</style>
