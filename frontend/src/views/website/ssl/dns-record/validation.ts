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
