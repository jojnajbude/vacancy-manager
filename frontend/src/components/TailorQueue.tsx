import { useEffect, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, type TailorJob } from '../api'
import { useStore } from '../store'
import { IBot, IHistory, IX, IRefresh } from '../icons'
import { ago } from '../util'

const STATUS: Record<TailorJob['status'], string> = {
  queued: 'У черзі',
  running: 'Агент працює…',
  done: 'Готово',
  error: 'Помилка',
}

/** Кнопка в шапці зі станом черги адаптацій і список задач. */
export default function TailorQueue() {
  const { jobs, reloadJobs, toast } = useStore()
  const [open, setOpen] = useState(false)
  const nav = useNavigate()
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false)
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  const active = jobs.filter((j) => j.status === 'queued' || j.status === 'running').length
  const failed = jobs.filter((j) => j.status === 'error').length

  const act = async (fn: () => Promise<unknown>) => {
    try {
      await fn()
    } catch (e) {
      toast((e as Error).message, true)
    }
    reloadJobs()
  }

  return (
    <div className="tq" ref={ref}>
      <button className={`tq-btn ${active ? 'busy' : ''}`} onClick={() => setOpen(!open)} title="Черга агента: адаптації CV й оцінки компаній">
        <IBot size={16} />
        <span className="tq-label">{active ? `Агент: ${active}` : 'Агент'}</span>{active ? <span className="tq-count">{active}</span> : null}
        {failed > 0 && <span className="tq-err">{failed}</span>}
      </button>
      {open && (
        <div className="tq-pop">
          <div className="tq-h">
            <span className="grow">Черга агента</span>
            {jobs.length > active && (
              <button className="btn ghost sm" title="Прибрати готові й невдалі задачі зі сповіщень. Вони лишаться в історії агента"
                onClick={() => act(() => api.dismissFinishedJobs())}>Clear all</button>
            )}
            <button className="icon-btn" title="Історія агента: усі задачі" onClick={() => { setOpen(false); nav('/agent') }}><IHistory size={15} /></button>
          </div>
          {[...jobs].sort((a, b) => rank(a) - rank(b) || (a.status === 'queued' ? a.id - b.id : b.id - a.id)).map((j) => (
            <div key={j.id} className="tq-item">
              <div className="grow" style={{ minWidth: 0 }}>
                <div className="tq-name">{j.kind === 'company' ? `Оцінка компанії · ${j.company || '—'}` : `CV · ${j.company || '—'} · ${j.title}`}</div>
                <div className={`tq-st ${j.status}`}>
                  {STATUS[j.status]}
                  {j.status === 'done' && j.model && <span className="dim"> · {j.model}</span>}
                  {(j.status === 'done' || j.status === 'error') && <span className="dim"> · {ago(j.finished_at)}</span>}
                </div>
                {j.status === 'error' && <div className="tq-msg">{j.error}</div>}
              </div>
              {j.status === 'error' && (
                <button className="icon-btn" title="Спробувати ще раз" onClick={() => act(() => api.retryTailorJob(j.id))}><IRefresh size={15} /></button>
              )}
              {j.status === 'queued' || j.status === 'running'
                ? <button className="icon-btn" title="Скасувати" onClick={() => act(() => api.deleteTailorJob(j.id))}><IX size={15} /></button>
                : <button className="icon-btn" title="Прибрати зі сповіщень (лишиться в історії)" onClick={() => act(() => api.dismissTailorJob(j.id))}><IX size={15} /></button>}
            </div>
          ))}
          {!jobs.length && <div className="tq-empty small dim">Сповіщень немає. Усі задачі — в історії.</div>}
          <div className="tq-foot">Готові CV і листи — у вакансії та на сторінці «Мої CV»; оцінки — у картці компанії.</div>
        </div>
      )}
    </div>
  )
}

const rank = (j: TailorJob) => ({ running: 0, queued: 1, error: 2, done: 3 })[j.status]
