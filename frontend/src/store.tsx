import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { api, type Filters, type Meta, type Stats, type TailorJob } from './api'

interface Store {
  stats: Stats | null
  meta: Meta | null
  reloadMeta: () => void
  filters: Filters | null
  setFilters: (f: Filters) => void
  refresh: () => void
  version: number // інкремент — сигнал сторінкам перезавантажити дані
  filterOpen: boolean
  setFilterOpen: (v: boolean) => void
  toast: (msg: string, error?: boolean) => void
  /** Черга адаптацій CV: активні задачі й завершені за добу, найновіші першими */
  jobs: TailorJob[]
  enqueueTailor: (vacancyId: number) => Promise<void>
  enqueueTailorBatch: (vacancyIds: number[]) => Promise<boolean>
  enqueueCompanyRating: (vacancyId: number) => Promise<void>
  /** Активна оцінка компанії за її ключем (dou:slug) */
  companyJobFor: (key: string) => { job: TailorJob; place: number } | null
  reloadJobs: () => void
  /** Активна задача вакансії і її місце в черзі (1 — пишеться зараз або наступна) */
  jobFor: (vacancyId: number) => { job: TailorJob; place: number } | null
}

const Ctx = createContext<Store>(null as unknown as Store)
export const useStore = () => useContext(Ctx)

export function StoreProvider({ children }: { children: ReactNode }) {
  const [stats, setStats] = useState<Stats | null>(null)
  const [meta, setMeta] = useState<Meta | null>(null)
  const reloadMeta = useCallback(() => { api.meta().then(setMeta).catch(() => {}) }, [])
  const [filters, setFilters] = useState<Filters | null>(null)
  const [version, setVersion] = useState(0)
  const [filterOpen, setFilterOpen] = useState(false)
  const [msg, setMsg] = useState<{ text: string; error: boolean } | null>(null)

  const toast = useCallback((text: string, error = false) => {
    setMsg({ text, error })
    window.setTimeout(() => setMsg(null), 3500)
  }, [])

  const refresh = useCallback(() => setVersion((v) => v + 1), [])

  // ---------- Черга адаптацій ----------
  const [jobs, setJobs] = useState<TailorJob[]>([])
  const prevJobs = useRef<Map<number, TailorJob['status']> | null>(null)

  const reloadJobs = useCallback(() => {
    api.tailorJobs().then((list) => {
      // Задача завершилась, поки ти був деінде, — повідомляємо й оновлюємо сторінки.
      const prev = prevJobs.current
      if (prev) {
        // Пакет завершується весь разом — збираємо в одне повідомлення на тип.
        const finished = list.filter((j) => {
          const was = prev.get(j.id)
          return was && was !== j.status && (j.status === 'done' || j.status === 'error')
        })
        const say = (kind: TailorJob['kind'], ok: (n: string) => string, okMany: (k: number) => string,
          bad: (n: string, e: string) => string, badMany: (k: number) => string) => {
          const fin = finished.filter((j) => j.kind === kind)
          const good = fin.filter((j) => j.status === 'done')
          const errs = fin.filter((j) => j.status === 'error')
          const name = (j: TailorJob) => j.company || j.title
          if (good.length === 1) toast(ok(name(good[0])))
          else if (good.length > 1) toast(okMany(good.length))
          if (errs.length === 1) toast(bad(name(errs[0]), errs[0].error), true)
          else if (errs.length > 1) toast(badMany(errs.length), true)
        }
        say('tailor', (n) => `CV і лист для «${n}» готові`, (k) => `Готово ${k} CV з листами — одним запитом`,
          (n, e) => `Не вдалося адаптувати CV для «${n}»: ${e}`, (k) => `Не вдалося адаптувати ${k} CV — деталі в черзі агента`)
        say('company', (n) => `Оцінка компанії «${n}» готова`, (k) => `Оцінено компаній: ${k}`,
          (n, e) => `Не вдалося оцінити компанію «${n}»: ${e}`, (k) => `Не вдалося оцінити ${k} компаній — деталі в черзі агента`)
        if (finished.length) setVersion((v) => v + 1)
      }
      prevJobs.current = new Map(list.map((j) => [j.id, j.status]))
      setJobs(list)
    }).catch(() => {})
  }, [toast])

  const hasActive = jobs.some((j) => j.status === 'queued' || j.status === 'running')
  useEffect(() => {
    reloadJobs()
    const t = window.setInterval(reloadJobs, hasActive ? 3000 : 30_000)
    return () => window.clearInterval(t)
  }, [reloadJobs, hasActive])

  const enqueueTailor = useCallback(async (vacancyId: number) => {
    try {
      const job = await api.tailor(vacancyId)
      const ahead = jobs.filter((j) => (j.status === 'queued' || j.status === 'running') && j.id !== job.id).length
      toast(ahead ? `Додано в чергу адаптацій, перед нею ще ${ahead}` : 'Адаптація почалась — можна працювати далі')
      reloadJobs()
    } catch (e) {
      toast((e as Error).message, true)
    }
  }, [jobs, toast, reloadJobs])

  const enqueueTailorBatch = useCallback(async (vacancyIds: number[]) => {
    try {
      const r = await api.tailorBatch(vacancyIds)
      if (!r.queued) toast('Ці вакансії вже в черзі')
      else toast(r.requests === 1
        ? `${r.queued} вакансій пішли в адаптацію одним запитом — можна працювати далі`
        : `${r.queued} вакансій у черзі: ${r.requests} ${r.requests < 5 ? 'запити' : 'запитів'} по ${r.batch_size}`)
      reloadJobs()
      return true
    } catch (e) {
      toast((e as Error).message, true)
      return false
    }
  }, [toast, reloadJobs])

  const activeSorted = useCallback(
    () => jobs.filter((j) => j.status === 'queued' || j.status === 'running').sort((a, b) => a.id - b.id),
    [jobs],
  )
  const jobFor = useCallback((vacancyId: number) => {
    const active = activeSorted()
    const i = active.findIndex((j) => j.kind !== 'company' && j.vacancy_id === vacancyId)
    return i < 0 ? null : { job: active[i], place: i + 1 }
  }, [activeSorted])
  const companyJobFor = useCallback((key: string) => {
    const active = activeSorted()
    const i = active.findIndex((j) => j.kind === 'company' && j.company_key === key)
    return i < 0 ? null : { job: active[i], place: i + 1 }
  }, [activeSorted])

  const enqueueCompanyRating = useCallback(async (vacancyId: number) => {
    try {
      const job = await api.rateCompany(vacancyId)
      const ahead = jobs.filter((j) => (j.status === 'queued' || j.status === 'running') && j.id !== job.id).length
      toast(ahead ? `Оцінку компанії додано в чергу, перед нею ще ${ahead}` : 'Агент читає відгуки про компанію — можна працювати далі')
      reloadJobs()
    } catch (e) {
      toast((e as Error).message, true)
    }
  }, [jobs, toast, reloadJobs])

  useEffect(() => {
    reloadMeta()
    api.filters().then(setFilters).catch(() => {})
  }, [])

  useEffect(() => {
    api.stats().then(setStats).catch(() => {})
  }, [version])

  // Нові вакансії з'являються з парсера у фоні — оновлюємо лічильники раз на хвилину
  useEffect(() => {
    const t = window.setInterval(() => api.stats().then(setStats).catch(() => {}), 60_000)
    return () => window.clearInterval(t)
  }, [])

  return (
    <Ctx.Provider value={{
      stats, meta, reloadMeta, filters, setFilters, refresh, version, filterOpen, setFilterOpen, toast,
      jobs, enqueueTailor, enqueueTailorBatch, reloadJobs, jobFor, enqueueCompanyRating, companyJobFor,
    }}>
      {children}
      {msg && <div className={`toast ${msg.error ? 'err' : ''}`}>{msg.text}</div>}
    </Ctx.Provider>
  )
}
