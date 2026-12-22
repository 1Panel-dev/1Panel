import type { Toolbox } from '@/api/interface/toolbox';

const hostLabel = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/i;
const dnsLabel = /^[a-z0-9_](?:[a-z0-9_-]{0,61}[a-z0-9_])?$/i;

export function validNetworkTarget(type: Toolbox.NetworkTool, target: string): boolean {
    const value = target.trim();
    if (!value || value.length > 2048) return false;
    try {
        if (type === 'http') {
            if (!/^https?:\/\/[^/?#]+/i.test(value) || /[\s\\]/.test(value)) return false;
            const authority = value.split('/')[2].split(/[?#]/)[0];
            const url = new URL(value);
            return (
                !authority.includes('@') &&
                !authority.endsWith(':') &&
                url.port !== '0' &&
                validNetworkTarget('ping', url.hostname.replace(/^\[|\]$/g, ''))
            );
        }
        if (value.includes(':')) {
            return type !== 'dns' && /^[a-f0-9:.]+$/i.test(value) && !!new URL('http://[' + value + ']').hostname;
        }
        const name = value.replace(/\.$/, '');
        if (/^(?:\d+\.){3}\d+$/.test(name)) {
            return (
                type !== 'dns' && name.split('.').every((part) => String(Number(part)) === part && Number(part) <= 255)
            );
        }
        const label = type === 'dns' ? dnsLabel : hostLabel;
        return name.length <= 253 && name.split('.').every((part) => label.test(part));
    } catch {
        return false;
    }
}

export const validResolver = (value: string) =>
    (value.includes(':') || /^(?:\d+\.){3}\d+$/.test(value)) && validNetworkTarget('tcp', value);

export function historyParams(params: Toolbox.NetworkCheck) {
    return { ...params, target: params.type === 'http' ? new URL(params.target).origin : params.target };
}

// Copy only standard diagnostic headers. Custom headers, cookies and redirect URLs may contain credentials.
export function copyableOutput(type: Toolbox.NetworkTool, output: string) {
    if (type !== 'http') return output;
    return output
        .split('\n')
        .filter((line) =>
            /^(HTTP\/[\d.]+ \d{3}|(?:date|server|content-type|content-length|content-encoding|cache-control|vary|last-modified):)/i.test(
                line,
            ),
        )
        .join('\n');
}
