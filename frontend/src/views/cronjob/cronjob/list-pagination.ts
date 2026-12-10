interface AgentCronjobPage<Task> {
    items?: Task[];
    total: number;
}

export async function loadCronjobListPage<Plan, Task>(
    page: number,
    size: number,
    plans: Plan[],
    loadAgentPage?: (page: number) => Promise<AgentCronjobPage<Task> | undefined>,
) {
    const start = (page - 1) * size;
    const planItems = plans.slice(start, start + size);
    const taskStart = Math.max(0, start - plans.length);
    const taskCount = size - planItems.length;
    const agentPage = Math.floor(taskStart / size) + 1;
    const taskOffset = taskStart % size;
    const first = await loadAgentPage?.(agentPage);
    const tasks = (first?.items ?? []).slice(taskOffset, taskOffset + taskCount);

    if (first && tasks.length < taskCount && taskStart + tasks.length < first.total) {
        const next = await loadAgentPage?.(agentPage + 1);
        tasks.push(...(next?.items ?? []).slice(0, taskCount - tasks.length));
    }
    return { items: [...planItems, ...tasks], total: plans.length + (first?.total ?? 0) };
}

type CronjobListRow = { id: number; status: string; clusterPlan?: unknown };

export const cronjobRowKey = (row: CronjobListRow) => `${row.clusterPlan ? 'clusterBackup' : 'cronjob'}:${row.id}`;

export const isCronjobSelectable = (row: CronjobListRow, canManageAgent: boolean, canManageCluster: boolean) =>
    row.clusterPlan ? canManageCluster : canManageAgent && row.status !== 'Pending';

export function splitCronjobSelection<Row extends CronjobListRow>(rows: readonly Row[]) {
    const ordinary: Row[] = [];
    const cluster: Row[] = [];
    for (const row of rows) {
        (row.clusterPlan ? cluster : ordinary).push(row);
    }
    return { ordinary, cluster };
}
