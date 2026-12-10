<template>
    <el-card>
        <el-form-item :label="$t('cronjob.cronSpec')" :prop="validate ? 'specCustom' : undefined">
            <el-checkbox :label="$t('container.custom')" v-model="custom" />
        </el-form-item>
        <div v-if="!custom">
            <el-form-item :prop="validate ? 'spec' : undefined" :error="error">
                <div v-for="(specObj, index) of presets" :key="index" style="width: 100%">
                    <el-select class="specTypeClass" v-model="specObj.specType" @change="changeSpecType(index)">
                        <el-option
                            v-for="item in specOptions"
                            :key="item.label"
                            :value="item.value"
                            :label="item.label"
                        />
                    </el-select>
                    <el-select v-if="specObj.specType === 'perWeek'" class="specClass" v-model="specObj.week">
                        <el-option
                            v-for="item in weekOptions"
                            :key="item.label"
                            :value="item.value"
                            :label="item.label"
                        />
                    </el-select>
                    <el-input v-if="hasDay(specObj)" class="specClass" v-model.number="specObj.day">
                        <template #append>
                            <div class="append">{{ $t('cronjob.day') }}</div>
                        </template>
                    </el-input>
                    <el-input v-if="hasHour(specObj)" class="specClass" v-model.number="specObj.hour">
                        <template #append>
                            <div class="append">{{ $t('commons.units.hour') }}</div>
                        </template>
                    </el-input>
                    <el-input
                        v-if="specObj.specType !== 'perNSecond'"
                        class="specClass"
                        v-model.number="specObj.minute"
                    >
                        <template #append>
                            <div class="append">{{ $t('commons.units.minute') }}</div>
                        </template>
                    </el-input>
                    <el-input
                        v-if="specObj.specType === 'perNSecond'"
                        class="specClass"
                        v-model.number="specObj.second"
                    >
                        <template #append>
                            <div class="append">{{ $t('commons.units.second') }}</div>
                        </template>
                    </el-input>
                    <el-popover placement="top-start" :title="$t('cronjob.nextTime')" width="200" trigger="click">
                        <el-text v-if="timezone" size="small" type="info">
                            {{ $t('setting.timeZone') }} {{ timezone }}
                        </el-text>
                        <div v-for="(time, index_t) of previewTimes(index)" :key="index_t">
                            <el-tag class="mt-2">{{ time }}</el-tag>
                        </div>
                        <template #reference>
                            <el-button class="ml-5" @click="loadNext(index)" link type="primary">
                                {{ $t('commons.button.preview') }}
                            </el-button>
                        </template>
                    </el-popover>
                    <el-button
                        class="ml-2.5"
                        link
                        type="primary"
                        @click="presets.splice(index, 1)"
                        v-if="presets.length > 1"
                    >
                        {{ $t('commons.button.delete') }}
                    </el-button>
                    <el-divider v-if="presets.length > 1" class="divider" />
                </div>
            </el-form-item>
            <el-button class="mb-3" :disabled="presets.length >= countLimit" @click="handleSpecAdd">
                {{ $t('commons.button.add') }}
            </el-button>
        </div>

        <div v-if="custom">
            <el-form-item :prop="validate ? 'spec' : undefined" :error="error">
                <div v-for="(_, index) of specs" :key="index" class="w-full">
                    <el-input class="specCustom" v-model="specs[index]" />
                    <el-popover placement="top-start" :title="$t('cronjob.nextTime')" width="200" trigger="click">
                        <el-text v-if="timezone" size="small" type="info">
                            {{ $t('setting.timeZone') }} {{ timezone }}
                        </el-text>
                        <div v-for="(time, index_t) of previewTimes(index)" :key="index_t">
                            <el-tag class="mt-2">{{ time }}</el-tag>
                        </div>
                        <template #reference>
                            <el-button class="ml-2.5" @click="loadNext(index)" link type="primary">
                                {{ $t('commons.button.preview') }}
                            </el-button>
                        </template>
                    </el-popover>
                    <el-button
                        class="ml-2.5"
                        link
                        type="primary"
                        @click="specs.splice(index, 1)"
                        v-if="specs.length > 1"
                    >
                        {{ $t('commons.button.delete') }}
                    </el-button>
                    <el-divider v-if="specs.length > 1" class="divider" />
                </div>
                <span class="input-help logText">
                    {{ customHelp ?? $t('cronjob.cronSpecDoc') }}
                    <el-link class="link" icon="Position" @click="toDoc" type="primary">
                        {{ $t('firewall.quickJump') }}
                    </el-link>
                </span>
            </el-form-item>
            <el-button class="mb-3" :disabled="specs.length >= countLimit" @click="specs.push('')">
                {{ $t('commons.button.add') }}
            </el-button>
        </div>
    </el-card>
</template>

<script setup lang="ts">
import { shallowRef } from 'vue';
import { useI18n } from 'vue-i18n';
import type { Cronjob } from '@/api/interface/cronjob';
import { loadNextHandle } from '@/api/modules/cronjob';
import { useGlobalStore } from '@/composables/useGlobalStore';
import { MsgError } from '@/utils/message';
import { specOptions, transObjToSpec, weekOptions } from '../helper';

const props = withDefaults(
    defineProps<{
        countLimit?: number;
        customHelp?: string;
        validate?: boolean;
        error?: string;
        timezone?: string;
        preview?: (spec: string) => Promise<string[]>;
    }>(),
    { countLimit: Infinity, validate: true },
);

const custom = defineModel<boolean>('custom', { required: true });
const presets = defineModel<Cronjob.SpecObj[]>('presets', { required: true });
const specs = defineModel<string[]>('specs', { required: true });
const { docsUrl } = useGlobalStore();
const { t } = useI18n();

const hasDay = (item: Cronjob.SpecObj) => item.specType === 'perMonth' || item.specType === 'perNDay';
const hasHour = (item: Cronjob.SpecObj) =>
    item.specType !== 'perHour' && item.specType !== 'perNMinute' && item.specType !== 'perNSecond';

const changeSpecType = (index: number) => {
    const item = presets.value[index];
    switch (item.specType) {
        case 'perMonth':
        case 'perNDay':
            item.day = 3;
            item.hour = 1;
            item.minute = 30;
            break;
        case 'perWeek':
            item.week = 1;
            item.hour = 1;
            item.minute = 30;
            break;
        case 'perDay':
        case 'perNHour':
            item.hour = 2;
            item.minute = 30;
            break;
        case 'perHour':
        case 'perNMinute':
            item.minute = 30;
            break;
        case 'perNSecond':
            item.second = 30;
            break;
    }
};

const handleSpecAdd = () => {
    presets.value.push({ specType: 'perWeek', week: 1, day: 0, hour: 1, minute: 30, second: 0 });
};

const toDoc = () => {
    window.open(docsUrl.value + '/user_manual/cronjobs/', '_blank', 'noopener,noreferrer');
};

const specAt = (index: number) => {
    if (custom.value) return specs.value[index];
    const item = presets.value[index];
    return item ? transObjToSpec(item.specType, item.week, item.day, item.hour, item.minute, item.second) : '';
};
const previewRow = shallowRef<{ index: number; custom: boolean; spec: string; times: string[] }>();
const previewTimes = (index: number) => {
    const row = previewRow.value;
    return row?.index === index && row.custom === custom.value && row.spec === specAt(index) ? row.times : [];
};

const loadNext = async (index: number) => {
    const spec = specAt(index);
    if (!spec) {
        MsgError(t('cronjob.cronSpecRule2'));
        return;
    }
    const row = { index, custom: custom.value, spec, times: [] as string[] };
    previewRow.value = row;
    const times = props.preview ? await props.preview(spec) : ((await loadNextHandle(spec)).data ?? []);
    if (previewRow.value === row) previewRow.value = { ...row, times };
};
</script>

<style scoped lang="scss">
.specClass {
    width: 17% !important;
    margin-left: 20px;
    .append {
        margin-left: -10px;
        width: 30px;
    }
}
@media only screen and (max-width: 1000px) {
    .specClass {
        width: 100% !important;
        margin-top: 20px;
        margin-left: 0;
        .append {
            width: 43px;
        }
    }
}
.specTypeClass {
    width: 22% !important;
}
@media only screen and (max-width: 1000px) {
    .specTypeClass {
        width: 100% !important;
    }
}
.specCustom {
    width: 80%;
}
@media only screen and (max-width: 1000px) {
    .specCustom {
        width: 100% !important;
    }
}
.logText {
    line-height: 22px;
    font-size: 12px;
    .link {
        font-size: 12px !important;
        margin-top: -3px;
    }
}
.el-card {
    border: 1px solid var(--el-border-color-light) !important;
}
.divider {
    display: block;
    height: 1px;
    width: 100%;
    margin: 3px 0;
    border-top: 1px var(--el-border-color) var(--el-border-style);
}
</style>
