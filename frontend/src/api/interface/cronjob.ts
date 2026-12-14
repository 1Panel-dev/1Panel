import { ReqPage } from '.';
import type { CronjobAlertTriggerMode } from '@/utils/cronjob-alert';

export namespace Cronjob {
    export interface URLItem {
        url: string;
        header: string;
    }
    export interface Search extends ReqPage {
        info: string;
        groupIDs: Array<number>;
        orderBy?: string;
        order?: string;
    }
    export interface CronjobInfo {
        id: number;
        name: string;
        type: string;
        groupID: number;
        specCustom: boolean;
        spec: string;
        specs: Array<string>;
        specObjs: Array<SpecObj>;

        executor: string;
        isExecutorCustom: boolean;
        script: string;
        scriptMode: string;
        isCustom: boolean;
        command: string;
        inContainer: boolean;
        containerName: string;
        user: string;
        scriptID: number;
        appID: string;
        website: string;
        exclusionRules: string;
        ignoreFiles: Array<string>;
        dbType: string;
        dbName: string;
        url: string;
        urlItems: Array<URLItem>;
        isDir: boolean;
        files: Array<Item>;
        sourceDir: string;
        snapshotRule: snapshotRule;
        ignoreAppIDs: Array<number>;
        withImage: boolean;

        websiteList: Array<string>;
        appIdList: Array<string>;
        dbNameList: Array<string>;

        sourceAccounts: Array<string>;
        downloadAccount: string;
        sourceAccountIDs: string;
        downloadAccountID: number;
        sourceAccountItems: Array<number>;

        retainCopies: number;
        ignoreErr: boolean;
        retryTimes: number;
        timeout: number;
        timeoutItem: number;
        timeoutUnit: string;
        status: string;
        lastRecordStatus?: string;
        lastRecordTime?: string;
        secret: string;
        compressType?: string;
        hasAlert: boolean;
        alertCount: number;
        alertTriggerMode?: CronjobAlertTriggerMode;
        alertTitle: string;
        alertMethod: string;
        alertMethodItems: Array<string>;

        scopes: string[];
        args: string;
        argItems: Array<string>;
    }
    export interface Item {
        val: string;
    }
    export interface CronjobOperate {
        id: number;
        name: string;
        groupID: number;
        type: string;
        specCustom: boolean;
        spec: string;
        specs: Array<string>;
        specObjs: Array<SpecObj>;

        scriptID: number;
        appID: string;
        website: string;
        exclusionRules: string;
        dbType: string;
        dbName: string;
        url: string;
        urlItems?: Array<URLItem>;
        isDir: boolean;
        sourceDir: string;
        snapshotRule: snapshotRule;

        //shell
        executor: string;
        scriptMode: string;
        script: string;
        command: string;
        containerName: string;
        user: string;

        sourceAccountIDs: string;
        downloadAccountID: number;
        retainCopies: number;
        retryTimes: number;
        timeout: number;
        ignoreErr: boolean;
        secret: string;
        compressType?: string;

        alertCount: number;
        alertTriggerMode?: CronjobAlertTriggerMode;
        alertTitle: string;
        alertMethod: string;

        scopes?: string[];
        args: string;
    }
    export interface CronjobTrans {
        name: string;
        type: string;
        specCustom: boolean;
        spec: string;
        group: string;

        executor: string;
        scriptMode: string;
        script: string;
        command: string;
        containerName: string;
        user: string;
        url: string;
        urlItems?: Array<URLItem>;

        scriptName: string;
        apps: Array<TransHelper>;
        websites: Array<string>;
        websiteSelectionVersion?: number;
        allWebsites?: boolean;
        websiteGroups?: { name: string; websites: string[] }[];
        dbType: string;
        dbNames: Array<TransHelper>;

        exclusionRules: string;

        isDir: boolean;
        sourceDir: string;

        retainCopies: number;
        retryTimes: number;
        timeout: number;
        ignoreErr: boolean;
        snapshotRule: string;
        secret: string;
        compressType?: string;

        sourceAccounts: Array<string>;
        downloadAccount: string;

        alertCount: number;
        alertTriggerMode?: CronjobAlertTriggerMode;
    }
    export interface TransHelper {
        name: string;
        detailName: string;
    }
    export interface snapshotTransHelper {
        withImage: boolean;
        ignoreApps: Array<TransHelper>;
    }
    export interface snapshotRule {
        withImage: boolean;
        ignoreAppIDs: Array<number>;
    }
    export interface SpecObj {
        specType: string;
        week: number;
        day: number;
        hour: number;
        minute: number;
        second: number;
    }
    export interface CronjobDelete {
        ids: Array<number>;
        cleanData: boolean;
        cleanRemoteData: boolean;
    }
    export interface UpdateStatus {
        id: number;
        status: string;
    }
    export interface Download {
        recordID: number;
        backupAccountID: number;
    }
    export interface ScriptOptions {
        id: number;
        name: string;
        script: string;
    }
    export interface SearchRecord extends ReqPage {
        cronjobID: number;
        startTime: string | Date;
        endTime: string | Date;
        status: string;
    }
    export interface Record {
        skippedCount: number;
        id: number;
        cronjobName?: string;
        taskID: string;
        file: string;
        startTime: string;
        records: string;
        status: string;
        message: string;
        targetPath: string;
        interval: number;
    }

    export interface ScriptInfo {
        id: number;
        name: string;
        script: string;
        groups: string;
        isInteractive: boolean;
        groupList: Array<number>;
        groupBelong: Array<string>;
        description: string;
        createdAt: Date;
    }
    export interface ScriptOperate {
        id: number;
        name: string;
        script: string;
        groups: string;
        description: string;
    }
}
