<template>
    <span v-for="(token, index) in tokens" :key="index" :class="['token', token.type]" :style="{ color: token.color }">
        <span class="whitespace-pre">{{ token.text }}</span>
    </span>
</template>
<script setup lang="ts">
import { computed } from 'vue';
import { MAX_HIGHLIGHT_LENGTH, getLogRules, getLogMatches, isMarkup, parseAnsi, type Token } from './highlight';

const props = defineProps<{
    log: string;
    type: string;
    container?: string;
}>();

const rules = computed(() => getLogRules(props.type, props.container));
const tokens = computed<Token[]>(() => {
    const log = props.log;
    const plain = (text: string) => ({ text, type: 'plain', color: '#666666' });
    if (isMarkup(log)) return [plain(log)];
    if (log.includes('\x1b[')) return parseAnsi(log);
    if (log.length > MAX_HIGHLIGHT_LENGTH) return [plain(log)];

    const matches = getLogMatches(log, rules.value);
    const result: Token[] = [];
    let lastIndex = 0;
    for (const [index, match] of matches.entries()) {
        const prev = matches[index - 1];
        if (prev && match.index < prev.index + prev.text.length) continue;
        if (match.index > lastIndex) result.push(plain(log.slice(lastIndex, match.index)));
        result.push(match);
        lastIndex = match.index + match.text.length;
    }
    if (lastIndex < log.length) result.push(plain(log.slice(lastIndex).replace(/\n?$/, '\n')));
    return result;
});
</script>

<style scoped>
.token {
    font-family: 'JetBrains Mono', Monaco, Menlo, Consolas, 'Courier New', monospace;
    font-size: 14px;
    font-weight: 500;
}

.ip {
    text-decoration: underline;
    text-decoration-style: dotted;
    text-decoration-thickness: 1px;
}
</style>
