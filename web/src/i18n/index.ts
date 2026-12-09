// Lightweight i18n hook (zh-CN first, extensible to en-US / ja-JP / ko-KR)
export type Locale = 'zh-CN' | 'en-US';

const dicts: Record<Locale, Record<string, string>> = {
  'zh-CN': {},
  'en-US': {},
};

let currentLocale: Locale = 'zh-CN';

export function setLocale(locale: Locale) {
  currentLocale = locale;
}

export function getLocale(): Locale {
  return currentLocale;
}

export function t(key: string, params?: Record<string, string | number>): string {
  let out = dicts[currentLocale]?.[key] || key;
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      out = out.split(`{${k}}`).join(String(v));
    }
  }
  return out;
}
