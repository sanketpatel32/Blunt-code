import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';

export type Locale = 'en' | 'es' | 'fr' | 'de' | 'ja' | 'hi';
export const LOCALES: { value: Locale; label: string; name: string }[] = [
  { value: 'en', label: 'EN', name: 'English' },
  { value: 'es', label: 'ES', name: 'Español' },
  { value: 'fr', label: 'FR', name: 'Français' },
  { value: 'de', label: 'DE', name: 'Deutsch' },
  { value: 'ja', label: 'JA', name: '日本語' },
  { value: 'hi', label: 'HI', name: 'हिन्दी' },
];

const STORAGE_KEY = 'bluntcode.lang';

type Dict = Record<string, string>;

const en: Dict = {
  'nav.home': 'Home',
  'nav.workspaces': 'Workspaces',
  'nav.search': 'Search',
  'nav.tools': 'Tools',
  'nav.pentest': 'Pentest',
  'nav.settings': 'Settings',
  'nav.cli': 'CLI Docs',
  'nav.rules': 'Rules',
  'nav.about': 'About',
  'nav.more': 'More',
  'category.lint': 'Lint',
  'category.style': 'Style',
  'category.security': 'Security',
  'category.pentest': 'Pentest',
  'category.secrets': 'Secrets',
  'category.maintainability': 'Maintainability',
  'category.dependencies': 'Dependencies',
  'category.container': 'Container',
  'category.iac': 'IaC',
  'category.license': 'License',
  'nav.dashboard': 'Dashboard',
  'nav.report': 'Report',
  'nav.workspace': 'Workspace',
  'nav.scan': 'Scan',
  'common.loading': 'Loading…',
  'common.closeApp': 'Close app',
  'common.addWorkspace': 'Add workspace',
  'common.add': 'Add',
  'common.themeLight': 'Light',
  'common.themeDark': 'Dark',
  'common.switchToLight': 'Switch to light theme',
  'common.switchToDark': 'Switch to dark theme',
  'common.shortcuts': 'Keyboard shortcuts',
  'common.commands': 'Commands',
  'common.language': 'Language',
  'dashboard.title': 'Workspaces',
  'dashboard.subtitle': 'Run a local scan, then follow every result in one place.',
  'dashboard.overview': 'Overview',
  'dashboard.recentActivity': 'Recent activity',
  'dashboard.recentProjects': 'Recent projects',
  'dashboard.scanLatest': 'Scan latest workspace',
  'report.title': 'Report',
  'workspace.title': 'Workspace',
  'scan.title': 'Scan',
  'scan.liveUpdates': 'Live updates',
  'settings.title': 'Settings',
  'settings.general': 'General',
  'settings.analysis': 'Analysis',
  'settings.privacy': 'Privacy',
  'settings.dataFolders': 'Data folders',
  'settings.storageCleanup': 'Storage & Cleanup',
  'settings.server': 'Server',
  'settings.saving': 'Saving settings…',
  'settings.translationScope': 'Translation currently covers navigation and key headings; detailed settings and analyzer output remain in English.',
  'tools.title': 'Tools',
  'common.noAccount': 'No account. No telemetry.',
};

const es: Dict = {
  'nav.home': 'Inicio',
  'nav.workspaces': 'Espacios',
  'nav.search': 'Buscar',
  'nav.tools': 'Herramientas',
  'nav.settings': 'Ajustes',
  'nav.rules': 'Reglas',
  'nav.about': 'Acerca',
  'nav.more': 'Más',
  'nav.dashboard': 'Panel',
  'nav.report': 'Informe',
  'nav.workspace': 'Espacio',
  'nav.scan': 'Análisis',
  'common.loading': 'Cargando…',
  'common.closeApp': 'Cerrar app',
  'common.addWorkspace': 'Añadir espacio',
  'common.add': 'Añadir',
  'common.themeLight': 'Claro',
  'common.themeDark': 'Oscuro',
  'common.switchToLight': 'Cambiar a tema claro',
  'common.switchToDark': 'Cambiar a tema oscuro',
  'common.shortcuts': 'Atajos de teclado',
  'common.commands': 'Comandos',
  'common.language': 'Idioma',
  'dashboard.title': 'Espacios',
  'dashboard.subtitle': 'Ejecuta un análisis local y sigue cada resultado en un solo lugar.',
  'dashboard.overview': 'Resumen',
  'dashboard.recentActivity': 'Actividad reciente',
  'dashboard.recentProjects': 'Proyectos recientes',
  'dashboard.scanLatest': 'Analizar último espacio',
  'report.title': 'Informe',
  'workspace.title': 'Espacio',
  'scan.title': 'Análisis',
  'scan.liveUpdates': 'En vivo',
  'settings.title': 'Ajustes',
  'settings.general': 'General',
  'settings.analysis': 'Análisis',
  'settings.privacy': 'Privacidad',
  'settings.dataFolders': 'Carpetas de datos',
  'settings.storageCleanup': 'Almacenamiento y limpieza',
  'settings.server': 'Servidor',
  'settings.saving': 'Guardando ajustes…',
  'settings.translationScope': 'La traducción cubre actualmente la navegación y los encabezados principales; la configuración detallada y la salida de los analizadores permanecen en inglés.',
  'tools.title': 'Herramientas',
  'common.noAccount': 'Sin cuenta. Sin telemetría.',
};

const fr: Dict = {
  'nav.home': 'Accueil',
  'nav.workspaces': 'Espaces',
  'nav.search': 'Rechercher',
  'nav.tools': 'Outils',
  'nav.settings': 'Paramètres',
  'nav.rules': 'Règles',
  'nav.about': 'À propos',
  'nav.more': 'Plus',
  'nav.dashboard': 'Tableau de bord',
  'nav.report': 'Rapport',
  'nav.workspace': 'Espace',
  'nav.scan': 'Analyse',
  'common.loading': 'Chargement…',
  'common.closeApp': 'Fermer',
  'common.addWorkspace': 'Ajouter un espace',
  'common.add': 'Ajouter',
  'common.themeLight': 'Clair',
  'common.themeDark': 'Sombre',
  'common.switchToLight': 'Passer au thème clair',
  'common.switchToDark': 'Passer au thème sombre',
  'common.shortcuts': 'Raccourcis',
  'common.commands': 'Commandes',
  'common.language': 'Langue',
  'dashboard.title': 'Espaces',
  'dashboard.subtitle': 'Lancez une analyse locale et suivez chaque résultat au même endroit.',
  'dashboard.overview': 'Aperçu',
  'dashboard.recentActivity': 'Activité récente',
  'dashboard.recentProjects': 'Projets récents',
  'dashboard.scanLatest': 'Analyser le dernier espace',
  'report.title': 'Rapport',
  'workspace.title': 'Espace',
  'scan.title': 'Analyse',
  'scan.liveUpdates': 'Direct',
  'settings.title': 'Paramètres',
  'settings.general': 'Général',
  'settings.analysis': 'Analyse',
  'settings.privacy': 'Confidentialité',
  'settings.dataFolders': 'Dossiers de données',
  'settings.storageCleanup': 'Stockage et nettoyage',
  'settings.server': 'Serveur',
  'settings.saving': 'Enregistrement des paramètres…',
  'settings.translationScope': 'La traduction couvre actuellement la navigation et les principaux titres ; les réglages détaillés et les résultats des analyseurs restent en anglais.',
  'tools.title': 'Outils',
  'common.noAccount': 'Sans compte. Sans télémétrie.',
};

const de: Dict = {
  'nav.home': 'Start',
  'nav.workspaces': 'Workspaces',
  'nav.search': 'Suche',
  'nav.tools': 'Werkzeuge',
  'nav.settings': 'Einstellungen',
  'nav.rules': 'Regeln',
  'nav.about': 'Über',
  'nav.more': 'Mehr',
  'nav.dashboard': 'Dashboard',
  'nav.report': 'Bericht',
  'nav.workspace': 'Workspace',
  'nav.scan': 'Scan',
  'common.loading': 'Lädt…',
  'common.closeApp': 'App schließen',
  'common.addWorkspace': 'Workspace hinzufügen',
  'common.add': 'Hinzufügen',
  'common.themeLight': 'Hell',
  'common.themeDark': 'Dunkel',
  'common.switchToLight': 'Zum hellen Thema',
  'common.switchToDark': 'Zum dunklen Thema',
  'common.shortcuts': 'Tastenkürzel',
  'common.commands': 'Befehle',
  'common.language': 'Sprache',
  'dashboard.title': 'Workspaces',
  'dashboard.subtitle': 'Starte einen lokalen Scan und verfolge jedes Ergebnis an einem Ort.',
  'dashboard.overview': 'Übersicht',
  'dashboard.recentActivity': 'Letzte Aktivität',
  'dashboard.recentProjects': 'Letzte Projekte',
  'dashboard.scanLatest': 'Letzten Workspace scannen',
  'report.title': 'Bericht',
  'workspace.title': 'Workspace',
  'scan.title': 'Scan',
  'scan.liveUpdates': 'Live',
  'settings.title': 'Einstellungen',
  'settings.general': 'Allgemein',
  'settings.analysis': 'Analyse',
  'settings.privacy': 'Datenschutz',
  'settings.dataFolders': 'Datenordner',
  'settings.storageCleanup': 'Speicher und Bereinigung',
  'settings.server': 'Server',
  'settings.saving': 'Einstellungen werden gespeichert…',
  'settings.translationScope': 'Die Übersetzung deckt derzeit Navigation und zentrale Überschriften ab; detaillierte Einstellungen und Analyzer-Ausgaben bleiben auf Englisch.',
  'tools.title': 'Werkzeuge',
  'common.noAccount': 'Kein Konto. Keine Telemetrie.',
};

const ja: Dict = {
  'nav.home': 'ホーム',
  'nav.workspaces': 'ワークスペース',
  'nav.search': '検索',
  'nav.tools': 'ツール',
  'nav.settings': '設定',
  'nav.rules': 'ルール',
  'nav.about': '概要',
  'nav.more': 'もっと見る',
  'nav.dashboard': 'ダッシュボード',
  'nav.report': 'レポート',
  'nav.workspace': 'ワークスペース',
  'nav.scan': 'スキャン',
  'common.loading': '読み込み中…',
  'common.closeApp': 'アプリを閉じる',
  'common.addWorkspace': 'ワークスペース追加',
  'common.add': '追加',
  'common.themeLight': 'ライト',
  'common.themeDark': 'ダーク',
  'common.switchToLight': 'ライトテーマに切替',
  'common.switchToDark': 'ダークテーマに切替',
  'common.shortcuts': 'ショートカット',
  'common.commands': 'コマンド',
  'common.language': '言語',
  'dashboard.title': 'ワークスペース',
  'dashboard.subtitle': 'ローカルスキャンを実行し、結果を一箇所で確認。',
  'dashboard.overview': '概要',
  'dashboard.recentActivity': '最近のアクティビティ',
  'dashboard.recentProjects': '最近のプロジェクト',
  'dashboard.scanLatest': '最新のワークスペースをスキャン',
  'report.title': 'レポート',
  'workspace.title': 'ワークスペース',
  'scan.title': 'スキャン',
  'scan.liveUpdates': 'ライブ更新',
  'settings.title': '設定',
  'settings.general': '一般',
  'settings.analysis': '分析',
  'settings.privacy': 'プライバシー',
  'settings.dataFolders': 'データフォルダー',
  'settings.storageCleanup': 'ストレージとクリーンアップ',
  'settings.server': 'サーバー',
  'settings.saving': '設定を保存中…',
  'settings.translationScope': '翻訳は現在、ナビゲーションと主要な見出しにのみ適用されます。詳細な設定とアナライザー出力は英語のままです。',
  'tools.title': 'ツール',
  'common.noAccount': 'アカウント不要。テレメトリなし。',
};

const hi: Dict = {
  'nav.home': 'होम',
  'nav.workspaces': 'कार्यस्थान',
  'nav.search': 'खोजें',
  'nav.tools': 'उपकरण',
  'nav.settings': 'सेटिंग्स',
  'nav.rules': 'नियम',
  'nav.about': 'जानकारी',
  'nav.more': 'और',
  'nav.dashboard': 'डैशबोर्ड',
  'nav.report': 'रिपोर्ट',
  'nav.workspace': 'कार्यस्थान',
  'nav.scan': 'स्कैन',
  'common.loading': 'लोड हो रहा है…',
  'common.closeApp': 'ऐप बंद करें',
  'common.addWorkspace': 'कार्यस्थान जोड़ें',
  'common.add': 'जोड़ें',
  'common.themeLight': 'लाइट',
  'common.themeDark': 'डार्क',
  'common.switchToLight': 'लाइट थीम पर जाएँ',
  'common.switchToDark': 'डार्क थीम पर जाएँ',
  'common.shortcuts': 'शॉर्टकट',
  'common.commands': 'कमांड',
  'common.language': 'भाषा',
  'dashboard.title': 'कार्यस्थान',
  'dashboard.subtitle': 'लोकल स्कैन चलाएँ और सभी परिणाम एक जगह देखें।',
  'dashboard.overview': 'अवलोकन',
  'dashboard.recentActivity': 'हाल की गतिविधि',
  'dashboard.recentProjects': 'हाल के प्रोजेक्ट',
  'dashboard.scanLatest': 'नवीनतम कार्यस्थान स्कैन करें',
  'report.title': 'रिपोर्ट',
  'workspace.title': 'कार्यस्थान',
  'scan.title': 'स्कैन',
  'scan.liveUpdates': 'लाइव',
  'settings.title': 'सेटिंग्स',
  'settings.general': 'सामान्य',
  'settings.analysis': 'विश्लेषण',
  'settings.privacy': 'गोपनीयता',
  'settings.dataFolders': 'डेटा फ़ोल्डर',
  'settings.storageCleanup': 'स्टोरेज और सफ़ाई',
  'settings.server': 'सर्वर',
  'settings.saving': 'सेटिंग्स सहेजी जा रही हैं…',
  'settings.translationScope': 'अनुवाद अभी नेविगेशन और मुख्य शीर्षकों तक सीमित है; विस्तृत सेटिंग्स और एनालाइज़र आउटपुट अंग्रेज़ी में रहते हैं।',
  'tools.title': 'उपकरण',
  'common.noAccount': 'कोई खाता नहीं। कोई टेलीमेट्री नहीं।',
};

export const dictionaries: Record<Locale, Dict> = { en, es, fr, de, ja, hi };

function resolveLocale(raw: string | null): Locale {
  if (raw === 'es' || raw === 'fr' || raw === 'de' || raw === 'ja' || raw === 'hi' || raw === 'en') return raw;
  return 'en';
}

type I18nContextValue = {
  locale: Locale;
  setLocale: (l: Locale) => void;
  t: (key: string) => string;
};

const I18nContext = createContext<I18nContextValue>({
  locale: 'en',
  setLocale: () => {},
  t: (k) => en[k] ?? k,
});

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
    if (en[key] !== undefined) return en[key];
    return key;
  }, [locale]);

  const value = useMemo(() => ({ locale, setLocale, t }), [locale, setLocale, t]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useT() {
  return useContext(I18nContext);
}

export function useI18n() {
  return useContext(I18nContext);
}
