import { useEffect, useState } from 'react'
import { api, type Task } from '../api'
import { useStore } from '../store'
import { IBriefcase, IClipboard, IMic, IPencil, IPhone, IPlus, ISend, IX } from '../icons'
import AddVacancyDialog from './AddVacancyDialog'
import { localDate } from '../util'

function Ring({ value, goal }: { value: number; goal: number }) {
  const pct = goal > 0 ? Math.min(1, value / goal) : 0
  return (
    <div className="ring" style={{ background: `conic-gradient(var(--green) ${pct * 360}deg, var(--line-2) 0)`, padding: 4 }}>
      <div style={{ width: '100%', height: '100%', borderRadius: '50%', background: 'var(--panel)' }} />
    </div>
  )
}

export default function Sidebar({ onOpenVacancy }: { onOpenVacancy: (id: number) => void }) {
  const { stats, version, refresh } = useStore()
  const [tasks, setTasks] = useState<Task[]>([])
  const [adding, setAdding] = useState(false)
  const [newTask, setNewTask] = useState<string | null>(null)

  useEffect(() => { api.tasks().then(setTasks).catch(() => {}) }, [version])

  const t = stats?.today
  const s = stats?.by_status ?? {}

  const addTask = async () => {
    if (newTask?.trim()) await api.addTask({ title: newTask.trim() })
    setNewTask(null)
    refresh()
  }

  return (
    <aside className="sidebar">
      <div className="side-h">Статистика за сьогодні</div>
      <div className="today">
        <div className="box">
          <Ring value={t?.applications ?? 0} goal={t?.applications_goal ?? 0} />
          <div className="t">Відгуки</div>
          <div className="n">{t?.applications ?? 0}<small>/{t?.applications_goal ?? 0}</small></div>
        </div>
        <div className="box">
          <Ring value={t?.followups ?? 0} goal={t?.followups_goal ?? 0} />
          <div className="t">Фолоу-апи</div>
          <div className="n">{t?.followups ?? 0}<small>/{t?.followups_goal ?? 0}</small></div>
        </div>
      </div>

      <div className="side-h">Загальний прогрес</div>
      <div className="progress">
        <div className="li"><ISend size={15} />Буду подаватися<b>{s.shortlist ?? 0}</b></div>
        <div className="li"><IClipboard size={15} />Відгуки<b>{s.applied ?? 0}</b></div>
        <div className="li"><IPhone size={15} />Фолоу-апи<b>{s.followup ?? 0}</b></div>
        <div className="li"><IPencil size={15} />Тестові<b>{s.test ?? 0}</b></div>
        <div className="li"><IMic size={15} />Співбесіди<b>{s.interview ?? 0}</b></div>
        <div className="li"><IBriefcase size={15} />Офери<b>{s.offer ?? 0}</b></div>
      </div>

      <button className="side-action" onClick={() => setAdding(true)}>
        <IBriefcase size={16} />Зовнішня вакансія<IPlus className="plus" size={20} />
      </button>

      <div className="side-h">
        Завдання на сьогодні
        <button className="icon-btn" style={{ width: 24, height: 24, color: 'var(--muted)' }} onClick={() => setNewTask('')}><IPlus size={18} /></button>
      </div>
      {newTask !== null && (
        <input className="input" autoFocus placeholder="Що зробити? Enter — зберегти" value={newTask}
          onChange={(e) => setNewTask(e.target.value)} onBlur={addTask}
          onKeyDown={(e) => { if (e.key === 'Enter') addTask(); if (e.key === 'Escape') setNewTask(null) }}
          style={{ marginBottom: 8 }} />
      )}
      {tasks.length === 0 && newTask === null && <p className="small muted" style={{ textAlign: 'center' }}>Ще нічого не заплановано</p>}
      {tasks.map((task) => (
        <div key={task.id} className={`task ${task.done ? 'done' : ''}`}>
          <input type="checkbox" checked={task.done} onChange={async () => { await api.updateTask(task.id, { done: !task.done }); refresh() }} />
          <span style={{ cursor: task.vacancy_id ? 'pointer' : 'default' }} onClick={() => task.vacancy_id && onOpenVacancy(task.vacancy_id)}>
            {task.title}
            {task.due_date < localDate() && !task.done && <span className="err small"> · прострочено</span>}
          </span>
          <button className="x" onClick={async () => { await api.deleteTask(task.id); refresh() }}><IX size={14} /></button>
        </div>
      ))}
      {adding && <AddVacancyDialog onClose={() => setAdding(false)} />}
    </aside>
  )
}
