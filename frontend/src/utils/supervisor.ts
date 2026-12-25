import type { HostTool } from '@/api/interface/host-tool';

export const getSupervisorAction = (status?: HostTool.ProcessStatus[]) => {
    if (!status?.length || status.some((item) => item.status === 'STARTING' || item.status === 'STOPPING')) {
        return;
    }
    return status.some((item) => item.status === 'RUNNING') ? 'stop' : 'start';
};
