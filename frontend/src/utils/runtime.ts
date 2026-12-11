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

export const isRuntimeCreating = (status: string): boolean => ['Creating', 'Building', 'Recreating'].includes(status);

// Building and Recreating can also belong to updates without a task record.
export const findExecutingRuntimeTask = async (resourceID: number): Promise<string | undefined> => {
    try {
        const { data } = await searchTasks({
            page: 1,
            pageSize: 1,
            type: 'Runtime',
            status: 'Executing',
            resourceID,
            operate: 'TaskCreate',
        });
        // Older agents may ignore resourceID/operate filters.
        return data.items?.find(
            (item) =>
                item.resourceID === resourceID &&
                item.type === 'Runtime' &&
                item.operate === 'TaskCreate' &&
                item.status === 'Executing',
        )?.id;
    } catch {
        // The request layer reports the error; keep the existing log fallback usable.
        return undefined;
    }
};
