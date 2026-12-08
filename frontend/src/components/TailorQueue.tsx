import { useEffect, useRef, useState } from 'react'
import { api, type TailorJob } from '../api'
import { useStore } from '../store'
import { ISparkle, IX, IRefresh } from '../icons'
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
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onDown = (e: MouseEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false)
    document.addEventListener('mousedown', onDown)
    return () => document.removeEventListener('mousedown', onDown)
  }, [open])

  if (jobs.length === 0) return null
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
        <ISparkle size={16} />
        {active ? `Агент: ${active}` : 'Агент'}
        {failed > 0 && <span className="tq-err">{failed}</span>}
      </button>
      {open && (
        <div className="tq-pop">
          <div className="tq-h">Черга агента</div>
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
              <button className="icon-btn" title={j.status === 'queued' || j.status === 'running' ? 'Скасувати' : 'Прибрати зі списку'}
                onClick={() => act(() => api.deleteTailorJob(j.id))}><IX size={15} /></button>
            </div>
          ))}
          <div className="tq-foot">Готові CV і листи — у вакансії та на сторінці «Мої CV»; оцінки — у картці компанії.</div>
        </div>
      )}
    </div>
  )
}

const rank = (j: TailorJob) => ({ running: 0, queued: 1, error: 2, done: 3 })[j.status]
