import { useGlobalStore } from '@/composables/useGlobalStore';
import type { Alert } from '@/api/interface/alert';
import type { CronjobAlertTriggerMode } from '@/utils/cronjob-alert';
import { computed, type Component } from 'vue';

export const clusterBackupTaskType = 'clusterBackup';

export interface ClusterBackupPlanExecutionSettings {
    timeout: number;
    retryTimes: number;
    alertCount?: number;
    alertMethod?: string;
    alertTriggerMode?: CronjobAlertTriggerMode;
    alertDisabled?: boolean;
}

export interface ClusterBackupPlanAlertOptions {
    channels: { id: number; type: string; displayName: string; title: string }[];
    available: boolean;
    plans?: { id: number; name: string }[];
}

export interface ClusterBackupPlan extends Partial<ClusterBackupPlanExecutionSettings> {
    id: number;
    name: string;
    groupID?: number;
    groupName?: string;
    clusterID: number;
    clusterName: string;
    app: string;
    spec: string;
    enabled: boolean;
    retainCopies: number;
    accounts: string[];
    defaultAccount: string;
    hasPassword: boolean;
    canManage?: boolean;
    nextRunAt?: string;
    latestStatus?: string;
    latestMessage?: string;
    latestRunAt?: string;
}

export interface ClusterBackupRun {
    id: number;
    scheduledAt: string;
    startedAt?: string;
    interval?: number;
    status: string;
    message?: string;
    taskID?: string;
}

export interface ClusterBackupPlanTransfer {
    name: string;
    clusterName: string;
    app: string;
    groupName?: string;
    spec: string;
    retainCopies: number;
    accounts: string[];
    defaultAccount: string;
    hasPassword?: boolean;
    timeout?: number;
    retryTimes?: number;
    alertCount?: number;
    alertTriggerMode?: CronjobAlertTriggerMode;
}

export interface ClusterBackupPlanImportResult {
    imported: number;
    warnings?: string[];
}

export interface ClusterBackupRunQuery {
    startTime: string;
    endTime: string;
    status?: string;
}

export interface ClusterBackupCronjobExtension {
    listClusterBackupPlans(background?: boolean): Promise<{ data: { items: ClusterBackupPlan[] } }>;
    listClusterBackupAlerts(): Promise<{ data: { items: Alert.ClusterBackupAlert[] } }>;
    loadClusterBackupPlanAlertOptions(includePlans?: boolean): Promise<ClusterBackupPlanAlertOptions>;
    updateClusterBackupAlert(id: number, patch: Alert.ClusterBackupAlertUpdate): Promise<unknown>;
    deleteClusterBackupAlert(id: number, updatedAt?: string): Promise<unknown>;
    getClusterBackupPlan(id: number): Promise<ClusterBackupPlan | undefined>;
    listClusterBackupRuns(
        id: number,
        query: ClusterBackupRunQuery,
    ): Promise<{ data: { items: ClusterBackupRun[]; active?: boolean } }>;
    cleanClusterBackupRuns(id: number): Promise<unknown>;
    runClusterBackupPlan(id: number): Promise<unknown>;
    setClusterBackupPlanEnabled(id: number, enabled: boolean): Promise<unknown>;
    setClusterBackupPlanGroup(id: number, groupID: number): Promise<unknown>;
    deleteClusterBackupPlan(id: number, deleteBackups: boolean, deleteRemote: boolean): Promise<unknown>;
    exportClusterBackupPlans(ids: number[]): Promise<ClusterBackupPlanTransfer[]>;
    importClusterBackupPlans(plans: ClusterBackupPlanTransfer[]): Promise<{ data: ClusterBackupPlanImportResult }>;
    appName(app: string): string;
    planTime(time?: string): string;
    formatSchedule(expression: string): string;
    ClusterBackupPlanForm: Component;
    ClusterBackupPlanDrawer: Component;
    ClusterBackupRunStatus: Component;
}

const [loadExtension] = Object.values(
    import.meta.glob<ClusterBackupCronjobExtension>('@/xpack/views/cronjob/cluster-backup/extension.ts'),
);

export async function loadClusterBackupCronjobExtension() {
    return loadExtension ? loadExtension() : null;
}

export function useClusterBackupCronjob() {
    const { globalStore, isEnterprise, isEE, isXpackOrEE } = useGlobalStore();
    const available = computed(() => Boolean(loadExtension) && (isEnterprise.value ? isEE.value : isXpackOrEE.value));
    const canView = computed(() => available.value && globalStore.hasPermission('xpack_cluster_view'));
    const canManage = computed(() => canView.value && globalStore.hasPermission('xpack_cluster_manage'));
    return { available, canView, canManage };
}
