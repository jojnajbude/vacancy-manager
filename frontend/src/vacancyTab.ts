// Вкладка з вакансією на сайті-джерелі, якою керує наш сервіс.
//
// Що можна: відкрити її самим (window.open), тримати на неї посилання, бачити, що її закрили
// (w.closed), і закрити її самим, коли ти вирішив щодо вакансії (подався / не цікаво / буду подаватися).
// Чого не можна: читати, що на ній відбувається (кліки, форми, адресу). Сторінка з іншого домену,
// і браузер це забороняє (same-origin policy). Для цього потрібне розширення браузера.
//
// Вкладка одна на всі вакансії (ім'я vm-vacancy): наступна вакансія відкривається в ній же.

import { useSyncExternalStore } from 'react'

export interface TabTarget { id: number; title: string; company: string; url: string }

interface State {
  /** Вакансія, відкрита зараз у керованій вкладці */
  open: TabTarget | null
  /** Вкладку закрили, а рішення щодо вакансії ще немає — питаємо, що там було */
  closedUndecided: TabTarget | null
}

let state: State = { open: null, closedUndecided: null }
let win: Window | null = null
let timer: number | undefined
let closingByUs = false
const subs = new Set<() => void>()

function set(next: Partial<State>) {
  state = { ...state, ...next }
  subs.forEach((f) => f())
}

function watch() {
  window.clearInterval(timer)
  timer = window.setInterval(() => {
    if (!win || !win.closed) return
    window.clearInterval(timer)
    const was = state.open
    win = null
    // Закрив сам користувач — питаємо, що він зробив. Закрили ми — рішення вже є.
    set({ open: null, closedUndecided: closingByUs ? state.closedUndecided : was })
    closingByUs = false
  }, 500)
}

/** Відкрити вакансію в керованій вкладці. Викликати з обробника кліку (інакше браузер заблокує). */
export function openVacancyTab(t: TabTarget): boolean {
  if (!t.url) return false
  // Відкриваємо завжди за ім'ям: якщо вкладка вже є, браузер завантажує вакансію в ній
  // і перемикає на неї. Зв'язок «ми її відкрили» (opener) не обриваємо навмисно:
  // без нього браузер забороняє і закривати вкладку, і переходити в ній на іншу адресу.
  const w = window.open(t.url, 'vm-vacancy')
  if (!w) return false // блокувальник вікон: браузер сам покаже, що вікно заблоковано
  win = w
  try { w.focus() } catch { /* не критично */ }
  closingByUs = false
  set({ open: t, closedUndecided: state.closedUndecided?.id === t.id ? null : state.closedUndecided })
  watch()
  return true
}

/** Рішення щодо вакансії прийнято: закриваємо її вкладку (якщо вона наша) і знімаємо питання. */
export function vacancyDecided(id: number) {
  if (state.closedUndecided?.id === id) set({ closedUndecided: null })
  if (state.open?.id === id && win && !win.closed) {
    closingByUs = true
    win.close()
  }
}

/** Відкласти питання «що ти зробив на сторінці?» */
export function dismissClosedQuestion() {
  set({ closedUndecided: null })
}

export function useVacancyTab(): State {
  return useSyncExternalStore((f) => { subs.add(f); return () => subs.delete(f) }, () => state)
}

/** onClick для посилання на вакансію: звичайний клік відкриває керовану вкладку,
 *  Cmd/Ctrl/середня кнопка — як звичайне посилання (без контролю). */
export function vacancyLinkClick(t: TabTarget) {
  return (e: { preventDefault: () => void; metaKey: boolean; ctrlKey: boolean; shiftKey: boolean; button: number; stopPropagation: () => void }) => {
    e.stopPropagation()
    if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return
    e.preventDefault()
    openVacancyTab(t)
  }
}
