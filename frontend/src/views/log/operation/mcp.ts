import type { Log } from '@/api/interface/log';

const actions = ['create', 'update', 'reveal', 'rotate', 'export', 'delete'];

export const parseMCPCredential = (row: Pick<Log.OperationLog, 'source' | 'path' | 'detailZH' | 'detailEN'>) => {
    if (row.source !== 'mcp') return;
    const detail = (row.detailZH || row.detailEN || '').trim();
    if (!detail.startsWith('{')) return;

    const credentialPath = row.path?.startsWith('/core/mcp/credentials/');
    let metadata: Record<string, unknown>;
    try {
        metadata = JSON.parse(detail);
    } catch {
        if (!credentialPath) return;
        metadata = {};
    }
    if (!credentialPath && !('credentialId' in metadata)) return;

    const { action, credentialName } = metadata;
    return {
        action: typeof action === 'string' && actions.includes(action) ? action : 'fallback',
        name: typeof credentialName === 'string' ? credentialName.trim() : '',
    };
};
