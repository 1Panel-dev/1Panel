import type { Toolbox } from '@/api/interface/toolbox';

// Only consume complete SSE lines. XHR progress exposes the accumulated text.
export function networkStream(onChunk: (text: string) => void) {
    let offset = 0;
    let result: Toolbox.NetworkResult | undefined;
    return (text: string) => {
        let end: number;
        while ((end = text.indexOf('\n', offset)) >= 0) {
            const line = text.slice(offset, end);
            offset = end + 1;
            if (!line.startsWith('data:')) continue;
            const event = JSON.parse(line.slice(5));
            if (typeof event.chunk === 'string') onChunk(event.chunk);
            if (event.result) result = event.result;
        }
        return result;
    };
}
