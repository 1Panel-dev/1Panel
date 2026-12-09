import { AI } from '@/api/interface/ai';
import { App } from '@/api/interface/app';
import http, { type RequestConfig } from '@/api';
import { DescriptionUpdate, ResPage, SearchWithPage } from '../interface';
import { TimeoutEnum } from '@/enums/http-enum';

export const updateOllamaModelDescription = (params: DescriptionUpdate) => {
    return http.post(`/ai/ollama/model/description`, params);
};
export const createOllamaModel = (name: string, taskID: string, description = '') => {
    return http.post(`/ai/ollama/model`, { name: name, taskID: taskID, description });
};
export const recreateOllamaModel = (name: string, taskID: string) => {
    return http.post(`/ai/ollama/model/recreate`, { name: name, taskID: taskID });
};
export const deleteOllamaModel = (ids: Array<number>, force: boolean) => {
    return http.post(`/ai/ollama/model/del`, { ids: ids, forceDelete: force });
};
export const searchOllamaModel = (params: AI.OllamaModelSearch) => {
    return http.post<ResPage<AI.OllamaModelInfo>>(`/ai/ollama/model/search`, params);
};
export const loadOllamaModel = (name: string) => {
    return http.post<string>(`/ai/ollama/model/load`, { name: name });
};
export const syncOllamaModelAccount = (req: AI.ModelAccountSync) => {
    return http.post('/ai/ollama/account/sync', req);
};
export const closeOllamaModel = (name: string, currentNode?: string) => {
    return http.post(
        `/ai/ollama/close`,
        { name: name },
        undefined,
        currentNode ? { CurrentNode: currentNode } : undefined,
    );
};

export const bindDomain = (req: AI.BindDomain) => {
    return http.post(`/ai/domain/bind`, req);
};

export const getBindDomain = (req: AI.BindDomainReq) => {
    return http.post<AI.BindDomainRes>(`/ai/domain/get`, req);
};

export const updateBindDomain = (req: AI.BindDomain) => {
    return http.post(`/ai/domain/update`, req);
};

export const loadModelGPUDevices = (currentNode?: string, options?: { roce: boolean; signal: AbortSignal }) => {
    return http.get<{
        roceAddresses?: { interface: string; ip: string }[];
        devices: AI.ModelGPUDevice[];
        warnings: string[];
        vendorWarnings?: Record<string, string[]>;
        numaNodes: AI.ModelNUMANode[];
    }>('/ai/model/gpu/devices', options?.roce ? { roce: true } : {}, {
        headers: currentNode ? { CurrentNode: currentNode } : undefined,
        ...(options && { signal: options.signal, errorMessageMode: 'manual', timeout: TimeoutEnum.T_40S }),
    });
};

export const loadGPUInfo = (refresh = false, currentNode?: string) => {
    return http.get<AI.Info>(`/ai/gpu/load`, refresh ? { refresh: true } : {}, {
        timeout: TimeoutEnum.T_40S,
        headers: currentNode ? { CurrentNode: currentNode } : undefined,
    });
};
export const getGPUOptions = (currentNode?: string, config?: RequestConfig) => {
    return http.get<AI.MonitorGPUOptions>(
        `/ai/gpu/options`,
        {},
        { ...(currentNode ? { headers: { CurrentNode: currentNode } } : {}), ...config },
    );
};
export const loadGPUMonitor = (param: AI.MonitorGPUSearch, currentNode?: string, config?: RequestConfig) => {
    return http.postWithConfig<AI.MonitorGPUData>(`/ai/gpu/search`, param, {
        timeout: TimeoutEnum.T_60S,
        ...(currentNode ? { headers: { CurrentNode: currentNode } } : {}),
        ...config,
    });
};

export const pageMcpServer = (req: AI.McpServerSearch) => {
    return http.post<ResPage<AI.McpServer>>(`/ai/mcp/search`, req);
};

export const loadMcpServerDetail = (req: AI.McpServerDetail) => {
    return http.post<AI.McpServer>(`/ai/mcp/server/detail`, req);
};

export const createMcpServer = (req: AI.McpServer) => {
    return http.post(`/ai/mcp/server`, req);
};

export const updateMcpServer = (req: AI.McpServer) => {
    return http.post(`/ai/mcp/server/update`, req);
};

export const deleteMcpServer = (req: AI.McpServerDelete) => {
    return http.post(`/ai/mcp/server/del`, req);
};

export const operateMcpServer = (req: AI.McpServerOperate) => {
    return http.post(`/ai/mcp/server/op`, req);
};

export const syncMcpServerStatus = (req: AI.McpServerStatusSync) => {
    return http.post<AI.McpServerStatus[]>(`/ai/mcp/server/status/sync`, req);
};

export const testMcpServerConnection = (req: AI.McpServerConnectionTest) => {
    return http.post<AI.McpServerConnectionTestRes>(`/ai/mcp/server/connection/test`, req);
};

export const bindMcpDomain = (req: AI.McpBindDomain) => {
    return http.post(`/ai/mcp/domain/bind`, req);
};

export const getMcpDomain = () => {
    return http.get<AI.McpDomainRes>(`/ai/mcp/domain/get`);
};

export const updateMcpDomain = (req: AI.McpBindDomainUpdate) => {
    return http.post(`/ai/mcp/domain/update`, req);
};

export const createAgent = (req: AI.AgentCreateReq) => {
    return http.post<AI.AgentItem>(`/ai/agents`, req, TimeoutEnum.T_5M);
};

export const pageAgents = (req: SearchWithPage, currentNode?: string) => {
    return http.post<ResPage<AI.AgentItem>>(
        `/ai/agents/search`,
        req,
        undefined,
        currentNode ? { CurrentNode: currentNode } : undefined,
    );
};

export const deleteAgentCheck = (req: AI.AgentIDReq) => {
    return http.post<App.AppInstallResource[]>(`/ai/agents/delete/check`, req);
};

export const deleteAgent = (req: AI.AgentDeleteReq) => {
    return http.post(`/ai/agents/delete`, req);
};

export const resetAgentToken = (req: AI.AgentTokenResetReq) => {
    return http.post(`/ai/agents/token/reset`, req);
};

export const updateAgentRemark = (req: AI.AgentRemarkUpdateReq) => {
    return http.post(`/ai/agents/remark`, req);
};

export const bindAgentWebsite = (req: AI.AgentWebsiteBindReq) => {
    return http.post(`/ai/agents/website/bind`, req);
};

export const unbindAgentWebsite = (req: AI.AgentIDReq) => {
    return http.post(`/ai/agents/website/unbind`, req);
};

export const getAgentModelConfig = (req: AI.AgentIDReq) => {
    return http.post<AI.AgentModelConfig>(`/ai/agents/model/get`, req);
};

export const updateAgentModelConfig = (req: AI.AgentModelConfigUpdateReq) => {
    return http.post(`/ai/agents/model/update`, req);
};

export const getAgentHermesChatSessions = (req: AI.AgentIDReq) => {
    return http.post<AI.AgentHermesChatSessionItem[]>(`/ai/agents/hermes/chat/sessions`, req);
};

export const renameAgentHermesChatSession = (req: AI.AgentHermesChatSessionRenameReq) => {
    return http.post(`/ai/agents/hermes/chat/sessions/rename`, req);
};

export const deleteAgentHermesChatSession = (req: AI.AgentHermesChatSessionDeleteReq) => {
    return http.post(`/ai/agents/hermes/chat/sessions/delete`, req);
};

export const getAgentOverview = (req: AI.AgentOverviewReq) => {
    return http.post<AI.AgentOverview>(`/ai/agents/overview`, req, TimeoutEnum.T_5M);
};

export const createAgentRole = (req: AI.AgentRoleCreateReq) => {
    return http.post<AI.AgentRoleCreateResp>(`/ai/agents/agent/create`, req, TimeoutEnum.T_5M);
};

export const deleteAgentRole = (req: AI.AgentRoleDeleteReq) => {
    return http.post(`/ai/agents/agent/delete`, req, TimeoutEnum.T_5M);
};

export const bindAgentRole = (req: AI.AgentRoleBindReq) => {
    return http.post(`/ai/agents/agent/bind`, req, TimeoutEnum.T_5M);
};

export const unbindAgentRole = (req: AI.AgentRoleBindReq) => {
    return http.post(`/ai/agents/agent/unbind`, req, TimeoutEnum.T_5M);
};

export const getConfiguredAgentRoles = (req: AI.AgentConfiguredAgentsReq) => {
    return http.post<AI.AgentConfiguredAgentItem[]>(`/ai/agents/agent/list`, req);
};

export const getAgentRoleChannels = (req: AI.AgentRoleChannelsReq) => {
    return http.post<AI.AgentRoleChannelItem[]>(`/ai/agents/agent/channels`, req, TimeoutEnum.T_5M);
};

export const getAgentRoleMarkdownFiles = (req: AI.AgentRoleMarkdownFilesReq) => {
    return http.post<AI.AgentRoleMarkdownFileItem[]>(`/ai/agents/agent/md/list`, req);
};

export const updateAgentRoleMarkdownFile = (req: AI.AgentRoleMarkdownFilesUpdateReq) => {
    return http.post(`/ai/agents/agent/md/update`, req, TimeoutEnum.T_5M);
};

export const getAgentProviders = () => {
    return http.get<AI.ProviderInfo[]>(`/ai/accounts/providers`);
};

export const createAgentAccount = (req: AI.AgentAccountCreateReq) => {
    return http.postWithConfig(`/ai/accounts`, req, {
        timeout: TimeoutEnum.T_60S,
        errorMessageMode: 'manual',
    });
};

export const updateAgentAccount = (req: AI.AgentAccountUpdateReq) => {
    return http.postWithConfig(`/ai/accounts/update`, req, {
        timeout: TimeoutEnum.T_60S,
        errorMessageMode: 'manual',
    });
};

export const pageAgentAccounts = (req: AI.AgentAccountSearch, currentNode?: string) => {
    return http.post<ResPage<AI.AgentAccountItem>>(
        `/ai/accounts/search`,
        req,
        undefined,
        currentNode ? { CurrentNode: currentNode } : undefined,
    );
};

export const countAgentAccountsByProvider = (req: AI.AgentAccountProviderCountReq) => {
    return http.post<Record<string, number>>(`/ai/accounts/counts`, req);
};

export const getAgentAccountModels = (req: AI.AgentAccountModelReq) => {
    return http.post<AI.AgentAccountModel[]>(`/ai/accounts/models`, req);
};

export const updateAgentAccountVerifyModel = (req: AI.AgentAccountVerifyModelUpdateReq) => {
    return http.post(`/ai/accounts/models/verify-model`, req);
};

export const discoverAgentAccountModels = (req: AI.AgentAccountModelDiscoverReq) => {
    return http.postWithConfig<AI.AgentAccountModel[]>(`/ai/accounts/models/discover`, req, {
        timeout: TimeoutEnum.T_60S,
        errorMessageMode: 'manual',
    });
};

export const createAgentAccountModel = (req: AI.AgentAccountModelCreateReq) => {
    return http.post(`/ai/accounts/models/create`, req);
};

export const updateAgentAccountModel = (req: AI.AgentAccountModelUpdateReq) => {
    return http.post(`/ai/accounts/models/update`, req);
};

export const verifyAgentAccount = (req: { id: number }, currentNode: string) => {
    return http.postWithConfig(`/ai/accounts/verify`, req, {
        timeout: 20_000,
        errorMessageMode: 'manual',
        headers: { CurrentNode: currentNode },
    });
};

export const deleteAgentAccountModel = (req: AI.AgentAccountModelDeleteReq) => {
    return http.post(`/ai/accounts/models/delete`, req);
};

export const deleteAgentAccount = (req: AI.AgentAccountDeleteReq) => {
    return http.post(`/ai/accounts/delete`, req);
};

export const getAgentFeishuConfig = (req: AI.AgentFeishuConfigReq) => {
    return http.post<AI.AgentFeishuConfig>(`/ai/agents/channel/feishu/get`, req);
};

export const switchAgentFeishuPlugin = (req: AI.AgentFeishuSwitchReq) => {
    return http.post(`/ai/agents/channel/feishu/switch`, req);
};

export const updateAgentFeishuConfig = (req: AI.AgentFeishuConfigUpdateReq) => {
    return http.post(`/ai/agents/channel/feishu/update`, req);
};

export const getAgentTelegramConfig = (req: AI.AgentTelegramConfigReq) => {
    return http.post<AI.AgentTelegramConfig>(`/ai/agents/channel/telegram/get`, req);
};

export const updateAgentTelegramConfig = (req: AI.AgentTelegramConfigUpdateReq) => {
    return http.post(`/ai/agents/channel/telegram/update`, req);
};

export const getAgentDiscordConfig = (req: AI.AgentDiscordConfigReq) => {
    return http.post<AI.AgentDiscordConfig>(`/ai/agents/channel/discord/get`, req);
};

export const updateAgentDiscordConfig = (req: AI.AgentDiscordConfigUpdateReq) => {
    return http.post(`/ai/agents/channel/discord/update`, req);
};

export const getAgentWecomConfig = (req: AI.AgentWecomConfigReq) => {
    return http.post<AI.AgentWecomConfig>(`/ai/agents/channel/wecom/get`, req);
};

export const updateAgentWecomConfig = (req: AI.AgentWecomConfigUpdateReq) => {
    return http.post(`/ai/agents/channel/wecom/update`, req);
};

export const getAgentDingTalkConfig = (req: AI.AgentDingTalkConfigReq) => {
    return http.post<AI.AgentDingTalkConfig>(`/ai/agents/channel/dingtalk/get`, req);
};

export const updateAgentDingTalkConfig = (req: AI.AgentDingTalkConfigUpdateReq) => {
    return http.post(`/ai/agents/channel/dingtalk/update`, req);
};

export const getAgentWeixinConfig = (req: AI.AgentIDReq) => {
    return http.post<AI.AgentWeixinConfig>(`/ai/agents/channel/weixin/get`, req);
};

export const loginAgentWeixinChannel = (req: AI.AgentWeixinLoginReq) => {
    return http.post(`/ai/agents/channel/weixin/login`, req);
};

export const getAgentQQBotConfig = (req: AI.AgentQQBotConfigReq) => {
    return http.post<AI.AgentQQBotConfig>(`/ai/agents/channel/qqbot/get`, req);
};

export const updateAgentQQBotConfig = (req: AI.AgentQQBotConfigUpdateReq) => {
    return http.post(`/ai/agents/channel/qqbot/update`, req);
};

export const deleteAgentChannelConfig = (req: AI.AgentChannelDeleteReq) => {
    return http.post(`/ai/agents/channel/delete`, req);
};

export const installAgentPlugin = (req: AI.AgentPluginInstallReq) => {
    return http.post(`/ai/agents/plugin/install`, req);
};

export const upgradeAgentPlugin = (req: AI.AgentPluginUpgradeReq) => {
    return http.post(`/ai/agents/plugin/upgrade`, req);
};

export const uninstallAgentPlugin = (req: AI.AgentPluginUninstallReq) => {
    return http.post(`/ai/agents/plugin/uninstall`, req);
};

export const checkAgentPlugin = (req: AI.AgentPluginCheckReq) => {
    return http.post<AI.AgentPluginStatus>(`/ai/agents/plugin/check`, req);
};

export const listAgentPlugins = (req: AI.AgentPluginsReq) => {
    return http.post<AI.AgentPluginItem[]>(`/ai/agents/plugins/list`, req);
};

export const searchAgentPlugins = (req: AI.AgentPluginSearchReq) => {
    return http.post<AI.AgentPluginSearchItem[]>(`/ai/agents/plugins/search`, req);
};

export const installAgentMarketPlugin = (req: AI.AgentPluginMarketInstallReq) => {
    return http.post(`/ai/agents/plugins/install`, req);
};

export const operateAgentPlugin = (req: AI.AgentPluginOperateReq) => {
    return http.post(`/ai/agents/plugins/operate`, req);
};

export const getAgentSecurityConfig = (req: AI.AgentSecurityConfigReq) => {
    return http.post<AI.AgentSecurityConfig>(`/ai/agents/security/get`, req);
};

export const updateAgentSecurityConfig = (req: AI.AgentSecurityConfigUpdateReq) => {
    return http.post(`/ai/agents/security/update`, req);
};

export const getAgentOtherConfig = (req: AI.AgentOtherConfigReq) => {
    return http.post<AI.AgentOtherConfig>(`/ai/agents/other/get`, req);
};

export const updateAgentOtherConfig = (req: AI.AgentOtherConfigUpdateReq) => {
    return http.post(`/ai/agents/other/update`, req);
};

export const getAgentConfigFile = (req: AI.AgentConfigFileReq) => {
    return http.post<AI.AgentConfigFile>(`/ai/agents/config-file/get`, req);
};

export const updateAgentConfigFile = (req: AI.AgentConfigFileUpdateReq) => {
    return http.post(`/ai/agents/config-file/update`, req);
};

export const listAgentSkills = (req: AI.AgentSkillsReq) => {
    return http.post<AI.AgentSkillItem[]>(`/ai/agents/skills/list`, req, TimeoutEnum.T_5M);
};

export const searchAgentSkills = (req: AI.AgentSkillSearchReq) => {
    return http.post<AI.AgentSkillSearchItem[]>(`/ai/agents/skills/search`, req, TimeoutEnum.T_5M);
};

export const updateAgentSkill = (req: AI.AgentSkillUpdateReq) => {
    return http.post(`/ai/agents/skills/update`, req);
};

export const installAgentSkill = (req: AI.AgentSkillInstallReq) => {
    return http.post(`/ai/agents/skills/install`, req);
};

export const uninstallAgentSkill = (req: AI.AgentSkillUninstallReq) => {
    return http.post(`/ai/agents/skills/uninstall`, req);
};

export const approveAgentChannelPairing = (req: AI.AgentChannelPairingApproveReq) => {
    return http.post(`/ai/agents/channel/pairing/approve`, req, TimeoutEnum.T_5M);
};

export const listGPUGroups = (currentNode?: string) =>
    http.get<AI.GPUGroup[]>('/ai/gpu/groups', {}, { headers: currentNode ? { CurrentNode: currentNode } : undefined });
export const saveGPUGroup = (
    data: Pick<AI.GPUGroup, 'id' | 'name' | 'description' | 'imageType' | 'gpu'>,
    node?: string,
) => http.post('/ai/gpu/groups/save', data, undefined, { CurrentNode: node });
export const deleteGPUGroup = (id: number) => http.post('/ai/gpu/groups/del', { id });

export const loadModelGPUUsage = (params: {
    dockerCompose: string;
    env: string;
    imageType: string;
    excludeInstallID: number;
}) => http.post<AI.ModelGPUUsage>('/ai/model/gpu/usage', params);
