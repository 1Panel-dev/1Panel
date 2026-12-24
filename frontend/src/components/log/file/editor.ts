import { selectAll } from '@codemirror/commands';
import { EditorState, Range, Text } from '@codemirror/state';
import { Decoration, EditorView, keymap } from '@codemirror/view';
import { MAX_HIGHLIGHT_LENGTH, getLogMatches, getLogRules, isMarkup, parseAnsi } from '../custom-highlight/highlight';

const safeColor = /^(?:#[0-9a-f]{6}|rgb\(\d{1,3}, *\d{1,3}, *\d{1,3}\))$/i;

export function createLogEditor(parent: HTMLElement, type: string, onScroll: (event: Event) => void) {
    const rules = getLogRules(type);
    const ansi = new Map<number, ReturnType<typeof parseAnsi>>();
    let pending: string[] | undefined;
    let previous: string[] = [];

    const highlight = (view: EditorView) => {
        const ranges: Range<Decoration>[] = [];
        const doc = view.state.doc;
        let lastLine = 0;
        for (const { from, to } of view.visibleRanges) {
            const end = doc.lineAt(to).number;
            for (let n = Math.max(lastLine + 1, doc.lineAt(from).number); n <= end; n++) {
                lastLine = n;
                const line = doc.line(n);
                if (line.length > MAX_HIGHLIGHT_LENGTH || isMarkup(line.text)) continue;
                let pos = 0;
                for (const token of ansi.get(n) ?? getLogMatches(line.text, rules)) {
                    const start = token.index ?? pos;
                    if (start < pos || !token.text) continue;
                    pos = start + token.text.length;
                    if (!safeColor.test(token.color)) continue;
                    const mark = Decoration.mark({ class: token.type, attributes: { style: 'color: ' + token.color } });
                    ranges.push(mark.range(line.from + start, line.from + pos));
                }
            }
        }
        return Decoration.set(ranges);
    };

    const selectLogs = (view: EditorView) => {
        if (pending) render(pending);
        return selectAll(view);
    };
    const view = new EditorView({
        parent,
        extensions: [
            EditorState.readOnly.of(true),
            EditorView.contentAttributes.of({ 'aria-readonly': 'true', spellcheck: 'false' }),
            keymap.of([
                { key: 'Mod-a', run: selectLogs },
                { key: 'Ctrl-a', run: selectLogs },
            ]),
            EditorView.decorations.of(highlight),
            EditorView.domEventHandlers({
                copy: (_, view) => view.state.selection.main.empty,
                cut: (_, view) => view.state.selection.main.empty,
            }),
            EditorView.updateListener.of(({ selectionSet, state }) => {
                if (pending && selectionSet && state.selection.main.empty) {
                    queueMicrotask(() => {
                        if (pending) update(pending);
                    });
                }
            }),
        ],
    });

    const { scrollDOM } = view;
    scrollDOM.addEventListener('scroll', onScroll);
    const hasSelection = () => !view.state.selection.main.empty;

    function update(lines: string[], shift = 0, browsing = false) {
        // Keep the selected snapshot stable while polling continues in the background.
        if (lines.length && hasSelection()) {
            pending = lines;
            return;
        }
        const { scrollTop, scrollHeight, clientHeight } = scrollDOM;
        const atBottom = scrollHeight - scrollTop - clientHeight <= 50;
        render(lines);
        if (browsing) {
            scrollDOM.scrollTop = scrollTop + shift * view.defaultLineHeight;
        } else if (atBottom) {
            scrollDOM.scrollTop = scrollDOM.scrollHeight;
        }
    }

    function render(lines: string[]) {
        pending = undefined;
        // Only parse the suffix when the polled page has grown.
        const append =
            previous.length > 0 && lines.length >= previous.length && previous.every((line, i) => line === lines[i]);
        if (append && lines.length === previous.length) return;
        const start = append ? previous.length : 0;
        const doc = view.state.doc;
        const text: string[] = append ? [''] : [];
        if (!append) ansi.clear();
        for (let i = start; i < lines.length; i++) {
            const line = lines[i];
            for (let value of line.split('\n')) {
                if (value.length <= MAX_HIGHLIGHT_LENGTH && value.includes('\x1b[') && !isMarkup(value)) {
                    const tokens = parseAnsi(value);
                    ansi.set((append ? doc.lines : 1) + text.length, tokens);
                    value = tokens.map((token) => token.text).join('');
                }
                text.push(value);
            }
        }
        previous = lines;
        const insert = Text.of(text.length ? text : ['']);
        view.dispatch({ changes: { from: append ? doc.length : 0, to: doc.length, insert } });
    }
    const destroy = () => {
        pending = undefined;
        scrollDOM.removeEventListener('scroll', onScroll);
        view.destroy();
    };
    return { scrollDOM, hasSelection, update, destroy };
}
