import type { Cronjob } from '@/api/interface/cronjob';
import { clusterBackupTaskType, type ClusterBackupPlanTransfer } from '@/extensions/cronjob';
import { cronjobTypes } from '../helper';

export type CronjobImportRow = { key: string; expand?: boolean } & (
    { kind: 'ordinary'; job: Cronjob.CronjobTrans } | { kind: 'cluster'; job: ClusterBackupPlanTransfer }
);

const ordinaryTypes = new Set(cronjobTypes.map(({ value }) => value));
const isObject = (value: unknown): value is Record<string, unknown> =>
    !!value && typeof value === 'object' && !Array.isArray(value);

function isOrdinaryJob(item: unknown): item is Cronjob.CronjobTrans {
    if (!isObject(item) || typeof item.name !== 'string' || !item.name || typeof item.type !== 'string') return false;
    if (!ordinaryTypes.has(item.type)) return false;
    if (typeof item.spec !== 'string' || !item.spec) return false;
    if (item.websiteSelectionVersion != null) {
        if (
            item.websiteSelectionVersion !== 2 ||
            (item.websiteGroups != null &&
                (!Array.isArray(item.websiteGroups) ||
                    !item.websiteGroups.every(
                        (group: unknown) =>
                            isObject(group) &&
                            typeof group.name === 'string' &&
                            Array.isArray(group.websites) &&
                            group.websites.every((site: any) => typeof site === 'string'),
                    )))
        ) {
            return false;
        }
    }
    if (item.type === 'curl' && item.urlItems != null) {
        return (
            Array.isArray(item.urlItems) &&
            item.urlItems.length > 0 &&
            item.urlItems.every((group: unknown) => {
                const url = isObject(group) ? group.url : group;
                const header = isObject(group) ? (group.header ?? '') : '';
                return (
                    typeof url === 'string' &&
                    url.trim().length > 0 &&
                    !/[\r\n\0]/.test(url) &&
                    typeof header === 'string' &&
                    !/[\r\n\0]/.test(header)
                );
            })
        );
    }
    return true;
}

function isClusterPlan(item: unknown): item is ClusterBackupPlanTransfer {
    return (
        isObject(item) &&
        [item.name, item.clusterName, item.app, item.spec, item.defaultAccount].every(
            (value) => typeof value === 'string' && !!value.trim(),
        ) &&
        Number.isInteger(item.retainCopies) &&
        Array.isArray(item.accounts) &&
        item.accounts.every((account: unknown) => typeof account === 'string') &&
        (item.groupName === undefined || typeof item.groupName === 'string') &&
        (item.hasPassword === undefined || typeof item.hasPassword === 'boolean') &&
        [item.timeout, item.retryTimes, item.alertCount].every(
            (value) => value === undefined || Number.isInteger(value),
        ) &&
        (item.alertTriggerMode === undefined ||
            ['failed', 'success', 'both'].some((mode) => mode === item.alertTriggerMode))
    );
}

export function toClusterBackupPlanTransfer(plan: ClusterBackupPlanTransfer): ClusterBackupPlanTransfer {
    return {
        name: plan.name,
        clusterName: plan.clusterName,
        app: plan.app,
        groupName: plan.groupName,
        spec: plan.spec,
        retainCopies: plan.retainCopies,
        accounts: plan.accounts,
        defaultAccount: plan.defaultAccount,
        hasPassword: plan.hasPassword,
        timeout: plan.timeout,
        retryTimes: plan.retryTimes,
        alertCount: plan.alertCount,
        alertTriggerMode: plan.alertTriggerMode,
    };
}

export function parseCronjobTransfer(document: unknown): CronjobImportRow[] {
    let ordinary: unknown = [];
    let cluster: unknown = [];
    if (Array.isArray(document)) {
        ordinary = document;
    } else if (document && typeof document === 'object') {
        if ('version' in document && document.version === 2 && 'cronjobs' in document) {
            ordinary = document.cronjobs;
        } else if (
            'version' in document &&
            document.version === 1 &&
            'type' in document &&
            document.type === clusterBackupTaskType &&
            'plans' in document
        ) {
            cluster = document.plans;
        } else if (
            'version' in document &&
            document.version === 3 &&
            'cronjobs' in document &&
            'clusterBackupPlans' in document
        ) {
            ordinary = document.cronjobs;
            cluster = document.clusterBackupPlans;
        } else {
            throw new Error('Unsupported cronjob transfer format');
        }
    } else {
        throw new Error('Unsupported cronjob transfer format');
    }
    if (
        !Array.isArray(ordinary) ||
        !ordinary.every(isOrdinaryJob) ||
        !Array.isArray(cluster) ||
        !cluster.every(isClusterPlan)
    ) {
        throw new Error('Invalid cronjob transfer entries');
    }
    return [
        ...ordinary.map((job, index): CronjobImportRow => ({ key: `ordinary:${index}`, kind: 'ordinary', job })),
        ...cluster.map((plan, index): CronjobImportRow => ({
            key: `cluster:${index}`,
            kind: 'cluster',
            job: toClusterBackupPlanTransfer(plan),
        })),
    ];
}

export function serializeCronjobBundle(ordinaryDocument: unknown, plans: ClusterBackupPlanTransfer[]) {
    const cronjobs = parseCronjobTransfer(ordinaryDocument).flatMap((row) =>
        row.kind === 'ordinary' ? [row.job] : [],
    );
    return JSON.stringify({ version: 3, cronjobs, clusterBackupPlans: plans }, null, 4);
}
