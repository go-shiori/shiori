import { createI18n } from 'vue-i18n';
import en from '@/locales/en.json';
import es from '@/locales/es.json';
import fr from '@/locales/fr.json';
import de from '@/locales/de.json';
import ja from '@/locales/ja.json';
import ar from '@/locales/ar.json';

// Define supported languages
export type SupportedLocale = 'en' | 'es' | 'fr' | 'de' | 'ja' | 'ar';

// Languages written right to left
const RTL_LOCALES: SupportedLocale[] = ['ar'];

export const getLanguageDirection = (lang: SupportedLocale): 'ltr' | 'rtl' =>
  RTL_LOCALES.includes(lang) ? 'rtl' : 'ltr';

// Get the browser language or use English as fallback
const getBrowserLanguage = (): SupportedLocale => {
  const browserLang = navigator.language?.split('-')[0] || 'en';
  return ['en', 'es', 'fr', 'de', 'ja', 'ar'].includes(browserLang)
    ? (browserLang as SupportedLocale)
    : 'en';
};

// Get the stored language preference or use browser language
const getStoredLanguage = (): SupportedLocale => {
  const storedLang = localStorage.getItem('shiori-language');
  return storedLang && ['en', 'es', 'fr', 'de', 'ja', 'ar'].includes(storedLang)
    ? (storedLang as SupportedLocale)
    : getBrowserLanguage();
};

// Create the i18n instance
const i18n = createI18n({
  legacy: false, // Use Composition API
  locale: getStoredLanguage(),
  fallbackLocale: 'en',
  messages: {
    en,
    es,
    fr,
    de,
    ja,
    ar,
  },
});

// Function to change the language
export const setLanguage = (lang: SupportedLocale): void => {
  i18n.global.locale.value = lang;
  localStorage.setItem('shiori-language', lang);
  applyDocumentLanguage(lang);
};

// Set the lang and dir attributes on <html>
function applyDocumentLanguage(lang: SupportedLocale): void {
  const html = document.querySelector('html');
  html?.setAttribute('lang', lang);
  html?.setAttribute('dir', getLanguageDirection(lang));
}

// Initialize HTML lang and dir attributes
applyDocumentLanguage(getStoredLanguage());

export default i18n;
