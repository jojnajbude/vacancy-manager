import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, type Filters } from '../api'
import { useStore } from '../store'
import { IChevronRight, IX } from '../icons'
import MultiSelect from './MultiSelect'

const LEVELS = [['junior', 'Junior'], ['middle', 'Middle'], ['senior', 'Senior']] as const
const FORMATS = [['any', 'Office and remote'], ['office', 'Office'], ['remote', 'Remote']] as const

export default function FilterPanel() {
  const { filters, setFilters, meta, setFilterOpen, refresh, toast } = useStore()
  const nav = useNavigate()
  const [f, setF] = useState<Filters | null>(filters)
  const [count, setCount] = useState<number | null>(null)

  useEffect(() => { if (!f && filters) setF(filters) }, [filters, f])

  // Живий лічильник: скільки нових вакансій дадуть поточні налаштування
  useEffect(() => {
    if (!f) return
    const t = window.setTimeout(() => api.previewFilters(f).then((r) => setCount(r.count)).catch(() => {}), 250)
    return () => window.clearTimeout(t)
  }, [f])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && setFilterOpen(false)
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [setFilterOpen])

  if (!f) return null
  const set = <K extends keyof Filters>(k: K, v: Filters[K]) => setF({ ...f, [k]: v })
  const toggleLevel = (l: string) => set('levels', f.levels.includes(l) ? f.levels.filter((x) => x !== l) : [...f.levels, l])

  const save = async (go: boolean) => {
    try {
      const saved = await api.saveFilters(f)
      setFilters(saved)
      refresh()
      setFilterOpen(false)
      if (go) nav('/feed')
      else toast('Фільтр збережено. Нові спеціалізації підтягнуться з наступним запуском парсера.')
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  return (
    <>
      <div className="overlay" onClick={() => setFilterOpen(false)} />
      <aside className="drawer narrow">
        <div className="drawer-h">
          <h2>Фільтр вакансій</h2>
          <button className="icon-btn" onClick={() => setFilterOpen(false)}><IX size={20} /></button>
        </div>
        <div className="drawer-b">
          <div className="field">
            <label className="label" style={{ fontSize: 14, color: 'var(--text)', fontWeight: 600 }}>Спеціалізація</label>
            <MultiSelect value={f.specializations} onChange={(v) => set('specializations', v)}
              options={meta?.specializations ?? []} placeholder="Обери напрям" />
          </div>

          <div className="field">
            <label className="label" style={{ fontSize: 14, color: 'var(--text)', fontWeight: 600 }}>Рівень досвіду</label>
            <div className="seg">
              {LEVELS.map(([v, l]) => (
                <button key={v} className={f.levels.includes(v) ? 'on' : ''} onClick={() => toggleLevel(v)}>{l}</button>
              ))}
            </div>
          </div>

          <div className="field">
            <label className="label" style={{ fontSize: 14, color: 'var(--text)', fontWeight: 600 }}>Технології</label>
            <MultiSelect value={f.technologies} onChange={(v) => set('technologies', v)}
              options={meta?.technologies ?? []} placeholder="Додай стек" allowCustom />
          </div>

          <div className="field">
            <label className="label" style={{ fontSize: 14, color: 'var(--text)', fontWeight: 600 }}>Формат роботи</label>
            <div className="seg">
              {FORMATS.map(([v, l]) => (
                <button key={v} className={f.work_format === v ? 'on' : ''} style={{ flex: v === 'any' ? 1.6 : 1 }}
                  onClick={() => set('work_format', v)}>{l}</button>
              ))}
            </div>
          </div>

          {f.work_format !== 'remote' && (
            <>
              <div className="fsec">Офіс</div>
              <label className="label" style={{ fontSize: 14, color: 'var(--text)', fontWeight: 600 }}>Країни або міста</label>
              <MultiSelect value={f.office_locations} onChange={(v) => set('office_locations', v)}
                options={meta?.office_locations ?? []} placeholder="Будь-де" allowCustom />
            </>
          )}

          {f.work_format !== 'office' && (
            <>
              <div className="fsec">Віддалені вакансії</div>
              <label className="label" style={{ fontSize: 14, color: 'var(--text)', fontWeight: 600 }}>Країни</label>
              <MultiSelect value={f.remote_countries} onChange={(v) => set('remote_countries', v)}
                options={meta?.remote_countries ?? []} placeholder="Будь-які" allowCustom />
            </>
          )}

          <div className="fsec">Приховати</div>
          <label className="label">Слова в назві вакансії (Angular, PHP, Senior…)</label>
          <MultiSelect value={f.exclude_keywords} onChange={(v) => set('exclude_keywords', v)} options={[]} placeholder="Введи слово і Enter" allowCustom />

          <div className="fcount">Відкритих вакансій: {count ?? '…'}</div>
          <button className="btn primary" style={{ width: '100%', height: 48 }} onClick={() => save(true)}>
            Відгукнутися <IChevronRight />
          </button>
          <button className="btn ghost" style={{ width: '100%', marginTop: 8 }} onClick={() => save(false)}>Лише зберегти</button>
        </div>
      </aside>
    </>
  )
}
