import { useEffect, useRef, useState, type DragEvent } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { api, BOARD_COLUMNS, type Status, type Vacancy } from '../api'
import { useStore } from '../store'
import { IArchive, IBriefcase, IClipboard, IFile, IMic, IPencil, IPhone, ISparkle, IStar, IUser, IWeb, IXCircle } from '../icons'
import { ddmm } from '../util'
import Sidebar from '../components/Sidebar'
import VacancyDrawer from '../components/VacancyDrawer'

const COL_ICON: Record<string, JSX.Element> = {
  shortlist: <IStar size={14} />,
  applied: <IClipboard size={14} />, followup: <IPhone size={14} />, test: <IPencil size={14} />, interview: <IMic size={14} />,
  rejected: <IXCircle size={14} />, offer: <IBriefcase size={14} />, archive: <IArchive size={14} />,
}

export default function BoardPage() {
  const nav = useNavigate()
  const { version, refresh, toast, jobs, jobFor, enqueueTailorBatch, meta } = useStore()
  const q = new URLSearchParams(useLocation().search).get('q') ?? ''
  const [items, setItems] = useState<Vacancy[]>([])
  const [openId, setOpenId] = useState<number | null>(null)
  const [dragId, setDragId] = useState<number | null>(null)
  const [overCol, setOverCol] = useState<Status | null>(null)
  const [picked, setPicked] = useState<Set<number>>(new Set())
  const dragged = useRef(false)

  // Стан адаптації картки: активна задача або остання завершена за добу.
  const tailorState = (id: number) => {
    const active = jobFor(id)
    if (active) return active.job.status === 'running' ? 'пише…' : `у черзі ${active.place}`
    const last = jobs.filter((j) => j.kind === 'tailor' && j.vacancy_id === id).sort((a, b) => b.id - a.id)[0]
    if (last?.status === 'done') return 'CV готове'
    if (last?.status === 'error') return 'помилка'
    return ''
  }
  const togglePick = (id: number) => setPicked((s) => {
    const n = new Set(s)
    if (n.has(id)) n.delete(id)
    else n.add(id)
    return n
  })
  const tailorPicked = async (ids: number[]) => {
    if (await enqueueTailorBatch(ids)) setPicked(new Set())
  }

  useEffect(() => { api.board(q).then(setItems).catch((e) => toast(e.message, true)) }, [version, q, toast])

  const drop = async (e: DragEvent, status: Status) => {
    e.preventDefault()
    setOverCol(null)
    const id = Number(e.dataTransfer.getData('text/plain'))
    const v = items.find((x) => x.id === id)
    if (!v || v.status === status) return
    setItems((xs) => xs.map((x) => (x.id === id ? { ...x, status, updated_at: new Date().toISOString() } : x)))
    try {
      await api.patchVacancy(id, { status })
      refresh()
    } catch (err) {
      toast((err as Error).message, true)
      refresh()
    }
  }

  return (
    <div className="layout">
      <Sidebar onOpenVacancy={setOpenId} />
      <main className="board">
        {BOARD_COLUMNS.map((col) => {
          const list = items.filter((v) => v.status === col.status)
          const isShort = col.status === 'shortlist'
          const pickedHere = isShort ? list.filter((v) => picked.has(v.id)).map((v) => v.id) : []
          return (
            <section key={col.status} className={`col ${overCol === col.status ? 'over' : ''}`}
              onDragOver={(e) => { e.preventDefault(); setOverCol(col.status) }}
              onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node)) setOverCol(null) }}
              onDrop={(e) => drop(e, col.status)}>
              <div className="col-h">{COL_ICON[col.status]}{col.label}<span className="cnt">{list.length}</span></div>
              {isShort && list.length > 0 && (
                <div className="pick-bar">
                  <label className="pick-all">
                    <input type="checkbox" checked={pickedHere.length === list.length}
                      onChange={(e) => setPicked(e.target.checked ? new Set(list.map((v) => v.id)) : new Set())} />
                    Усі
                  </label>
                  <button className="btn sm dark" disabled={!pickedHere.length || !meta?.ai_enabled}
                    title={`Агент напише CV і листи для вибраних вакансій одним запитом (до ${meta?.tailor_batch ?? 15} за раз)`}
                    onClick={() => tailorPicked(pickedHere)}>
                    <ISparkle size={13} />Адаптувати{pickedHere.length ? ` (${pickedHere.length})` : ''}
                  </button>
                </div>
              )}
              <div className="col-body">
                {list.length === 0 && col.empty && (
                  <div className="empty-col"><IWeb size={38} /><div>{col.empty}</div></div>
                )}
                {list.map((v) => (
                  <article key={v.id} className={`card ${dragId === v.id ? 'dragging' : ''} ${isShort && picked.has(v.id) ? 'picked' : ''}`} draggable
                    onDragStart={(e) => { dragged.current = true; e.dataTransfer.setData('text/plain', String(v.id)); setDragId(v.id) }}
                    onDragEnd={() => { setDragId(null); setTimeout(() => { dragged.current = false }, 0) }}
                    onClick={() => {
                      if (dragged.current) return
                      // «Обрані» відкриваються у стрічці; решта стадій — у картці деталей.
                      if (v.status === 'shortlist') nav(`/feed/${v.id}`)
                      else setOpenId(v.id)
                    }}>
                    {v.manual && <div className="manual">Ти додав цю вакансію</div>}
                    <div className="top">
                      <div className="company">{v.company || '—'}</div>
                      <div className="date">{ddmm(v.applied_at || v.updated_at)}</div>
                    </div>
                    <div className="title">{v.title}</div>
                    {isShort && (
                      <div className="pick-row" onClick={(e) => e.stopPropagation()}>
                        <label><input type="checkbox" checked={picked.has(v.id)} onChange={() => togglePick(v.id)} />на адаптацію</label>
                        {tailorState(v.id) && <span className={`pill ${tailorState(v.id) === 'помилка' ? 'err' : ''}`}>{tailorState(v.id)}</span>}
                      </div>
                    )}
                    {(v.resume_title || v.cover_letter_title || v.contacts_count > 0) && (
                      <div className="meta">
                        {v.resume_title && <span className="pill" title={v.resume_title}><IFile size={11} />CV</span>}
                        {v.cover_letter_title && <span className="pill" title={v.cover_letter_title}>✉ лист</span>}
                        {v.contacts_count > 0 && <span className="pill"><IUser size={11} />{v.contacts_count}</span>}
                      </div>
                    )}
                  </article>
                ))}
              </div>
            </section>
          )
        })}
      </main>
      {openId !== null && <VacancyDrawer id={openId} onClose={() => setOpenId(null)} />}
    </div>
  )
}
