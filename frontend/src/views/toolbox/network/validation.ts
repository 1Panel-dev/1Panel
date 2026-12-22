import type { Toolbox } from '@/api/interface/toolbox';

const hostLabel = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i;
const dnsLabel = /^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/i;
const ipv4Shape = /^(?:\d+\.){3}\d+$/;

// Match Go IP.To4 for IPv4-mapped IPv6 literals.
export function ipFamily(value: string): '4' | '6' | undefined {
    if (ipv4Shape.test(value))
        return value.split('.').every((part) => String(Number(part)) === part && Number(part) <= 255) ? '4' : undefined;
    if (!value.includes(':') || !/^[a-f0-9:.]+$/i.test(value)) return undefined;
    try {
        const normalized = new URL('http://[' + value + ']').hostname;
        return /^\[::ffff:[0-9a-f]+:[0-9a-f]+\]$/.test(normalized) ? '4' : '6';
    } catch {
        return undefined;
    }
}

export const isValidIP = (value: string) => !!ipFamily(value);
export { isValidIP as validResolver };

function isValidHostname(value: string, dns = false) {
    const name = value.replace(/\.$/, '');
    if (ipv4Shape.test(name) || name.includes(':')) return !dns && isValidIP(name);
    const label = dns ? dnsLabel : hostLabel;
    return name.length <= 253 && name.split('.').every((part) => label.test(part));
}

function isValidHttpUrl(value: string) {
    const authority = /^https?:\/\/([^/?#]+)/i.exec(value)?.[1];
    if (!authority || authority.includes('@') || authority.endsWith(':') || /[\s\\]/.test(value)) return false;
    try {
        const url = new URL(value);
        return url.port !== '0' && isValidHostname(url.hostname.replace(/^\[|\]$/g, ''));
    } catch {
        return false;
    }
}

export function validNetworkTarget(type: Toolbox.NetworkTool, target: string, recordType?: string): boolean {
    const value = target.trim();
    if (!value || value.length > 2048) return false;
    if (type === 'http') return isValidHttpUrl(value);
    if (type === 'dns' && recordType === 'PTR' && isValidIP(value)) return true;
    return isValidHostname(value, type === 'dns');
}

export function httpOrigin(target: string) {
    return isValidHttpUrl(target.trim()) ? new URL(target.trim()).origin : '';
}

export function historyParams(params: Toolbox.NetworkCheck) {
    return { ...params, target: params.type === 'http' ? httpOrigin(params.target) : params.target };
}

// Never copy arbitrary HTTP errors: proxy errors can include URLs or credentials.
export function copyableOutput(type: Toolbox.NetworkTool, output: string, failureLabel = '') {
    if (type !== 'http') return output;
    if (failureLabel) return failureLabel;
    const allowed =
        /^(HTTP\/[\d.]+ \d{3}|(?:date|server|content-type|content-length|content-encoding|cache-control|vary|last-modified):)/i;
    return output
        .split('\n')
        .filter((line) => allowed.test(line))
        .join('\n');
}

export function diagnosticStatus(
    type: Toolbox.NetworkTool,
    data: Toolbox.NetworkResult,
): { key: string; tone: 'danger' | 'warning' | 'info' | 'success'; detail?: string } {
    const { status, statusCode, ping, trace, failure } = data;
    if (status === 'timeout') return { key: status, tone: 'danger' };
    if (ping?.received === 0) return { key: 'noReply', tone: 'danger' };
    if (trace?.outcome === 'unreachable') return { key: 'unreachable', tone: 'danger' };
    if (trace?.outcome === 'maxHops') return { key: 'maxHops', tone: 'warning', detail: String(trace.count) };
    if (status === 'failed') return { key: failure || status, tone: 'danger' };
    if (statusCode)
        return {
            key: 'http',
            tone: statusCode >= 400 ? 'danger' : statusCode >= 300 ? 'warning' : 'success',
            detail: [data.protocol, statusCode].filter(Boolean).join(' '),
        };
    if (ping)
        return {
            key: ping.loss ? 'loss' : 'normal',
            tone: ping.loss ? 'warning' : 'success',
            detail: Number(ping.loss.toFixed(1)) + '%',
        };
    if (type === 'traceroute')
        return {
            key: trace?.outcome || 'unconfirmed',
            tone: trace?.outcome === 'reached' ? 'success' : 'warning',
        };
    if (type === 'ping') return { key: 'completed', tone: 'info' };
    return { key: type === 'tcp' ? 'connected' : 'resolved', tone: 'success' };
}

export const formatTiming = (ms?: number) => (ms == null ? '—' : ms < 1 ? '<1 ms' : Math.round(ms) + ' ms');
