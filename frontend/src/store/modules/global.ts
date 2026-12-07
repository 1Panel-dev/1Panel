import { defineStore } from 'pinia';
import type { StoreDefinition } from 'pinia';
import piniaPersistConfig from '@/config/pinia-persist';
import { GlobalState } from '../interface';
import { DeviceType } from '@/enums/app';
import i18n, { setActiveLocale } from '@/lang';
import { isMasterOnlyPermissionCode, setMasterOnlyPermissionCodes, toManageCode } from '@/utils/permission-codes';
import { clearPageStateCache } from '@/utils/page-state-cache';
import { loadUpgradeInfo } from '@/api/modules/setting';
import { ResultEnum } from '@/enums/http-enum';
import { defaultPanelCache } from '@/utils/panel-cache';

const CN_DOCS_URL = 'https://docs.fit2cloud.com/1panel';
const INTL_DOCS_URL = 'https://1panel.pro/docs/v2';

let upgradeRequest: ReturnType<typeof loadUpgradeInfo> | undefined;
let upgradeSession = 0;

const GlobalStore = defineStore('GlobalState', {
    state: (): GlobalState => ({
        language: i18n.global.locale.value,
        device: DeviceType.Desktop,
        themeConfig: {
            panelName: '',
            primary: '#005eeb',
            theme: 'auto',
            footer: true,
            themeColor: '',
            title: '',
            logo: '',
            logoWithText: '',
            favicon: '',
            loginImage: '',
            loginBackground: '',
            loginBgType: '',
            loginBtnLinkColor: '',
        },
        // ui
        isFullScreen: false,
        openMenuTabs: false,
        menuAccordion: false,
        panelCache: { ...defaultPanelCache },
        cacheUserID: '',
        watermark: null,
        watermarkShow: false,
        isLoading: false,
        loadingText: '',
        csrfToken: '',
        // auth
        ignoreCaptcha: true,
        agreeLicense: false,
        isLogin: false,
        entrance: '',
        // context
        hasNewVersion: false,
        lastFilePath: '',
        currentDB: '',
        currentPgDB: '',
        currentRedisDB: '',
        currentMongodbDB: '',
        showEntranceWarn: true,
        defaultNetwork: 'all',
        defaultIO: 'all',
        isOnRestart: false,
        // tags
        isAdmin: false,
        permissions: [],
        masterOnlyPermissions: [],
        nodeRoles: [],
        isEnterprise: false,
        isIntl: false,
        docWithRegion: true,
        isOffline: false,
        // license
        isProductPro: false,
        productProExpires: 0,
        isMasterProductPro: false,
        isEnterpriseLicensed: false,
        isEnterpriseLicenseLoaded: false,
        // multi-node
        masterAlias: '',
        currentNode: 'local',
        currentNodeAddr: '',
    }),
    getters: {
        isDarkTheme: (state) =>
            state.themeConfig.theme === 'dark' ||
            (state.themeConfig.theme === 'auto' && window.matchMedia('(prefers-color-scheme: dark)').matches),
        isDarkGoldTheme: (state) => state.themeConfig.primary === '#F0BE96' && state.isProductPro,
        isNodeAdmin: (state) =>
            state.nodeRoles.some((item) => item.nodeName === state.currentNode && item.roleName === 'Node Admin'),
        isAdminOrNodeAdmin: (state) =>
            state.isAdmin ||
            state.nodeRoles.some((item) => item.nodeName === state.currentNode && item.roleName === 'Node Admin'),
        docsUrl: (state) => {
            if (state.docWithRegion) {
                return state.isIntl ? INTL_DOCS_URL : CN_DOCS_URL;
            }
            const lang = state.language.toLowerCase();
            const isChinese = lang === 'zh';
            return isChinese ? CN_DOCS_URL : INTL_DOCS_URL;
        },
        isMaster: (state) => state.currentNode === 'local',
        isMobile: (state) => state.device === DeviceType.Mobile,

        isXpackOrEE: (state) => {
            return (state.isEnterprise && state.isEnterpriseLicensed) || state.isMasterProductPro;
        },
        isEE: (state) => state.isEnterprise && state.isEnterpriseLicensed,
        isMasterPro: (state) => state.isMasterProductPro,
    },
    actions: {
        async checkForUpgrade() {
            const session = upgradeSession;
            this.hasNewVersion = false;
            upgradeRequest ??= loadUpgradeInfo().finally(() => {
                if (session === upgradeSession) {
                    upgradeRequest = undefined;
                }
            });
            const res = await upgradeRequest.catch(() => undefined);
            if (session !== upgradeSession || res?.code !== ResultEnum.SUCCESS || !res.data) {
                return;
            }
            const info = res.data;
            const version = info.latestVersion || info.testVersion || info.newVersion;
            this.hasNewVersion = !!version;
            return { upgradeInfo: info, upgradeVersion: version };
        },
        setScreenFull() {
            this.isFullScreen = !this.isFullScreen;
        },
        setLogStatus(login: boolean) {
            this.isLogin = login;
        },
        setAuthInfo(payload: {
            isAdmin: boolean;
            permissions: string[];
            masterOnlyPermissions?: string[];
            nodeRoles?: Array<{ nodeId: number; nodeName: string; roleId: number; roleName: string }>;
        }) {
            this.isAdmin = !!payload.isAdmin;
            this.permissions = payload.permissions || [];
            this.masterOnlyPermissions = payload.masterOnlyPermissions || [];
            this.nodeRoles = payload.nodeRoles || [];
            setMasterOnlyPermissionCodes(this.masterOnlyPermissions);
        },
        clearAuthInfo() {
            upgradeSession++;
            upgradeRequest = undefined;
            this.hasNewVersion = false;
            clearPageStateCache();
            this.cacheUserID = '';
            this.permissions = [];
            this.masterOnlyPermissions = [];
            this.nodeRoles = [];
            this.isAdmin = false;
            setMasterOnlyPermissionCodes([]);
        },
        hasPermission(permission: string) {
            setMasterOnlyPermissionCodes(this.masterOnlyPermissions);
            const normalizedPermission = permission.trim();
            if (!normalizedPermission) {
                return false;
            }
            if (!this.isMaster && isMasterOnlyPermissionCode(normalizedPermission)) {
                return false;
            }
            if (this.isAdmin) {
                return true;
            }
            if (this.permissions.includes(normalizedPermission)) {
                return true;
            }
            const managePermission = toManageCode(normalizedPermission);
            if (!managePermission) {
                return false;
            }
            if (!this.isMaster && isMasterOnlyPermissionCode(managePermission)) {
                return false;
            }
            return this.permissions.includes(managePermission);
        },
        async updateLanguage(language: string) {
            const activeLocale = await setActiveLocale(language);
            this.language = activeLocale;
            return activeLocale;
        },
        toggleDevice(value: DeviceType) {
            this.device = value;
        },
        getMasterAlias() {
            return this.masterAlias || i18n.global.t('xpack.node.master');
        },
    },
    persist: { ...piniaPersistConfig('GlobalState'), omit: ['hasNewVersion'] },
}) as StoreDefinition<'GlobalState', GlobalState, any, any>;

export default GlobalStore;
