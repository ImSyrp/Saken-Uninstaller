import { ref } from 'vue'
import { en, type TranslationSchema } from './en'

export type Locale = 'en' | 'es' | 'pt' | 'zh' | 'ja' | 'ru'

export const SUPPORTED_LOCALES: readonly Locale[] = ['en', 'es', 'pt', 'zh', 'ja', 'ru']

const localeLoaders: Record<Exclude<Locale, 'en'>, () => Promise<TranslationSchema>> = {
  es: () => import('./es').then((m) => m.es),
  pt: () => import('./pt').then((m) => m.pt),
  zh: () => import('./zh').then((m) => m.zh),
  ja: () => import('./ja').then((m) => m.ja),
  ru: () => import('./ru').then((m) => m.ru),
}

const loadedDictionaries: Partial<Record<Locale, TranslationSchema>> = { en }
const pendingLoads: Partial<Record<Locale, Promise<TranslationSchema>>> = {}
const dictVersion = ref(0)

const HTML_LANG_BY_LOCALE: Record<Locale, string> = {
  en: 'en',
  es: 'es',
  pt: 'pt-BR',
  zh: 'zh-CN',
  ja: 'ja',
  ru: 'ru',
}

export function normalizeLocale(raw?: string): Locale {
  const code = (raw || '').trim().toLowerCase()
  if (code === 'es' || code.startsWith('es-') || code.startsWith('es_')) return 'es'
  if (code === 'pt' || code.startsWith('pt-') || code.startsWith('pt_')) return 'pt'
  if (code === 'zh' || code.startsWith('zh-') || code.startsWith('zh_')) return 'zh'
  if (code === 'ja' || code.startsWith('ja-') || code.startsWith('ja_')) return 'ja'
  if (code === 'ru' || code.startsWith('ru-') || code.startsWith('ru_')) return 'ru'
  return 'en'
}

export function localeHtmlLang(locale: Locale): string {
  return HTML_LANG_BY_LOCALE[locale]
}

export async function ensureLocaleLoaded(locale: string = 'en'): Promise<TranslationSchema> {
  const code = normalizeLocale(locale)
  const cached = loadedDictionaries[code]
  if (cached) return cached

  const existing = pendingLoads[code]
  if (existing) return existing

  const loader = localeLoaders[code as Exclude<Locale, 'en'>]
  const promise = loader()
    .then((dict) => {
      loadedDictionaries[code] = dict
      dictVersion.value += 1
      return dict
    })
    .catch(() => en)
    .finally(() => {
      delete pendingLoads[code]
    })

  pendingLoads[code] = promise
  return promise
}

export function getMessages(locale: string = 'en'): TranslationSchema {
  // Re-evaluate Vue computed consumers as async locale chunks finish loading.
  void dictVersion.value
  const code = normalizeLocale(locale)
  const loaded = loadedDictionaries[code]
  if (loaded) return loaded

  void ensureLocaleLoaded(code)
  return en
}
