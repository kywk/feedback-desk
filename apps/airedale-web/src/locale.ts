import { shallowRef } from 'vue'

export type Locale = 'zh-TW' | 'en'
declare global {
  interface Window {
    dogstackLocale?: { readonly value: Locale; set: (value: string) => void }
  }
}

// theme.js owns the choice and its storage. Without it, such as in tests, Chinese applies.
const host = typeof window === 'undefined' ? undefined : window
export const locale = shallowRef<Locale>(host?.dogstackLocale?.value ?? 'zh-TW')
host?.addEventListener('dogstack:locale', () => { locale.value = host.dogstackLocale?.value ?? 'zh-TW' })

// Reads the current language on every access, so a render function follows a switch.
// The second table has the type of the first: a missing or extra key does not compile.
export function messages<T extends object>(zh: T, en: { [K in keyof T]: NoInfer<T[K]> }): Readonly<T> {
  const view = (Array.isArray(zh) ? [] : {}) as T
  for (const key of Object.keys(zh) as (keyof T)[])
    Object.defineProperty(view, key, { enumerable: true, get: () => (locale.value === 'en' ? en : zh)[key] })
  return view
}

// A kept message holds a function, so it also follows a switch.
export type Text = '' | (() => string)
export type Note = { get value(): string; set value(text: Text) }
export function note(first: Text = ''): Note {
  const held = shallowRef<Text>(first)
  return {
    get value(): string { return held.value && held.value() },
    set value(text: Text) { held.value = text },
  }
}

export const list = (items: readonly string[]) => items.join(locale.value === 'en' ? ', ' : '、')

function cached<T>(make: (locale: Locale) => T) {
  const made: Partial<Record<Locale, T>> = {}
  return () => made[locale.value] ??= make(locale.value)
}
export function numbers(options?: Intl.NumberFormatOptions) {
  const format = cached(locale => new Intl.NumberFormat(locale, options))
  return (value: number) => format().format(value)
}
export function dates(options: Intl.DateTimeFormatOptions) {
  const format = cached(locale => new Intl.DateTimeFormat(locale, options))
  return (value: Date) => format().format(value)
}

// For English tables.
export const count = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`
