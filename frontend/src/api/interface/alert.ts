import { CommonModel, ReqPage } from '@/api/interface';
import type { CronjobAlertTriggerMode } from '@/utils/cronjob-alert';

export namespace Alert {
    export interface AlertInfo extends CommonModel {
        type: string;
        subType: string;
        cycle: number;
        count: number;
        interval: number;
        method: string;
        title: string;
        taskName?: string;
        project: string;
        status: string;
        sendCount: number;
        sendMethod: string[];
        advancedParams: string;
        alertTriggerMode?: CronjobAlertTriggerMode;
        createUser?: string;
        updateUser?: string;
    }

    export interface AlertDetail {
        type: string;
        subType?: string;
        licenseId: string;
        title: string;
        project: string;
        method: string;
        params: { index: string; key: string; value: string }[] | string;
    }

    export interface AlertUpdateStatusReq {
        id: number;
        status: string;
    }

    export interface ClusterBackupAlert {
        planID: number;
        planName: string;
        alertCount: number;
        alertMethod: string;
        alertTriggerMode: CronjobAlertTriggerMode;
        enabled: boolean;
        canManage: boolean;
        canReassign?: boolean;
        canDelete?: boolean;
        createdAt: string;
        updatedAt?: string;
        createUser?: string;
        updateUser?: string;
    }

    export interface ClusterBackupAlertUpdate {
        create?: boolean;
        targetPlanID?: number;
        enabled?: boolean;
        updatedAt?: string;
        alertCount?: number;
        alertMethod?: string;
        alertTriggerMode?: CronjobAlertTriggerMode;
    }

    export interface AlertLog extends CommonModel {
        alertId: number;
        alertDetail: AlertDetail;
        alertRule: AlertInfo & { nodeFailures?: { name: string; reason: string }[] };
        count: number;
        message: string;
        status: string;
        method: string;
    }

    export interface DisksDTO {
        path: string;
        type: string;
        device: string;
        total: number;
        free: number;
        used: number;
        usedPercent: number;
        inodesTotal: number;
        inodesUsed: number;
        inodesFree: number;
        inodesUsedPercent: number;
    }

    export interface AlertSearch extends ReqPage {
        type: string;
        status: string;
        method: string;
        orderBy: string;
        order: string;
    }

    export interface AlertCreateReq {
        type: string;
        cycle: number;
        count: number;
        interval: number;
        method: string;
        title: string;
        project: string;
        status: string;
        sendCount: number;
        advancedParams?: string;
    }

    export interface AlertUpdateReq extends CommonModel {
        type: string;
        cycle: number;
        count: number;
        interval: number;
        method: string;
        title: string;
        project: string;
        status: string;
        sendCount: number;
        advancedParams?: string;
    }

    export interface DelReq {
        id: number;
    }

    export interface AlertLogSearch extends ReqPage {
        status: string;
        count: number;
    }

    export interface AlertLogId {
        id: number;
    }

    export interface ClamsDTO {
        id: number;
        name: string;
        status: string;
        path: string;
        createdAt: string;
        updatedAt: string;
    }

    export interface CronJobDTO {
        id: number;
        name: string;
        type: string;
        status: string;
        createdAt: string;
        updatedAt: string;
    }

    export interface CronJobReq {
        name: string;
        type: string;
        status: string;
    }

    export interface AlertSmsReq {
        licenseId: string;
    }

    export interface AlertSmsDTO {
        name: string;
        total: number;
        used: number;
    }

    export interface AlertConfigInfo extends CommonModel {
        type: string;
        title: string;
        config: string;
        status: string;
        createUser?: string;
        updateUser?: string;
    }

    export interface AlertConfigPageReq {
        page: number;
        pageSize: number;
        excludeTypes?: string[];
    }

    export interface AlertConfigFilterReq {
        excludeTypes?: string[];
    }

    export interface AlertConfigUpdateReq {
        id: number;
        revision?: string;
        type: string;
        title: string;
        config: string;
        status: string;
        displayName: string;
    }

    export interface AlertConfigStatusReq {
        id: number;
        status: string;
    }

    export interface AlertConfigTest {
        id?: number;
        type: 'email';
        config: string;
        host: string;
        port: number;
        sender: string;
        userName: string;
        password: string;
        displayName: string;
        encryption: string;
        recipient: string;
    }

    export interface AlertConfigCustomTest {
        id?: number;
        type: 'custom';
        config: string;
    }

    export interface AlertConfigCustomTestResult {
        success: boolean;
        statusCode?: number;
        duration?: number;
        message?: string;
        response?: string;
    }

    export interface CommonAlertConfig {
        id?: number;
        type: string;
        title: string;
        status: string;
        config: CommonConfig;
    }

    export interface CommonConfig {
        isOffline?: string;
        alertDailyNum?: number;
        alertSendTimeRange?: string;
    }

    export interface EmailConfig {
        id?: number;
        type: string;
        title: string;
        status: string;
        config: {
            status?: string;
            sender?: string;
            userName?: string;
            password?: string;
            displayName?: string;
            host?: string;
            port?: number;
            encryption?: string;
            recipient?: string;
            recipients?: string[];
        };
    }

    export interface SmsConfig {
        id?: number;
        type: string;
        title: string;
        status: string;
        config: {
            displayName?: string;
            phone?: string;
            alertDailyNum?: number;
        };
    }

    export interface WebhookConfig {
        id?: number;
        type: string;
        title: string;
        status: string;
        config: {
            displayName?: string;
            url?: string;
            webhooks?: WebhookItem[];
        };
    }

    export interface WebhookItem {
        displayName: string;
        url: string;
    }
}
