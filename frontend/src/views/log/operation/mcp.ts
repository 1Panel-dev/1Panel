import type { Log } from '@/api/interface/log';

const actions = ['create', 'update', 'reveal', 'rotate', 'export', 'delete'];
const credentialPath = '/core/mcp/credentials/';
const credentialErrors: Record<string, string> = {
    MCP_FORBIDDEN: 'commons.res.forbidden',
    MCP_CONFLICT: 'panelMCP.conflict',
    MCP_INVALID_ARGUMENTS: 'logs.mcpCredential.invalidArguments',
    MCP_SECRET_INVALID: 'logs.mcpCredential.secretInvalid',
    MCP_SECRET_KEY_UNAVAILABLE: 'logs.mcpCredential.secretKeyUnavailable',
    MCP_CREDENTIAL_INACTIVE: 'logs.mcpCredential.inactive',
    MCP_ENDPOINT_UNAVAILABLE: 'panelMCP.endpointUnavailable',
    MCP_POLICY_CHANGED: 'logs.mcpCredential.policyChanged',
    MCP_CATALOG_UNAVAILABLE: 'panelMCP.catalogUnavailable',
    MCP_AUDIT_UNAVAILABLE: 'logs.mcpCredential.auditUnavailable',
};

export const parseMCPCredential = (row: Pick<Log.OperationLog, 'source' | 'path' | 'detailZH' | 'detailEN'>) => {
    if (row.source !== 'mcp') return;
    const detail = (row.detailZH || row.detailEN || '').trim();
    if (!detail.startsWith('{')) return;

    const hasCredentialPath = row.path?.startsWith(credentialPath);
    let metadata: Record<string, unknown>;
    try {
        metadata = JSON.parse(detail);
    } catch {
        if (!hasCredentialPath) return;
        metadata = {};
    }
    if (!hasCredentialPath && !('credentialId' in metadata)) return;

    const { action, credentialName } = metadata;
    return {
        action: typeof action === 'string' && actions.includes(action) ? action : 'fallback',
        name: typeof credentialName === 'string' ? credentialName.trim() : '',
    };
};

export type OperationLogRow = Log.OperationLog & { mcpCredential?: ReturnType<typeof parseMCPCredential> };

export const operationLogMessage = (row: OperationLogRow, t: (key: string) => string) => {
    const { source, path, status, message, mcpCredential } = row;
    if (source !== 'mcp') return message;
    if (path ? !path.startsWith(credentialPath) : !mcpCredential) return message;
    if (status === 'Success' && (mcpCredential || message === 'MCP_OK')) return '';
    if (status !== 'Failed' || !/^MCP_[A-Z0-9_]+$/.test(message)) return message;
    return t(credentialErrors[message] ?? 'commons.msg.operationFailed');
};
