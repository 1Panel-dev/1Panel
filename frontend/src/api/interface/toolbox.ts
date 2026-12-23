import { ReqPage } from '.';
import { Cronjob } from './cronjob';

export namespace Toolbox {
    export type NetworkCheck = { target: string; timeout?: number; family?: '' | '4' | '6' } & (
        | { type: 'ping'; count: number }
        | { type: 'traceroute' }
        | { type: 'tcp'; port: number }
        | { type: 'dns'; recordType: string; dnsServer: string }
        | { type: 'http'; followRedirects: boolean }
    );
    export type NetworkTool = NetworkCheck['type'];
    export interface NetworkResult {
        ping?: { sent: number; received: number; loss: number; rtt?: string };
        trace?: { outcome: 'reached' | 'unconfirmed' | 'maxHops' | 'unreachable'; count: number };
        failure?: 'refused' | 'reset' | 'resolution' | 'certificate' | 'unreachable';
        hops?: {
            host: string;
            scheme?: string;
            remoteIP?: string;
            statusCode: number;
            dns?: number;
            tcp?: number;
            tls?: number;
            ttfb?: number;
        }[];
        statusCode?: number;
        protocol?: string;
        status: 'completed' | 'failed' | 'timeout';
        output: string;
        error: string;
        duration: number;
    }

    export interface DeviceLanguage {
        current: string;
        installed: string[];
        packQueryFailed?: boolean;
        missingPacks?: Record<string, string>;
        conflicts?: Record<string, Record<string, string>>;
    }
    export interface DeviceBaseInfo {
        language: string;
        dns: Array<string>;
        hosts: Array<HostHelper>;
        hostname: string;
        ntp: string;
        user: string;
        timeZone: string;
        localTime: string;

        swapMemoryTotal: number;
        swapMemoryAvailable: number;
        swapMemoryUsed: number;
        maxSize: number;

        swapDetails: Array<SwapHelper>;
    }
    export interface SwapHelper {
        path: string;
        size: number;
        used: string;

        isNew: boolean;
    }
    export interface HostHelper {
        ip: string;
        host: string;
    }
    export interface TimeZoneOptions {
        from: string;
        zones: Array<string>;
    }

    export interface CleanData {
        systemClean: Array<CleanTree>;
        backupClean: Array<CleanTree>;
        uploadClean: Array<CleanTree>;
        downloadClean: Array<CleanTree>;
        systemLogClean: Array<CleanTree>;
        containerClean: Array<CleanTree>;
    }
    export interface CleanTree {
        id: string;
        label: string;
        children: Array<CleanTree>;
        type: string;
        name: string;
        size: number;
        isCheck: boolean;
        isRecommend: boolean;
        canDelete: boolean;
    }

    export interface Fail2banBaseInfo {
        isEnable: boolean;
        isActive: boolean;
        isExist: boolean;
        version: string;

        port: number;
        maxRetry: number;
        banTime: string;
        findTime: string;
        banAction: string;
        nftablesSupported: boolean;
        logPath: string;
        mode: string;
    }

    export interface Fail2banSearch {
        status: string;
    }

    export interface Fail2banUpdate {
        key: string;
        value: string;
    }

    export interface Fail2banSet {
        ips: Array<string>;
        operate: string;
    }

    export interface FtpBaseInfo {
        isActive: boolean;
        isExist: boolean;
    }
    export interface FtpInfo {
        id: number;
        user: string;
        password: string;
        status: string;
        path: string;
        description: string;
    }
    export interface FtpCreate {
        user: string;
        password: string;
        path: string;
        description: string;
    }
    export interface FtpUpdate {
        id: number;
        password: string;
        status: string;
        path: string;
        description: string;
    }
    export interface FtpSearchLog extends ReqPage {
        user: string;
        operation: string;
    }
    export interface FtpLog {
        ip: string;
        user: string;
        time: string;
        operation: string;
        status: string;
        size: string;
    }

    export interface ClamBaseInfo {
        canScan?: boolean;
        version: string;
        isActive: boolean;
        isExist: boolean;

        freshVersion: string;
        freshIsExist: boolean;
        freshIsActive: boolean;
    }
    export interface ClamInfo {
        id: number;
        name: string;
        status: string;
        path: string;
        infectedStrategy: string;
        infectedDir: string;
        lastHandleDate: string;
        hasSpec: boolean;
        spec: string;
        specObj: Cronjob.SpecObj;
        timeout: number;
        timeoutItem: number;
        timeoutUnit: string;
        description: string;
        hasAlert: boolean;
        alertCount: number;
        alertTitle: string;
        alertMethod: string;
        alertMethodItems: Array<string>;
    }
    export interface ClamCreate {
        name: string;
        path: string;
        infectedStrategy: string;
        infectedDir: string;
        spec: string;
        timeout: number;
        specObj: Cronjob.SpecObj;
        description: string;
    }
    export interface ClamUpdate {
        id: number;
        name: string;
        path: string;
        infectedStrategy: string;
        infectedDir: string;
        spec: string;
        timeout: number;
        specObj: Cronjob.SpecObj;
        description: string;
    }
    export interface ClamSearchLog extends ReqPage {
        clamID: number;
        startTime: Date;
        endTime: Date;
    }
    export interface ClamRecordReq {
        tail: string;
        clamName: string;
        recordName: string;
    }
    export interface ClamRecord {
        id: number;
        taskID: string;
        scanDate: string;
        scanTime: string;
        infectedFiles: string;
        totalError: string;
        startTime: Date;
        status: string;
        message: string;
    }
}
