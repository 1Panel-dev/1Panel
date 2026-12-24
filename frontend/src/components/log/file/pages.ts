export const MAX_LOG_LINES = 3000;

// Replace a polled page in place. Equal lines on different pages are distinct log entries.
export function updateLogPages(pages: Map<number, string[]>, page: number, lines: string[], pageSize: number) {
    const prepend = pages.size > 0 && page < Math.min(...pages.keys());
    pages.set(page, lines);
    const keys = [...pages.keys()].sort((a, b) => a - b);
    let shift = prepend ? lines.length : 0;
    if (keys.length * pageSize > MAX_LOG_LINES) {
        const removed = prepend ? keys.pop() : keys.shift();
        if (!prepend) shift -= pages.get(removed).length;
        pages.delete(removed);
    }
    return {
        first: keys[0],
        last: keys[keys.length - 1],
        lines: keys.flatMap((key) => pages.get(key)),
        shift,
    };
}
