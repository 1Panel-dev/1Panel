import type { Log } from '@/api/interface/log';

export const isAPIKeyAccess = (row: Pick<Log.OperationLog, 'source' | 'authMethod' | 'path'>) =>
    row.source === 'auth' && row.authMethod === 'api_key' && !row.path;

const targetIDSuffix = /\] \((?:[a-f\d]{8}(?:-[a-f\d]{4}){3}-[a-f\d]{12}|legacy(?::[^()]+)?)\)$/i;

export const apiKeyManagementDetail = (source: string, detail: string) => {
    if (source !== 'auth' || !/ API Key(?: to APP)? \[/i.test(detail)) return;
    return detail.replace(targetIDSuffix, ']');
};
