import { Runtime } from '@/api/interface/runtime';
import { searchTasks } from '@/api/modules/log';

export function disabledButton(row: Runtime.Runtime, type: string): boolean {
    switch (type) {
        case 'stop':
            return (
                row.status === 'Recreating' ||
                row.status === 'Stopped' ||
                row.status === 'Building' ||
                row.resource == 'local'
            );
        case 'start':
            return (
                row.status === 'Starting' ||
                row.status === 'Recreating' ||
                row.status === 'Running' ||
                row.status === 'Building' ||
                row.resource == 'local'
            );
        case 'restart':
            return row.status === 'Recreating' || row.status === 'Building' || row.resource == 'local';
        case 'edit':
            return row.status === 'Recreating' || row.status === 'Building';
        case 'extension':
        case 'config':
            return row.status != 'Running';
        default:
            return false;
    }
}

// Building and ReCreating can also belong to updates without a task record.
export const findExecutingRuntimeTask = async (resourceID: number): Promise<string | undefined> => {
    const pageSize = 100;
    for (let page = 1; ; page++) {
        const { data } = await searchTasks({ page, pageSize, type: 'Runtime', status: 'Executing' });
        const items = data.items || [];
        const task = items.find((item) => item.resourceID === resourceID);
        if (task) {
            return task.id;
        }
        if (items.length === 0 || page * pageSize >= data.total) {
            return undefined;
        }
    }
};
