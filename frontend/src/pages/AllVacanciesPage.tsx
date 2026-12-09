import { vacancyLinkClick } from '../vacancyTab'
import { useEffect, useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { api, LEVEL_LABEL, SOURCE_LABEL, STATUS_LABEL, vacancySources, type Vacancy } from '../api'
import { useStore } from '../store'
import { IExternal, ISend } from '../icons'
import { ago, formatText, levelText, locationText } from '../util'
import VacancyDrawer from '../components/VacancyDrawer'

type Age = '' | '1' | '3' | '7' | '30'
type Sort = 'date' | 'salary' | 'score' | 'company'

// Ще не опрацьовані: не подавався і не відкидав.
const OPEN_STATUSES = new Set(['new', 'shortlist'])
const PAGE = 200

/** Найбільше число із рядка зарплати («$3000–4500», «від 2500», «до 4k») — для сортування й фільтра. */
function salaryValue(s: string): number {
  if (!s) return 0
  const nums = [...s.replace(/\s/g, '').matchAll(/(\d+(?:[.,]\d+)?)(k)?/gi)].map((m) => {
    const n = parseFloat(m[1].replace(',', '.'))
    return m[2] ? n * 1000 : n
  })
  return nums.length ? Math.max(...nums) : 0
}

const when = (v: Vacancy) => v.published_at || v.found_at

/** «Усі вакансії»: усе, що знайшли парсери (і додано вручну), з фільтрами. */
export default function AllVacanciesPage() {
  const { version, refresh, toast } = useStore()
  const nav = useNavigate()
  const q0 = new URLSearchParams(useLocation().search).get('q') ?? ''
  const [items, setItems] = useState<Vacancy[]>([])
  const [loaded, setLoaded] = useState(false)
  const [openId, setOpenId] = useState<number | null>(null)
  const [limit, setLimit] = useState(PAGE)

  const [q, setQ] = useState(q0)
  const [source, setSource] = useState('')
  const [age, setAge] = useState<Age>('')
  const [level, setLevel] = useState('')
  const [format, setFormat] = useState<'' | 'remote' | 'office'>('')
  const [withSalary, setWithSalary] = useState(false)
  const [onlyMatching, setOnlyMatching] = useState(false)
  const [showAll, setShowAll] = useState(false)
  const [sort, setSort] = useState<Sort>('date')

  useEffect(() => {
    api.allVacancies().then((l) => { setItems(l); setLoaded(true) }).catch((e) => toast(e.message, true))
  }, [version, toast])
  useEffect(() => { setQ(q0) }, [q0])
  useEffect(() => { setLimit(PAGE) }, [q, source, age, level, format, withSalary, onlyMatching, showAll, sort])

  // Спершу застосовуємо «оброблені / ні», щоб лічильники джерел відповідали тому, що видно.
  const scope = useMemo(() => items.filter((v) => showAll || OPEN_STATUSES.has(v.status)), [items, showAll])

  const rows = useMemo(() => {
    const needle = q.trim().toLowerCase()
    const minTime = age ? Date.now() - Number(age) * 86_400_000 : 0
    const out = scope.filter((v) => {
      if (source && !vacancySources(v).some((s) => s.source === source)) return false
      if (level && !v.level.split('/').includes(level)) return false
      if (format === 'remote' && !v.remote) return false
      if (format === 'office' && !v.office) return false
      if (withSalary && !v.salary) return false
      if (onlyMatching && !v.matches) return false
      if (minTime && new Date(when(v)).getTime() < minTime) return false
      if (needle && !`${v.title} ${v.company} ${v.skills.join(' ')} ${v.notes}`.toLowerCase().includes(needle)) return false
      return true
    })
    return out.sort((a, b) => {
      if (sort === 'salary') return salaryValue(b.salary) - salaryValue(a.salary)
      if (sort === 'score') return (b.company_score ?? -1) - (a.company_score ?? -1)
      if (sort === 'company') return (a.company || a.title).localeCompare(b.company || b.title)
      return when(b).localeCompare(when(a))
    })
  }, [scope, q, source, age, level, format, withSalary, onlyMatching, sort])

  const sources = useMemo(() => {
    const m = new Map<string, number>()
    for (const v of scope) for (const s of vacancySources(v)) m.set(s.source, (m.get(s.source) ?? 0) + 1)
    return [...m.entries()].sort((a, b) => b[1] - a[1])
  }, [scope])

  const shortlist = async (v: Vacancy) => {
    setItems((xs) => xs.map((x) => (x.id === v.id ? { ...x, status: 'shortlist' } : x)))
    try {
      await api.patchVacancy(v.id, { status: 'shortlist' })
      toast(`«${v.company || v.title}» — у «Буду подаватися»`)
      refresh()
    } catch (e) {
      toast((e as Error).message, true)
      refresh()
    }
  }

  const reset = () => {
    setQ(''); setSource(''); setAge(''); setLevel(''); setFormat(''); setWithSalary(false); setOnlyMatching(false); setSort('date')
  }

  return (
    <div className="page allv">
      <div className="allv-bar">
        <input className="input" style={{ width: 240 }} placeholder="Посада, компанія, стек…" value={q} onChange={(e) => setQ(e.target.value)} />
        <select className="select" value={source} onChange={(e) => setSource(e.target.value)}>
          <option value="">Усі джерела ({scope.length})</option>
          {sources.map(([s, n]) => <option key={s} value={s}>{SOURCE_LABEL[s] ?? s} ({n})</option>)}
        </select>
        <select className="select" value={age} onChange={(e) => setAge(e.target.value as Age)}>
          <option value="">За весь час</option>
          <option value="1">За добу</option>
          <option value="3">За 3 дні</option>
          <option value="7">За тиждень</option>
          <option value="30">За місяць</option>
        </select>
        <select className="select" value={level} onChange={(e) => setLevel(e.target.value)}>
          <option value="">Будь-який рівень</option>
          {Object.entries(LEVEL_LABEL).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
        </select>
        <select className="select" value={format} onChange={(e) => setFormat(e.target.value as '' | 'remote' | 'office')}>
          <option value="">Будь-який формат</option>
          <option value="remote">Віддалено</option>
          <option value="office">Офіс</option>
        </select>
        <select className="select" value={sort} onChange={(e) => setSort(e.target.value as Sort)}>
          <option value="date">Спершу нові</option>
          <option value="salary">За зарплатою</option>
          <option value="score">За оцінкою компанії</option>
          <option value="company">За компанією</option>
        </select>
      </div>
      <div className="allv-bar">
        <label className="check"><input type="checkbox" checked={withSalary} onChange={(e) => setWithSalary(e.target.checked)} />Лише з зарплатою</label>
        <label className="check"><input type="checkbox" checked={onlyMatching} onChange={(e) => setOnlyMatching(e.target.checked)} />Лише під мій фільтр</label>
        <label className="check" title="Також вакансії, на які ти вже подався, нецікаві, в архіві — усе, що є в базі">
          <input type="checkbox" checked={showAll} onChange={(e) => setShowAll(e.target.checked)} />Показати й оброблені (відгуки, архів, нецікаві)
        </label>
        <div className="grow" />
        <span className="muted small">Показано {Math.min(rows.length, limit)} з {rows.length}</span>
        <button className="btn sm ghost" onClick={reset}>Скинути фільтри</button>
      </div>

      <div className="tbl-wrap">
      <table className="tbl">
        <thead>
          <tr>
            <th>Дата</th><th>Джерело</th><th>Компанія</th><th>Посада</th><th>Рівень</th><th>Формат і місто</th><th>Зарплата</th>
            <th>Стадія</th><th></th>
          </tr>
        </thead>
        <tbody>
          {rows.slice(0, limit).map((v) => (
            <tr key={v.id} className={OPEN_STATUSES.has(v.status) ? '' : 'done'}>
              <td className="muted nowrap" title={when(v)}>{ago(when(v))}</td>
              <td><div className="srcs-cell">{vacancySources(v).map((s) => (
                <a key={s.source} className={`src ${s.source}`} href={s.url || undefined} target="_blank" rel="noreferrer"
                  onClick={s.url ? vacancyLinkClick({ id: v.id, title: v.title, company: v.company, url: s.url }) : undefined}
                  title={s.count > 1 ? `Опубліковано ${s.count} рази (різні міста)` : 'Відкрити на сайті'}>{SOURCE_LABEL[s.source] ?? s.source}{s.count > 1 ? ` ×${s.count}` : ''}</a>
              ))}</div></td>
              <td className="clickable strong" onClick={() => setOpenId(v.id)}>
                {v.company || '—'}
                {v.company_score != null && (
                  <span className={`score ${v.company_score < 4 ? 'bad' : v.company_score < 6 ? 'risky' : v.company_score < 8 ? 'ok' : 'good'}`}
                    title="Оцінка компанії за відгуками">{v.company_score.toFixed(1)}</span>
                )}
              </td>
              <td className="clickable title" onClick={() => setOpenId(v.id)}>
                {v.title}
                {v.matches === false && <div className="off-filter" title="Не проходить фільтр стрічки «Нові»">поза фільтром</div>}
              </td>
              <td className="nowrap">{levelText(v.level)}</td>
              <td className="muted small loc" title={locationText(v)}>{[formatText(v), locationText(v)].filter(Boolean).join(' · ')}</td>
              <td className="salary">{v.salary}</td>
              <td><span className={`status ${v.status}`}>{STATUS_LABEL[v.status]}</span></td>
              <td className="nowrap actions">
                {(v.status === 'new' || v.status === 'not_interested') && (
                  <button className="btn sm ghost icon" title="Буду подаватися: CV адаптується пачкою разом з іншими" onClick={() => shortlist(v)}><ISend size={14} /></button>
                )}
                {v.status === 'new' && v.matches && (
                  <button className="btn sm ghost" title="Відкрити в стрічці" onClick={() => nav(`/feed/${v.id}`)}>У стрічці</button>
                )}
                {v.url && <a className="btn sm ghost icon" href={v.url} target="_blank" rel="noreferrer" onClick={vacancyLinkClick({ id: v.id, title: v.title, company: v.company, url: v.url })} title="Оригінал вакансії"><IExternal size={14} /></a>}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      </div>
      {loaded && rows.length === 0 && <p className="muted" style={{ textAlign: 'center', marginTop: 40 }}>Нічого не знайдено — спробуй скинути фільтри.</p>}
      {rows.length > limit && (
        <div style={{ textAlign: 'center', marginTop: 16 }}>
          <button className="btn sm" onClick={() => setLimit(limit + PAGE)}>Показати ще {Math.min(PAGE, rows.length - limit)}</button>
        </div>
      )}
      {openId !== null && <VacancyDrawer id={openId} onClose={() => setOpenId(null)} />}
    </div>
  )
}
