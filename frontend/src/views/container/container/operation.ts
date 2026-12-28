import { containerOperator } from '@/api/modules/container';
import i18n from '@/lang';
import { newUUID } from '@/utils/id';

export const containerActions = {
    start: 'commons.operate.start',
    stop: 'commons.operate.stop',
    restart: 'commons.button.restart',
    kill: 'container.kill',
    pause: 'container.pause',
    unpause: 'container.unpause',
};

export const isOperationDisabled = (operation: string, state: string) => {
    switch (operation) {
        case 'start':
            return state === 'running';
        case 'stop':
            return state === 'stopped' || state === 'exited';
        case 'pause':
            return state === 'paused' || state === 'exited';
        case 'unpause':
            return state !== 'paused';
        default:
            return false;
    }
};

export const containerOperationDialog = (
    operation: string,
    names: string[],
    fromApp: boolean,
    openLog: (id: string) => void,
) => {
    const title = i18n.global.t('container.' + operation);
    const helper = fromApp
        ? operation === 'remove'
            ? 'container.containerDeleteHelper'
            : 'container.operatorAppHelper'
        : 'container.operatorHelper';
    return {
        title,
        names,
        msg: i18n.global.t(helper, [title]),
        params: { names, operation },
        api: async (params: { names: string[]; operation: string }) => {
            const taskID = newUUID();
            await containerOperator({ ...params, taskID });
            openLog(taskID);
        },
        successMsg: i18n.global.t('commons.msg.operationSuccess'),
    };
};
