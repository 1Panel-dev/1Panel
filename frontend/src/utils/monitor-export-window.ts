const MINUTE = 60 * 1000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

export interface ExportWindow {
    from: number;
    to: number;
    queryFrom: number;
}

export interface ExportWindowResult<T> {
    data: T;
    load: number;
    overflow?: boolean;
}

export interface ExportWindowOptions<T> {
    start: number;
    end: number;
    fetch: (window: ExportWindow) => Promise<ExportWindowResult<T>>;
    commit: (data: T, window: ExportWindow) => void | Promise<void>;
    onProgress?: (ratio: number, window: ExportWindow) => void;
    isRetryable?: (error: unknown) => boolean;
    signal?: AbortSignal;
    initialSpan?: number;
    minSpan?: number;
    maxSpan?: number;
    targetDuration?: number;
    maxAttempts?: number;
    retryDelay?: number;
    now?: () => number;
    sleep?: (ms: number, signal?: AbortSignal) => Promise<void>;
}

export class ExportAbortedError extends Error {
    constructor() {
        super('export aborted');
        this.name = 'ExportAbortedError';
    }
}

export class ExportWindowError extends Error {
    window: ExportWindow;
    cause: unknown;
    constructor(window: ExportWindow, cause: unknown) {
        super(cause instanceof Error ? cause.message : String((cause as any)?.message ?? cause));
        this.name = 'ExportWindowError';
        this.window = window;
        this.cause = cause;
    }
}

const clamp = (value: number, min: number, max: number) => Math.min(max, Math.max(min, value));

const abortableSleep = (ms: number, signal?: AbortSignal) =>
    new Promise<void>((resolve, reject) => {
        if (signal?.aborted) {
            reject(new ExportAbortedError());
            return;
        }
        const onAbort = () => {
            clearTimeout(timer);
            reject(new ExportAbortedError());
        };
        const timer = setTimeout(() => {
            signal?.removeEventListener('abort', onAbort);
            resolve();
        }, ms);
        signal?.addEventListener('abort', onAbort, { once: true });
    });

export const isTransientRequestError = (error: unknown): boolean => {
    const err = error as any;
    if (err && typeof err.code === 'number') {
        return false;
    }
    const status = err?.response?.status;
    if (typeof status === 'number' && status < 500 && status !== 408 && status !== 429) {
        return false;
    }
    return true;
};

export async function runExportWindows<T>(options: ExportWindowOptions<T>): Promise<void> {
    const { start, end, signal } = options;
    const minSpan = options.minSpan ?? 5 * MINUTE;
    const maxSpan = Math.max(minSpan, options.maxSpan ?? 31 * DAY);
    const targetDuration = options.targetDuration ?? 15 * 1000;
    const maxAttempts = Math.max(1, options.maxAttempts ?? 5);
    const retryDelay = options.retryDelay ?? 1000;
    const isRetryable = options.isRetryable ?? (() => true);
    const now = options.now ?? (() => Date.now());
    const sleep = options.sleep ?? abortableSleep;

    const throwIfAborted = () => {
        if (signal?.aborted) {
            throw new ExportAbortedError();
        }
    };

    let span = clamp(options.initialSpan ?? 6 * HOUR, minSpan, maxSpan);
    let from = start;
    let attempt = 0;
    options.onProgress?.(0, { from: start, to: start, queryFrom: start });
    while (from < end) {
        throwIfAborted();
        const to = Math.min(end, from + span);
        const window: ExportWindow = { from, to, queryFrom: from === start ? start : from - 1 };
        const used = to - from;
        const began = now();
        let result: ExportWindowResult<T>;
        try {
            result = await options.fetch(window);
        } catch (error) {
            throwIfAborted();
            attempt++;
            if (attempt >= maxAttempts || !isRetryable(error)) {
                throw new ExportWindowError(window, error);
            }
            span = Math.max(minSpan, Math.floor(used / 2));
            await sleep(retryDelay * 2 ** (attempt - 1), signal);
            continue;
        }
        throwIfAborted();
        if (result.overflow && used > minSpan) {
            span = Math.max(minSpan, Math.floor(used / Math.max(2, result.load)));
            continue;
        }
        await options.commit(result.data, window);
        throwIfAborted();
        attempt = 0;
        from = to;
        options.onProgress?.(end > start ? (to - start) / (end - start) : 1, window);

        const pressure = Math.max(result.load, (now() - began) / targetDuration);
        const factor = pressure > 0 ? clamp(1 / pressure, 0.25, 4) : 4;
        span = clamp(Math.round(used * factor), minSpan, maxSpan);
    }
}

export function createBoundaryDeduper() {
    let previous = new Set<string>();
    return <R>(rows: R[], key: (row: R) => string): R[] => {
        const current = new Set<string>();
        const kept = rows.filter((row) => {
            const k = key(row);
            if (previous.has(k) || current.has(k)) {
                return false;
            }
            current.add(k);
            return true;
        });
        previous = current;
        return kept;
    };
}
