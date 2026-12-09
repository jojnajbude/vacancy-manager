import { Fragment, useEffect, useState } from 'react'
import { api, SOURCE_LABEL, type ParserRun, type ParserSourceInfo } from '../api'
import { useStore } from '../store'
import { IRefresh } from '../icons'
import { ago, dateTime } from '../util'

export default function ParsersPage() {
  const { toast, refresh, stats } = useStore()
  const [state, setState] = useState<{ running: boolean; interval: string; next_at: string; runs: ParserRun[] } | null>(null)
  const [openLog, setOpenLog] = useState<number | null>(null)
  const [goals, setGoals] = useState({ daily_applications: 8, daily_followups: 3 })
  const [sources, setSources] = useState<ParserSourceInfo[]>([])

  const load = () => api.parserRuns().then(setState).catch((e) => toast(e.message, true))
  const loadSources = () => api.parserSources().then(setSources).catch((e) => toast(e.message, true))

  useEffect(() => { load(); loadSources(); api.goals().then(setGoals) }, [])
  // Поки парсер працює — опитуємо статус
  useEffect(() => {
    if (!state?.running) return
    const t = window.setInterval(() => api.parserRuns().then((s) => {
      setState(s)
      if (!s.running) { refresh(); loadSources() }
    }), 3000)
    return () => window.clearInterval(t)
  }, [state?.running, refresh])

  const enabled = sources.filter((s) => s.enabled)
  const run = async (only?: ParserSourceInfo) => {
    try {
      await api.runParsers(only ? [only.key] : undefined)
      toast(only ? `Парсер запущено: лише ${only.label}` : `Парсер запущено: ${enabled.map((s) => s.label).join(', ')}. Зазвичай кілька хвилин`)
      window.setTimeout(load, 800)
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  const toggle = async (s: ParserSourceInfo) => {
    setSources(sources.map((x) => (x.key === s.key ? { ...x, enabled: !s.enabled } : x)))
    try {
      await api.setParserSource(s.key, !s.enabled)
    } catch (e) {
      toast((e as Error).message, true)
      loadSources()
    }
  }

  return (
    <div className="page" style={{ maxWidth: 1100 }}>
      <div className="grid2" style={{ marginBottom: 20 }}>
        <section className="panel">
          <h2>Парсери</h2>
          <p className="muted small">
            Запускаються автоматично кожні {state?.interval.replace('h0m0s', ' год') ?? '4 год'}, беруть спеціалізації й рівні з фільтра.
            Решту фільтрів (місто, формат, стек) застосовує стрічка «Нові».
          </p>
          <p className="small">
            Знайдено всього: <b>{stats?.total_found ?? 0}</b> · підходять під фільтр: <b>{stats?.new_matching ?? 0}</b>
            <br />Наступний запуск: <b>{state?.next_at ? dateTime(state.next_at) : 'після першого запуску'}</b>
          </p>
          <button className="btn primary" disabled={state?.running || !enabled.length} onClick={() => run()}>
            <IRefresh size={16} />{state?.running ? 'Парсер працює…' : 'Запустити зараз'}
          </button>
        </section>
        <section className="panel">
          <h2>Денні цілі</h2>
          <p className="muted small">Для кілець «Статистика за сьогодні» на дошці.</p>
          <div className="row">
            <div className="field grow"><label className="label">Відгуків на день</label>
              <input className="input" type="number" min={0} value={goals.daily_applications}
                onChange={(e) => setGoals({ ...goals, daily_applications: Number(e.target.value) })} /></div>
            <div className="field grow"><label className="label">Фолоу-апів на день</label>
              <input className="input" type="number" min={0} value={goals.daily_followups}
                onChange={(e) => setGoals({ ...goals, daily_followups: Number(e.target.value) })} /></div>
          </div>
          <button className="btn sm" onClick={async () => { await api.saveGoals(goals); refresh(); toast('Цілі збережено') }}>Зберегти</button>
        </section>
      </div>

      <section className="panel" style={{ marginBottom: 20 }}>
        <h2>Джерела вакансій</h2>
        <p className="muted small" style={{ marginTop: 0 }}>
          Увімкнені джерела парсяться автоматично й кнопкою «Запустити зараз». Закордонні сайти дають лише віддалені вакансії;
          запити, ключові слова й список компаній — у <code>parsers/config.json</code>.
        </p>
        <div className="srcs">
          {sources.map((s) => (
            <div key={s.key} className={`srcs-item ${s.enabled ? '' : 'off'}`}>
              <div className="head">
                <span className={`src ${s.key}`}>{s.label}</span>
                <b className="small muted" style={{ fontWeight: 500 }}>{s.region}</b>
                <label className="switch" title={s.enabled ? 'Вимкнути' : 'Увімкнути'}>
                  <input type="checkbox" checked={s.enabled} onChange={() => toggle(s)} /><span />
                </label>
              </div>
              <div className="small dim">{s.about}</div>
              <div className="small">
                У базі: <b>{s.vacancies}</b>
                {s.last && <> · останній запуск {ago(s.last.at)}: знайдено {s.last.found}, нових <b>{s.last.inserted}</b></>}
                {!s.last && <span className="dim"> · ще не запускався</span>}
              </div>
              {s.last?.error && <div className="err">{s.last.error}</div>}
              <div>
                <button className="btn ghost sm" disabled={state?.running} onClick={() => run(s)}><IRefresh size={13} />Запустити лише це</button>
              </div>
            </div>
          ))}
        </div>
      </section>

      <section className="panel">
        <h2 style={{ marginBottom: 12 }}>Історія запусків</h2>
        <table className="tbl">
          <thead><tr><th>Старт</th><th>Тривалість</th><th>Тригер</th><th>Результат</th><th>Знайдено</th><th>Нових</th><th></th></tr></thead>
          <tbody>
            {state?.runs.map((r) => {
              const dur = r.finished_at ? Math.round((new Date(r.finished_at).getTime() - new Date(r.started_at).getTime()) / 1000) : null
              return (
                <Fragment key={r.id}>
                  <tr>
                    <td>{dateTime(r.started_at)}</td>
                    <td className="muted">{r.log.startsWith('Перервано') ? '—' : dur !== null ? `${dur} с` : '…'}</td>
                    <td className="muted">{trigLabel(r.trigger)}</td>
                    <td>{!r.finished_at ? <span className="status">працює</span>
                      : r.ok ? <span className="status interview">ок</span>
                      : r.log.startsWith('Перервано') ? <span className="status archive" title="Бекенд зупинили посеред запуску">перервано</span>
                      : <span className="status rejected">помилка</span>}</td>
                    <td>{r.found}</td>
                    <td><b>{r.inserted}</b></td>
                    <td><button className="btn ghost sm" onClick={() => setOpenLog(openLog === r.id ? null : r.id)}>Лог</button></td>
                  </tr>
                  {openLog === r.id && <tr><td colSpan={7}><pre className="log">{r.log || '—'}</pre></td></tr>}
                </Fragment>
              )
            })}
            {!state?.runs.length && <tr><td colSpan={7} className="muted">Запусків ще не було.</td></tr>}
          </tbody>
        </table>
      </section>
    </div>
  )
}

function trigLabel(t: string): string {
  const [why, only] = t.split(':')
  const base = ({ schedule: 'розклад', manual: 'вручну', startup: 'старт' } as Record<string, string>)[why] ?? why
  return only ? `${base}: ${only.split(',').map((k) => SOURCE_LABEL[k] ?? k).join(', ')}` : base
}
