export interface HostConnectTarget {
    id: number;
    title: string;
}

export interface TerminalConnectionOptions {
    title: string;
    wsID: number;
    nodeName?: string;
    error?: string;
}
