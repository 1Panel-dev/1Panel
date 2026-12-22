import http from '@/api';
import type { APIKey } from '@/api/interface/api-key';

const prefix = '/core/auth/api/keys';

export const searchAPIKeys = (params: { page: number; pageSize: number; excludeRevoked?: boolean }) => {
    return http.post<APIKey.Search>(`${prefix}/search`, params);
};
export const createAPIKey = (params: APIKey.Editable & { requestID?: string }) => {
    return http.post<APIKey.Created>(`${prefix}/create`, params);
};
export const updateAPIKey = (params: APIKey.Editable & APIKey.Reference) => {
    return http.post<{ terminalClosePending: boolean }>(`${prefix}/update`, params);
};
export const setAPIKeyStatus = (params: APIKey.Reference & { status: 'Enable' | 'Disable' }) => {
    return http.post<{ terminalClosePending: boolean }>(`${prefix}/status`, params);
};
export const revokeAPIKey = (params: APIKey.Reference) => {
    return http.post<{ terminalClosePending: boolean }>(`${prefix}/revoke`, params);
};
export const deleteAPIKey = (params: APIKey.Reference) => {
    return http.post<{ terminalClosePending: boolean }>(`${prefix}/delete`, params);
};
export const revealAPIKey = (params: APIKey.Reference) => {
    return http.post<APIKey.Revealed>(`${prefix}/reveal`, params);
};

export const previewAPIKeyIP = (params: { apiTrustedProxies: string }, signal?: AbortSignal) => {
    return http.postWithConfig<{ ip: string }>('/core/auth/api/ip-preview', params, {
        signal,
        errorMessageMode: 'manual',
    });
};
