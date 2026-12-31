export function commentLength(value = ''): number {
    return Array.from(value).length;
}

export function validMultiValueMX(value = ''): boolean {
    const lines = value
        .trim()
        .split(/\n/)
        .filter((line) => line.trim());
    return (
        lines.length > 0 &&
        lines.every((line) => {
            const match = /^(\d+)\s+\S+$/.exec(line.trim());
            return !!match && Number(match[1]) <= 65535;
        })
    );
}

export function isPrivateIPAddress(value = ''): boolean {
    let addr = value.trim().toLowerCase();
    if (!addr) {
        return false;
    }
    if (addr.startsWith('::ffff:') && addr.includes('.')) {
        addr = addr.slice('::ffff:'.length);
    }
    if (addr.includes(':')) {
        return addr === '::1' || /^(f[cd]|fe[89ab])/.test(addr);
    }
    const parts = addr.split('.').map(Number);
    if (parts.length !== 4 || parts.some((part) => !Number.isInteger(part) || part < 0 || part > 255)) {
        return false;
    }
    const [a, b] = parts;
    return (
        a === 0 ||
        a === 10 ||
        a === 127 ||
        (a === 100 && b >= 64 && b <= 127) ||
        (a === 169 && b === 254) ||
        (a === 172 && b >= 16 && b <= 31) ||
        (a === 192 && b === 168)
    );
}
