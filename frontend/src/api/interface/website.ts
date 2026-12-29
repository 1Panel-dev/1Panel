import { CommonModel, ReqPage } from '.';

export namespace Website {
    export interface Website extends CommonModel {
        sslDomainMismatch?: boolean;
        primaryDomain: string;
        type: string;
        alias: string;
        remark: string;
        domains: string[];
        appType: string;
        appInstallId?: number;
        webSiteGroupId: number;
        otherDomains: string;
        defaultServer: boolean;
        protocol: string;
        autoRenew: boolean;
        appinstall?: NewAppInstall;
        webSiteSSL: SSL;
        runtimeID: number;
        rewrite: string;
        user: string;
        group: string;
        IPV6: boolean;
        accessLog?: boolean;
        errorLog?: boolean;
        childSites?: string[];
        dbID: number;
        dbType: string;
        favorite: boolean;
        sortOrder: number;
        streamPorts: string;
        udp: boolean;
    }

    export interface WebsiteDTO extends Website {
        status: string;
        expireDate: string;
        errorLogPath: string;
        accessLogPath: string;
        sitePath: string;
        appName: string;
        runtimeName: string;
        runtimeType: string;
        openBaseDir: boolean;
        algorithm: string;
        servers: NginxUpstreamServer[];
    }

    export interface WebsiteStreamUpdate {
        websiteID: number;
        algorithm: string;
        streamPorts?: string;
        servers: NginxUpstreamServer[];
    }

    export interface WebsiteRes extends CommonModel {
        sslDomainMismatch: boolean;
        protocol: string;
        primaryDomain: string;
        type: string;
        alias: string;
        remark: string;
        status: string;
        expireDate: string;
        sitePath: string;
        appName: string;
        runtimeName: string;
        sslExpireDate: Date;
        favorite: boolean;
        sortOrder: number;
    }

    export interface NewAppInstall {
        name: string;
        appDetailId: number;
        params: any;
    }

    export interface WebSiteSearch extends ReqPage {
        type?: string;
        runtimeType?: string;
        name: string;
        orderBy: string;
        order: string;
        websiteGroupId: number;
    }

    export interface WebsiteSort {
        ids: number[];
    }

    export interface WebsiteFavorite {
        id: number;
        favorite: boolean;
    }

    export interface WebSiteDel {
        id: number;
        deleteApp: boolean;
        deleteBackup: boolean;
        forceDelete: boolean;
    }

    export interface WebSiteCreateReq {
        type: string;
        alias: string;
        remark: string;
        appType: string;
        appInstallId: number;
        webSiteGroupId: number;
        proxy: string;
        proxyType: string;
        ftpUser: string;
        ftpPassword: string;
        taskID: string;
        templateOutputID?: number;
        SSLID?: number;
        enableSSL: boolean;
        createDB?: boolean;
        dbName?: string;
        dbPassword?: string;
        dbFormat?: string;
        dbUser?: string;
        dbHost?: string;
        domains: SubDomain[];
        streamPorts?: string;
        name: string;
        algorithm: string;
        servers: NginxUpstreamServer[];
    }

    export interface WebSiteUpdateReq {
        id: number;
        primaryDomain: string;
        remark: string;
        webSiteGroupId: number;
        expireDate?: string;
        IPV6: boolean;
    }

    export interface WebSiteOp {
        id: number;
        operate: string;
    }

    export interface WebSiteOpLog {
        id: number;
        operate: string;
        logType: string;
    }

    export interface WebSiteLogReq {
        id: number;
        page?: number;
        pageSize?: number;
        logType: string;
    }

    export interface OptionReq {
        types?: string[];
    }

    export interface WebsiteOption {
        webSiteGroupId: number;
        id: number;
        primaryDomain: string;
        alias: string;
    }

    export interface WebSiteLog {
        enable: boolean;
        content: string;
        end: boolean;
        path: string;
    }

    export interface Domain {
        websiteId: number;
        port: number;
        id: number;
        domain: string;
        ssl: boolean;
    }

    export interface DomainCreate {
        websiteID: number;
        domains: SubDomain[];
    }

    export interface DomainUpdate {
        id: number;
        ssl: boolean;
    }

    interface SubDomain {
        allowFirewall?: boolean;
        domain: string;
        port: number;
        ssl: boolean;
    }

    export interface DomainDelete {
        id: number;
    }

    export interface NginxConfigReq {
        operate: string;
        websiteId: number;
        scope: string;
        params?: any;
    }

    export interface NginxScopeReq {
        websiteId: number;
        scope: string;
    }

    export interface NginxParam {
        name: string;
        params: string[];
    }

    export interface NginxScopeConfig {
        enable: boolean;
        params: NginxParam[];
    }

    export interface DnsAccount extends CommonModel {
        recordManagement?: boolean;
        name: string;
        type: string;
        authorization: object;
    }

    export interface DnsAccountCreate {
        name: string;
        type: string;
        authorization: object;
    }

    export interface DnsAccountUpdate {
        id: number;
        name: string;
        type: string;
        authorization: object;
    }

    export interface DnsZone {
        id: string;
        name: string;
        commentLimit?: number;
    }

    export interface DnsZoneSearch {
        accountId: number;
    }

    export interface DnsRecord {
        revision?: string;
        id: string;
        name: string;
        type: string;
        value: string;
        ttl: number;
        priority: number;
        proxied: boolean;
        remark: string;
        line?: string;
        status?: string;
        alias?: boolean;
        readOnly?: boolean;
        deleteProtected?: boolean;
        setIdentifier?: string;
    }

    export interface DnsRecordSearch {
        accountId: number;
        zoneId: string;
        zoneName: string;
    }

    export interface DnsRecordOperate extends DnsRecordSearch {
        revision?: string;
        id?: string;
        name: string;
        type: string;
        value: string;
        ttl: number;
        priority: number;
        proxied: boolean;
        remark: string;
    }

    export interface DnsRecordDelete extends DnsRecordSearch {
        revision?: string;
        id: string;
        name: string;
        type: string;
    }

    export interface SSL extends CommonModel {
        primaryDomain: string;
        privateKey: string;
        pem: string;
        otherDomains: string;
        certURL: string;
        type: string;
        issuerName: string;
        expireDate: string;
        startDate: string;
        provider: string;
        websites?: Website.Website[];
        autoRenew: boolean;
        acmeAccountId: number;
        status: string;
        domains: string;
        description: string;
        dnsAccountId?: number;
        pushDir: boolean;
        dir: string;
        keyType: string;
        nameserver1: string;
        nameserver2: string;
        disableCNAME: boolean;
        skipDNS: boolean;
        execShell: boolean;
        shell: string;
        pushNode: boolean;
        nodes: string;
        syncDir?: string;
        privateKeyPath: string;
        certPath: string;
        isIP: boolean;
    }

    export interface SSLDTO extends SSL {
        logPath: string;
    }

    export interface SSLCreate {
        primaryDomain: string;
        otherDomains: string;
        provider: string;
        acmeAccountId: number;
        dnsAccountId: number;
        id?: number;
        description: string;
        isIP: boolean;
    }

    export interface SSLApply {
        websiteId: number;
        SSLId: number;
    }

    export interface SSLRenew {
        SSLId: number;
    }

    export interface SSLUpdate {
        id: number;
        autoRenew: boolean;
        description: string;
        primaryDomain: string;
        otherDomains: string;
        acmeAccountId: number;
        provider: string;
        dnsAccountId?: number;
        keyType: string;
        pushDir: boolean;
        dir: string;
        pushNode?: boolean;
        nodes?: string;
    }

    export interface SSLExecute {
        updatedAt: string;
        id: number;
        pushDir: boolean;
        execShell: boolean;
    }

    export interface SSLPush {
        id: number;
        pushNode: boolean;
        nodes: string;
        syncDir?: string;
        taskID: string;
    }

    export interface AcmeAccount extends CommonModel {
        email: string;
        url: string;
        type: string;
        keyType: string;
        useProxy: boolean;
    }

    export interface AcmeAccountCreate {
        email: string;
        useProxy: boolean;
    }

    export interface AcmeAccountUpdate {
        id: number;
        useProxy: boolean;
    }

    export interface DNSResolveReq {
        acmeAccountId: number;
        websiteSSLId: number;
    }

    export interface DNSResolve {
        resolve: string;
        value: string;
        domain: string;
        err: string;
    }

    export interface SSLReq {
        name?: string;
        acmeAccountID?: string;
    }

    export interface HTTPSReq {
        websiteId: number;
        enable: boolean;
        websiteSSLId?: number;
        type: string;
        certificate?: string;
        privateKey?: string;
        httpConfig: string;
        httpsRedirectPort?: number | null;
        SSLProtocol: string[];
        algorithm: string;
        http3: boolean;
    }

    export interface HTTPSConfig {
        enable: boolean;
        SSL: SSL;
        httpConfig: string;
        globalRedirectPort: number;
        siteRedirectPort?: number | null;
        redirectPortManaged: boolean;
        SSLProtocol: string[];
        algorithm: string;
        hsts: boolean;
        hstsIncludeSubDomains: boolean;
        httpsPort?: string;
        http3: boolean;
    }

    export interface BatchSetHttps {
        ids: number[];
        taskID: string;
        enable: boolean;
        websiteSSLId?: number;
        type: string;
        certificate?: string;
        privateKey?: string;
        httpConfig: string;
        SSLProtocol: string[];
        algorithm: string;
        http3: boolean;
    }

    export interface CheckReq {
        installIds?: number[];
    }

    export interface CheckRes {
        name: string;
        status: string;
        version: string;
        appName: string;
    }

    export interface DelReq {
        id: number;
    }

    export interface NginxUpdate {
        id: number;
        content: string;
    }

    export interface DefaultServerUpdate {
        id: number;
    }
    export interface RewriteReq {
        websiteID: number;
        name: string;
    }

    export interface RewriteRes {
        content: string;
    }

    export interface RewriteUpdate {
        websiteID: number;
        name: string;
        content: string;
    }

    export interface CustomRewrite {
        operate: string;
        name: string;
        content: string;
    }

    export interface DirUpdate {
        id: number;
        siteDir: string;
    }

    export interface DirPermissionUpdate {
        id: number;
        user: string;
        group: string;
    }

    export interface ProxyReq {
        id: number;
    }

    export interface ProxyConfig {
        serviceStatus?: 'healthy' | 'unhealthy' | 'stopped' | 'unknown';
        id: number;
        operate: string;
        enable: boolean;
        cache: boolean;
        cacheTime: number;
        cacheUnit: string;
        serverCacheTime: number;
        serverCacheUnit: string;
        name: string;
        modifier: string;
        match: string;
        proxyPass: string;
        proxyHost: string;
        filePath?: string;
        replaces?: ProxReplace;
        content?: string;
        proxyAddress?: string;
        proxyProtocol?: string;
        sni?: boolean;
        proxySSLName: string;
        sslVerify?: boolean;
        cors: boolean;
        allowOrigins: string;
        allowMethods: string;
        allowHeaders: string;
        allowCredentials: boolean;
        preflight: boolean;
        browserCache?: 'enable' | 'disable' | 'noModify';
    }

    export interface ProxyDel {
        id: number;
        name: string;
    }

    export interface ProxyStatusUpdate {
        id: number;
        name: string;
        status: string;
    }

    export interface ProxReplace {
        [key: string]: string;
    }

    export interface ProxyFileUpdate {
        websiteID: number;
        name: string;
        content: string;
    }

    export interface AuthReq {
        websiteID: number;
    }

    export interface NginxAuth {
        username: string;
        remark: string;
    }

    export interface AuthConfig {
        enable: boolean;
        items: NginxAuth[];
    }

    export interface NginxAuthConfig {
        websiteID: number;
        operate: string;
        username: string;
        password: string;
        remark: string;
        scope: string;
        path?: '';
        name?: '';
    }

    export interface NginxPathAuthConfig {
        websiteID: number;
        operate: string;
        path: string;
        username: string;
        password: string;
        name: string;
    }

    export interface LeechConfig {
        enable: boolean;
        cache: boolean;
        cacheTime: number;
        cacheUint: string;
        extends: string;
        return: string;
        serverNames: string[];
        noneRef: boolean;
        logEnable: boolean;
        blocked: boolean;
        websiteID?: number;
    }

    export interface LeechReq {
        websiteID: number;
    }

    export interface WebsiteReq {
        websiteID: number;
    }

    export interface RedirectConfig {
        operate: string;
        websiteID: number;
        domains?: string[];
        enable: boolean;
        name: string;
        keepPath: boolean;
        type: string;
        redirect: string;
        path?: string;
        target: string;
        redirectRoot?: boolean;
        filePath?: string;
        content?: string;
    }

    export interface RedirectFileUpdate {
        websiteID: number;
        name: string;
        content: string;
    }

    export interface BatchPHPVersionChange {
        createIndexFile?: boolean;
        ids: number[];
        runtimeID: number;
    }

    export interface BatchPHPVersionResult {
        id: number;
        domain: string;
        status: 'success' | 'failed' | 'skipped';
        message: string;
    }

    export interface PHPVersionChange {
        websiteID: number;
        runtimeID: number;
        createIndexFile?: boolean;
    }

    export interface DirConfig {
        dirs: string[];
        user: string;
        userGroup: string;
        msg: string;
    }

    export interface SSLUpload {
        privateKey: string;
        certificate: string;
        privateKeyPath: string;
        certificatePath: string;
        type: string;
        sslID: number;
        description?: string;
        pushNode?: boolean;
        nodes?: string;
    }

    export interface SSLObtain {
        ID: number;
    }

    export interface CA extends CommonModel {
        name: string;
        csr: string;
        privateKey: string;
        keyType: string;
    }

    export interface CACreate {
        name: string;
        commonName: string;
        country: string;
        organization: string;
        organizationUint: string;
        keyType: string;
        province: string;
        city: string;
    }

    export interface CADTO extends CA {
        commonName: string;
        country: string;
        organization: string;
        organizationUint: string;
        province: string;
        city: string;
    }

    export interface SSLObtainByCA {
        autoRenew: boolean;
        execShell: boolean;
        shell: string;
        id: number;
        domains: string;
        keyType: string;
        time: number;
        unit: string;
        pushDir: boolean;
        dir: string;
        description: string;
        pushNode?: boolean;
        nodes?: string;
    }

    export interface RenewSSLByCA {
        SSLID: number;
    }

    export interface SSLDownload {
        id: number;
    }

    export interface WebsiteHtml {
        content: string;
    }
    export interface WebsiteHtmlUpdate {
        type: string;
        content: string;
        sync: boolean;
    }

    export interface NginxUpstream {
        name: string;
        algorithm: string;
        servers: NginxUpstreamServer[];
        content?: string;
        websiteID?: number;
    }

    export interface NginxUpstreamFile {
        name: string;
        content: string;
        websiteID: number;
    }

    export interface LoadBalanceReq {
        websiteID: number;
        name: string;
        algorithm: string;
        servers: NginxUpstreamServer[];
    }

    interface NginxUpstreamServer {
        server: string;
        weight: number;
        failTimeout: number;
        failTimeoutUnit: string;
        maxFails: number;
        maxConns: number;
        flag: string;
    }

    export interface LoadBalanceDel {
        websiteID: number;
        name: string;
    }

    export interface WebsiteLBUpdateFile {
        websiteID: number;
        name: string;
        content: string;
    }

    export interface WebsiteCacheConfig {
        open: boolean;
        cacheLimit: number;
        cacheLimitUnit: string;
        shareCache: number;
        shareCacheUnit: string;
        cacheExpire: number;
        cacheExpireUnit: string;
    }

    export interface WebsiteRealIPConfig {
        open: boolean;
        ipFrom: string;
        ipHeader: string;
        ipOther: string;
    }

    export interface WebsiteResource {
        name: string;
        type: string;
        resourceID: number;
        detail: any;
    }

    export interface WebsiteDatabase {
        type: string;
        databaseID: number;
        websiteID: number;
        from: string;
        databaseName: number;
    }

    export interface ChangeDatabase {
        websiteID: number;
        databaseID: number;
        databaseType: string;
    }

    export interface CrossSiteAccessOp {
        websiteID: number;
        operation: string;
    }

    export interface ExecComposer {
        websiteID: number;
        command: string;
        extCommand?: string;
        mirror: string;
        dir: string;
        user: string;
        taskID: string;
    }

    export interface BatchOperate {
        ids: number[];
        operate: string;
        taskID: string;
    }

    export interface CorsConfig {
        cors: boolean;
        allowOrigins: string;
        allowMethods: string;
        allowHeaders: string;
        allowCredentials: boolean;
        preflight: boolean;
    }

    export interface CorsConfigReq extends CorsConfig {
        websiteID: number;
    }

    export interface BatchSetGroup {
        ids: number[];
        groupID: number;
    }

    export interface TemplateVariable {
        key: string;
        label: string;
        type: 'text' | 'textarea' | 'number' | 'select' | 'color';
        default: string;
        options: string;
        required: boolean;
    }

    export interface Template extends CommonModel {
        name: string;
        type: string;
        content: string;
        filePath: string;
        variables: string;
        remark: string;
    }

    export interface TemplateSearch extends ReqPage {
        name: string;
        type: string;
    }

    export interface TemplateCreate {
        name: string;
        type: string;
        content: string;
        filePath: string;
        variables: string;
        remark: string;
    }

    export interface TemplateUpdate {
        id: number;
        name: string;
        type: string;
        content: string;
        filePath: string;
        variables: string;
        remark: string;
    }

    export interface TemplateOutput extends CommonModel {
        name: string;
        templateID: number;
        templateType: string;
        variableValues: string;
        outputPath: string;
    }

    export interface TemplateOutputDTO extends TemplateOutput {
        templateName: string;
    }

    export interface TemplateOutputSearch extends ReqPage {
        templateID: number;
    }

    export interface TemplateOutputCreate {
        templateID: number;
        name: string;
        variableValues: Record<string, string>;
    }

    export interface PreviewReq {
        templateID: number;
        variableValues: Record<string, string>;
    }

    export interface PreviewDTO {
        html: string;
    }
}
