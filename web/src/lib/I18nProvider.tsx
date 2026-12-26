import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react';
import { dictionaries, I18nContext, resolveLocale, STORAGE_KEY, type Locale } from './i18n';

export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(() => {
    try {
      return resolveLocale(window.localStorage.getItem(STORAGE_KEY));
    } catch { return 'en'; }
  });

  const setLocale = useCallback((next: Locale) => {
    setLocaleState(next);
    try { window.localStorage.setItem(STORAGE_KEY, next); } catch { /* ignore */ }
    document.documentElement.lang = next;
  }, []);

  useEffect(() => { document.documentElement.lang = locale; }, [locale]);

  const t = useCallback((key: string) => {
    const d = dictionaries[locale];
    if (d[key] !== undefined) return d[key];
    if (dictionaries.en[key] !== undefined) return dictionaries.en[key];
    return key;
  }, [locale]);

  const value = useMemo(() => ({ locale, setLocale, t }), [locale, setLocale, t]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}
