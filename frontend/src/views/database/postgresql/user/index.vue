<template>
    <DrawerPro
        v-model="visible"
        :header="name ? $t('database.authorizationManagement') : $t('commons.table.user')"
        :resource="name || database"
        size="50%"
    >
        <div v-loading="loading">
            <el-alert
                :title="$t('database.pgAuthorizationHelper')"
                type="info"
                :closable="false"
                class="authorization-hint"
            />
            <div class="drawer-toolbar">
                <TableSearch v-model:searchName="searchName" :placeholder="$t('commons.search.userOrDescription')" />
                <el-button v-if="!name" v-permission type="primary" @click="openEdit()">
                    {{ $t('commons.button.create') }}
                </el-button>
                <el-button v-else v-permission type="primary" @click="openAddAuthorization">
                    {{ $t('database.addUserAuthorization') }}
                </el-button>
            </div>
            <ComplexTable :data="filteredUsers" :heightDiff="260">
                <el-table-column :label="$t('commons.table.user')" prop="username" min-width="180">
                    <template #default="{ row }">
                        <div class="user-name-row">
                            <el-tooltip :content="row.username" v-bind="TABLE_TOOLTIP_OPTIONS">
                                <span class="user-name-text">{{ row.username }}</span>
                            </el-tooltip>
                            <el-tag v-if="row.superUser" class="superuser-tag" type="warning" size="small">
                                {{ $t('database.pgSuperUser') }}
                            </el-tag>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column :label="$t('commons.login.password')" prop="password" min-width="120">
                    <template #default="{ row }">
                        <div v-if="row.password" class="password-cell">
                            <span v-if="!row.showPassword" class="password-text">**********</span>
                            <Tooltip v-else class="password-text" :islink="false" :text="row.password" />
                            <el-button
                                link
                                :icon="row.showPassword ? 'Hide' : 'View'"
                                class="password-action"
                                @click="row.showPassword = !row.showPassword"
                            />
                            <CopyButton class="password-copy" :content="row.password" />
                        </div>
                        <div v-else-if="!name && !row.protected" class="password-cell">
                            <el-button v-permission link type="primary" @click="openSupplementPassword(row)">
                                {{ $t('database.supplementPassword') }}
                            </el-button>
                        </div>
                        <span v-else>-</span>
                    </template>
                </el-table-column>
                <el-table-column v-if="!name" :label="$t('menu.database')" min-width="160">
                    <template #default="{ row }">
                        <el-tag v-if="row.superUser" size="small">{{ $t('commons.table.all') }}</el-tag>
                        <span v-else-if="!row.databases.length">-</span>
                        <div v-else class="bind-db-list">
                            <el-tooltip
                                v-for="db in row.databases.slice(0, 1)"
                                :key="db"
                                :content="db"
                                v-bind="TABLE_TOOLTIP_OPTIONS"
                            >
                                <el-tag size="small">{{ db }}</el-tag>
                            </el-tooltip>
                            <el-popover v-if="row.databases.length > 1" placement="right" trigger="click" :width="260">
                                <template #reference>
                                    <el-tag class="cursor-pointer" type="info" size="small">
                                        +{{ row.databases.length - 1 }}
                                    </el-tag>
                                </template>
                                <div class="bind-db-popover">
                                    <el-tooltip
                                        v-for="db in row.databases"
                                        :key="db"
                                        :content="db"
                                        v-bind="TABLE_TOOLTIP_OPTIONS"
                                    >
                                        <el-tag size="small">{{ db }}</el-tag>
                                    </el-tooltip>
                                </div>
                            </el-popover>
                        </div>
                    </template>
                </el-table-column>
                <el-table-column
                    :label="$t('commons.table.description')"
                    prop="description"
                    show-overflow-tooltip
                    min-width="120"
                />
                <fu-table-operations
                    :width="120"
                    :buttons="userButtons"
                    :label="$t('commons.table.operate')"
                    fixed="right"
                    fix
                />
            </ComplexTable>
        </div>
        <template #footer>
            <el-button :disabled="loading" @click="visible = false">{{ $t('commons.button.close') }}</el-button>
        </template>
    </DrawerPro>
    <DialogPro v-model="editing" :title="dialogTitle" size="small">
        <el-form ref="formRef" v-loading="saving" :model="form" :rules="rules" label-position="top">
            <template v-if="mode === 'grant'">
                <el-alert :title="$t('commons.msg.createSuccess')" type="success" :closable="false" class="mb-4" />
                <el-form-item :label="$t('commons.login.username')">
                    <el-tag>{{ form.username }}</el-tag>
                </el-form-item>
                <el-form-item :label="$t('database.addUserAuthorization')">
                    <div class="bind-db-list">
                        <el-tag v-for="db in form.dbs" :key="db">{{ db }}</el-tag>
                    </div>
                </el-form-item>
            </template>
            <el-form-item v-if="name && (mode === 'select' || mode === 'create')" :label="$t('commons.table.type')">
                <el-radio-group v-model="mode" @change="changeAuthorizationMode">
                    <el-radio-button value="select">{{ $t('commons.button.select') }}</el-radio-button>
                    <el-radio-button value="create">{{ $t('commons.button.create') }}</el-radio-button>
                </el-radio-group>
            </el-form-item>
            <el-form-item v-if="mode === 'select'" :label="$t('commons.login.username')" prop="username">
                <el-select
                    v-model="form.username"
                    filterable
                    :fit-input-width="true"
                    popper-class="postgresql-bind-user-select-popper"
                >
                    <el-option
                        v-for="user in available"
                        :key="user.username"
                        :value="user.username"
                        :label="user.username"
                        class="user-select-option"
                    >
                        <div class="user-option-row">
                            <div class="user-option">
                                <el-tooltip :content="user.username" v-bind="TABLE_TOOLTIP_OPTIONS">
                                    <span class="user-option-title">{{ user.username }}</span>
                                </el-tooltip>
                                <span v-if="user.description" class="user-option-description">
                                    {{ user.description }}
                                </span>
                            </div>
                            <el-popover
                                :disabled="!user.databases.length"
                                placement="right"
                                trigger="hover"
                                :width="220"
                            >
                                <template #reference>
                                    <el-button class="user-bound-button" size="small" @click.stop>
                                        {{ $t('database.authorizedDatabaseCount', [user.databases.length]) }}
                                    </el-button>
                                </template>
                                <div class="user-bound-list">
                                    <el-tag v-for="db in user.databases" :key="db" size="small">{{ db }}</el-tag>
                                </div>
                            </el-popover>
                        </div>
                    </el-option>
                </el-select>
            </el-form-item>
            <template v-else-if="mode !== 'grant'">
                <el-form-item :label="$t('commons.login.username')" prop="username">
                    <el-input v-model.trim="form.username" :disabled="mode !== 'create'" />
                </el-form-item>
                <el-form-item v-if="mode !== 'supplement'" :label="$t('database.permission')">
                    <el-checkbox v-model="form.superUser" @change="form.dbs = []">
                        {{ $t('database.pgSuperUser') }}
                    </el-checkbox>
                    <span class="input-help">{{ $t('database.pgAuthorizationHelper') }}</span>
                </el-form-item>
                <el-form-item :label="$t('commons.login.password')" prop="password" :required="mode !== 'edit'">
                    <el-input v-model.trim="form.password" type="password" clearable show-password />
                    <span class="input-help">{{ $t('commons.rule.illegalChar') }}</span>
                    <span v-if="mode === 'edit'" class="input-help">{{ $t('setting.passwordEmptyTip') }}</span>
                    <span v-if="mode === 'supplement'" class="input-help">
                        {{ $t('database.supplementPasswordHelper') }}
                    </span>
                </el-form-item>
            </template>
            <template v-if="mode === 'create' || mode === 'edit'">
                <el-form-item :label="$t('commons.table.description')" prop="description">
                    <el-input v-model="form.description" type="textarea" clearable />
                </el-form-item>
            </template>
            <el-form-item v-if="mode === 'create' && !name && !form.superUser" :label="$t('menu.database')" prop="dbs">
                <el-select v-model="form.dbs" filterable multiple collapse-tags-tooltip>
                    <el-option v-for="item in databases" :key="item.name" :label="item.name" :value="item.name" />
                </el-select>
            </el-form-item>
        </el-form>
        <template #footer>
            <el-button :disabled="saving" @click="editing = false">{{ $t('commons.button.cancel') }}</el-button>
            <el-button type="primary" :disabled="saving" @click="save">
                {{ $t(mode === 'grant' ? 'commons.button.retry' : 'commons.button.confirm') }}
            </el-button>
        </template>
    </DialogPro>

    <DialogPro
        v-model="deleteDialogVisible"
        :title="$t('commons.button.delete') + ' - ' + deleteUser.username"
        size="small"
    >
        <div v-loading="deleting">
            <div class="delete-user-title">{{ deleteUser.username }} {{ $t('database.userBoundDatabases') }}</div>
            <div class="delete-user-section">
                <el-tag v-if="deleteUser.superUser" size="small">{{ $t('commons.table.all') }}</el-tag>
                <div v-else-if="deleteUser.databases.length === 0" class="delete-user-empty">-</div>
                <div v-else class="bind-db-list delete-user-dbs">
                    <el-tag v-for="item in deleteUser.databases" :key="item" size="small">
                        {{ item }}
                    </el-tag>
                </div>
            </div>
            <div class="delete-user-section">
                <div>
                    <span style="font-size: 12px">{{ $t('database.delete') }}</span>
                    <span style="font-size: 12px; color: red; font-weight: 500">
                        {{ deleteUser.username }}
                    </span>
                    <span style="font-size: 12px">{{ $t('database.deleteUserHelper') }}</span>
                </div>
                <el-input v-model="deleteConfirmInput" :placeholder="deleteUser.username">
                    <template #append>
                        <AutoFillButton
                            v-model="deleteConfirmInput"
                            :confirmation-text="deleteUser.username"
                            :disabled="deleting"
                        />
                    </template>
                </el-input>
            </div>
        </div>
        <template #footer>
            <el-button @click="deleteDialogVisible = false" :disabled="deleting">
                {{ $t('commons.button.cancel') }}
            </el-button>
            <el-button
                type="primary"
                @click="remove()"
                :disabled="deleteConfirmInput !== deleteUser.username || deleting"
            >
                {{ $t('commons.button.confirm') }}
            </el-button>
        </template>
    </DialogPro>
</template>
<script setup lang="ts">
import { computed, reactive, ref } from 'vue';
import AutoFillButton from '@/components/auto-fill-button/index.vue';
import Tooltip from '@/components/tooltip/index.vue';
import { TABLE_TOOLTIP_OPTIONS } from '@/components/table/shared';
import { ElMessageBox, type FormInstance } from 'element-plus';
import { Database } from '@/api/interface/database';
import {
    searchPostgresqlUsers,
    searchPostgresqlDBs,
    createPostgresqlUser,
    checkPostgresqlUserPassword,
    updatePostgresqlUser,
    changePostgresqlUserPassword,
    savePostgresqlUserPassword,
    deletePostgresqlUser,
    grantPostgresqlUser,
    revokePostgresqlUser,
} from '@/api/modules/database';
import { Rules } from '@/global/form-rules';
import { MsgSuccess } from '@/utils/message';
import i18n from '@/lang';

const visible = ref(false);
const loading = ref(false);
const saving = ref(false);
const database = ref('');
const name = ref('');
const users = ref<Array<Database.PostgresqlUser & { showPassword?: boolean }>>([]);
const displayed = computed(() =>
    users.value.filter((user) => !name.value || user.superUser || user.databases.includes(name.value)),
);
const available = computed(() =>
    users.value.filter((user) => !user.superUser && !user.protected && !user.databases.includes(name.value)),
);
const editing = ref(false);
const mode = ref<'create' | 'edit' | 'select' | 'supplement' | 'grant'>('create');
const databases = ref<Database.PostgresqlDBInfo[]>([]);
const dialogTitle = computed(() => {
    if (mode.value === 'grant' || (name.value && (mode.value === 'create' || mode.value === 'select'))) {
        return i18n.global.t('database.addUserAuthorization');
    }
    if (mode.value === 'supplement') return i18n.global.t('database.supplementPassword');
    return i18n.global.t(mode.value === 'create' ? 'commons.table.user' : 'commons.button.edit');
});
const deleteDialogVisible = ref(false);
const deleting = ref(false);
const deleteConfirmInput = ref('');
const deleteUser = reactive({ username: '', databases: [] as string[], superUser: false });
const formRef = ref<FormInstance>();
const form = reactive({ username: '', password: '', superUser: false, description: '', dbs: [] as string[] });
const originalUser = reactive({ superUser: false, description: '' });
const rules = computed(() => ({
    username:
        mode.value === 'create'
            ? [Rules.requiredInput, Rules.name]
            : mode.value === 'select'
              ? [Rules.requiredSelect]
              : [Rules.requiredInput],
    password:
        mode.value === 'edit' || mode.value === 'grant'
            ? [Rules.databasePassword]
            : [Rules.requiredInput, Rules.databasePassword],
}));
const emit = defineEmits<{ (e: 'search'): void }>();

const load = async () => {
    loading.value = true;
    try {
        const res = await searchPostgresqlUsers(database.value);
        users.value = res.data || [];
    } catch {
        return;
    } finally {
        loading.value = false;
    }
};
const searchName = ref('');
const filteredUsers = computed(() => {
    const keyword = searchName.value.trim().toLowerCase();
    if (!keyword) return displayed.value;
    return displayed.value.filter(
        (user) => user.username.toLowerCase().includes(keyword) || user.description?.toLowerCase().includes(keyword),
    );
});

const acceptParams = async (params: { database: string; name?: string }) => {
    searchName.value = '';
    database.value = params.database;
    name.value = params.name || '';
    users.value = [];
    visible.value = true;
    await load();
};
const openEdit = async (user?: Database.PostgresqlUser) => {
    if (!user && !name.value) {
        loading.value = true;
        try {
            const res = await searchPostgresqlDBs({
                page: 1,
                pageSize: 10000,
                info: '',
                database: database.value,
                orderBy: 'createdAt',
                order: 'null',
            });
            databases.value = (res.data.items || []).filter((item) => !item.isDelete);
        } catch {
            return;
        } finally {
            loading.value = false;
        }
    }
    mode.value = user ? 'edit' : 'create';
    Object.assign(form, {
        username: user?.username || '',
        password: '',
        superUser: user?.superUser || false,
        description: user?.description || '',
        dbs: [],
    });
    Object.assign(originalUser, { superUser: form.superUser, description: form.description });
    editing.value = true;
    formRef.value?.clearValidate();
};
const openAddAuthorization = () => {
    openEdit();
    mode.value = available.value.length ? 'select' : 'create';
};
const changeAuthorizationMode = () => {
    Object.assign(form, { username: '', password: '', superUser: false, description: '', dbs: [] });
    formRef.value?.clearValidate();
};
const openDeleteUserDialog = (user: Database.PostgresqlUser) => {
    Object.assign(deleteUser, { username: user.username, databases: user.databases, superUser: user.superUser });
    deleteConfirmInput.value = '';
    deleteDialogVisible.value = true;
};
const openSupplementPassword = (user: Database.PostgresqlUser) => {
    openEdit(user);
    mode.value = 'supplement';
};
const save = async () => {
    if (!(await formRef.value?.validate().catch(() => false))) return;
    saving.value = true;
    try {
        if (mode.value === 'create') {
            await createPostgresqlUser({
                database: database.value,
                username: form.username,
                password: form.password,
                superUser: form.superUser,
                description: form.description,
            });
            form.dbs = form.superUser ? [] : name.value ? [name.value] : form.dbs;
            mode.value = 'grant';
            form.password = '';
        }
        if (mode.value === 'grant') {
            while (form.dbs.length) {
                await grantPostgresqlUser({ database: database.value, name: form.dbs[0], username: form.username });
                form.dbs.shift();
            }
        } else if (mode.value === 'supplement') {
            await savePostgresqlUserPassword({
                database: database.value,
                username: form.username,
                password: form.password,
            });
        } else if (mode.value === 'select') {
            await grantPostgresqlUser({ database: database.value, name: name.value, username: form.username });
        } else {
            if (form.password) {
                const result = await checkPostgresqlUserPassword({
                    database: database.value,
                    username: form.username,
                });
                if (result.data?.length) {
                    const confirmed = await ElMessageBox.confirm(
                        i18n.global.t('database.changePasswordHelper') + '\n' + result.data.join(', '),
                        i18n.global.t('database.changePassword'),
                        {
                            confirmButtonText: i18n.global.t('database.restartNow'),
                            cancelButtonText: i18n.global.t('commons.button.cancel'),
                            type: 'warning',
                        },
                    )
                        .then(() => true)
                        .catch(() => false);
                    if (!confirmed) return;
                }
            }
            if (form.superUser !== originalUser.superUser || form.description !== originalUser.description) {
                await updatePostgresqlUser({
                    database: database.value,
                    username: form.username,
                    superUser: form.superUser,
                    description: form.description,
                });
                Object.assign(originalUser, { superUser: form.superUser, description: form.description });
            }
            if (form.password) {
                await changePostgresqlUserPassword({
                    database: database.value,
                    username: form.username,
                    password: form.password,
                });
            }
        }
        editing.value = false;
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        emit('search');
    } catch {
        if (mode.value === 'grant') emit('search');
        return;
    } finally {
        saving.value = false;
        await load();
    }
};
const revoke = async (user: Database.PostgresqlUser) => {
    const confirmed = await ElMessageBox.confirm(
        `${i18n.global.t('database.revokeAuthorizationHelper', [user.username, name.value])} ${i18n.global.t('database.pgRevokeAuthorizationHelper')}`,
        i18n.global.t('commons.msg.infoTitle'),
        {
            type: 'warning',
            confirmButtonText: i18n.global.t('commons.button.confirm'),
            cancelButtonText: i18n.global.t('commons.button.cancel'),
        },
    ).catch(() => false);
    if (!confirmed) return;
    loading.value = true;
    try {
        await revokePostgresqlUser({ database: database.value, name: name.value, username: user.username });
        MsgSuccess(i18n.global.t('commons.msg.operationSuccess'));
        emit('search');
    } catch {
        return;
    } finally {
        await load();
    }
};
const remove = async () => {
    if (deleteConfirmInput.value !== deleteUser.username) return;
    deleting.value = true;
    try {
        await deletePostgresqlUser({ database: database.value, username: deleteUser.username });
        MsgSuccess(i18n.global.t('commons.msg.deleteSuccess'));
        deleteDialogVisible.value = false;
        emit('search');
    } catch {
        return;
    } finally {
        deleting.value = false;
        await load();
    }
};
const userButtons = [
    {
        label: i18n.global.t('commons.button.edit'),
        permission: true,
        show: (row: Database.PostgresqlUser) => !name.value && !row.protected,
        click: (row: Database.PostgresqlUser) => openEdit(row),
    },
    {
        label: i18n.global.t('database.revokeAuthorization'),
        permission: true,
        show: (row: Database.PostgresqlUser) => !!name.value && !row.superUser && !row.protected,
        click: (row: Database.PostgresqlUser) => revoke(row),
    },
    {
        label: i18n.global.t('commons.button.delete'),
        permission: true,
        show: (row: Database.PostgresqlUser) => !name.value && !row.protected,
        click: (row: Database.PostgresqlUser) => openDeleteUserDialog(row),
    },
];
defineExpose({ acceptParams });
</script>

<style lang="scss" scoped>
.authorization-hint {
    margin-bottom: 16px;
}
.user-name-row {
    display: flex;
    align-items: center;
    gap: 6px;
    min-width: 0;
}
.user-name-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}
.superuser-tag {
    flex-shrink: 0;
}
.drawer-toolbar {
    display: flex;
    gap: 8px;
    margin-bottom: 12px;
}
.password-cell {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    max-width: 100%;
}
.password-text {
    overflow: hidden;
    max-width: 96px;
    text-overflow: ellipsis;
    white-space: nowrap;
}
.password-action {
    min-height: 20px;
    padding: 0;
}
.password-copy {
    margin-left: -2px;
}
.bind-db-list {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
}
.bind-db-popover {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 8px;

    :deep(.el-tag) {
        width: 100%;
        justify-content: flex-start;
        overflow: hidden;
        text-overflow: ellipsis;
        white-space: nowrap;
    }
}
.delete-user-title {
    overflow-wrap: anywhere;
    margin-bottom: 12px;
    font-size: 14px;
    font-weight: 500;
    line-height: 20px;
}
.delete-user-section {
    margin-top: 12px;
}
.delete-user-empty {
    margin-top: 6px;
}
.delete-user-dbs {
    margin-top: 6px;
}

:deep(.user-select-option) {
    height: auto;
    min-height: 48px;
}
.user-option-row {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
}
.user-option {
    display: flex;
    flex-direction: column;
    justify-content: center;
    flex: 1;
    min-width: 0;
    min-height: 40px;
    padding: 4px 0;
    line-height: 18px;
}
.user-option-title {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
}
.user-option-description {
    margin-top: 3px;
    color: var(--el-text-color-secondary);
    font-size: 12px;
    line-height: 16px;
    white-space: normal;
    word-break: break-word;
}
.user-bound-button {
    flex-shrink: 0;
}
</style>

<style lang="scss">
.postgresql-bind-user-select-popper {
    min-width: 360px;

    .user-select-option {
        height: auto;
        min-height: 48px;
        padding-top: 4px;
        padding-bottom: 4px;
    }
}
.user-bound-list {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
}
</style>
