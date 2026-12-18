import i18n from '@/lang';

let names: Intl.DisplayNames;
let locale: string;

export function languageLabel(code: string) {
    if (!code || code === 'POSIX' || code.split('.')[0] === 'C') return code || '';
    try {
        if (locale !== i18n.global.locale.value) {
            names = new Intl.DisplayNames(i18n.global.locale.value, { type: 'language', fallback: 'none' });
            locale = i18n.global.locale.value;
        }
        const name = names.of(code.split(/[.@]/)[0].replace('_', '-'));
        if (name) return `${name} (${code})`;
    } catch {
        // Some system locales have no corresponding BCP 47 language tag.
    }
    return code;
}
