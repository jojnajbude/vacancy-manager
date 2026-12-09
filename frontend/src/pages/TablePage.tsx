import { vacancyLinkClick } from '../vacancyTab'
import { useEffect, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { api, BOARD_COLUMNS, SOURCE_LABEL, vacancySources, STATUS_LABEL, type Status, type Vacancy } from '../api'
import { useStore } from '../store'
import { IExternal } from '../icons'
import { ddmm } from '../util'
import VacancyDrawer from '../components/VacancyDrawer'

type SortKey = 'applied_at' | 'company' | 'status'

/** Таблиця всіх відгуків: стадія, яке CV і лист пішли, посилання, контакти. */
export default function TablePage() {
  const { version, refresh, toast } = useStore()
  const q = new URLSearchParams(useLocation().search).get('q') ?? ''
  const [items, setItems] = useState<Vacancy[]>([])
  const [status, setStatus] = useState<Status | ''>('')
  const [sort, setSort] = useState<SortKey>('applied_at')
  const [openId, setOpenId] = useState<number | null>(null)

  useEffect(() => { api.board(q).then(setItems).catch((e) => toast(e.message, true)) }, [version, q, toast])

  const order = BOARD_COLUMNS.map((c) => c.status)
  const rows = items
    .filter((v) => !status || v.status === status)
    .sort((a, b) => {
      if (sort === 'company') return (a.company || a.title).localeCompare(b.company || b.title)
      if (sort === 'status') return order.indexOf(a.status) - order.indexOf(b.status)
      return (b.applied_at || b.updated_at).localeCompare(a.applied_at || a.updated_at)
    })

  const setRowStatus = async (v: Vacancy, s: Status) => {
    setItems((xs) => xs.map((x) => (x.id === v.id ? { ...x, status: s } : x)))
    await api.patchVacancy(v.id, { status: s })
    refresh()
  }

  const exportCsv = () => {
    const head = ['Компанія', 'Посада', 'Стадія', 'Подався', 'CV', 'Супровідний', 'Контакти', 'Джерело', 'Посилання', 'Нотатки']
    const esc = (s: string | number) => `"${String(s).replace(/"/g, '""')}"`
    const lines = rows.map((v) => [v.company, v.title, STATUS_LABEL[v.status], ddmm(v.applied_at), v.resume_title, v.cover_letter_title,
      v.contacts_count, vacancySources(v).map((s) => SOURCE_LABEL[s.source] ?? s.source).join(' / '), v.url, v.notes].map(esc).join(','))
    const blob = new Blob(['﻿' + [head.map(esc).join(','), ...lines].join('\n')], { type: 'text/csv;charset=utf-8' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = 'vidguky.csv'
    a.click()
  }

  return (
    <div className="page">
      <div className="row" style={{ marginBottom: 16 }}>
        <select className="select" style={{ width: 200 }} value={status} onChange={(e) => setStatus(e.target.value as Status | '')}>
          <option value="">Усі стадії ({items.length})</option>
          {BOARD_COLUMNS.map((c) => (
            <option key={c.status} value={c.status}>{c.label} ({items.filter((v) => v.status === c.status).length})</option>
          ))}
        </select>
        <select className="select" style={{ width: 220 }} value={sort} onChange={(e) => setSort(e.target.value as SortKey)}>
          <option value="applied_at">Спершу нещодавні</option>
          <option value="company">За компанією</option>
          <option value="status">За стадією</option>
        </select>
        <div className="grow" />
        <button className="btn sm" onClick={exportCsv}>Експорт CSV</button>
      </div>
      <table className="tbl">
        <thead>
          <tr>
            <th>Компанія</th><th>Посада</th><th>Стадія</th><th>Подався</th><th>Резюме</th><th>Супровідний</th>
            <th>Контакти</th><th>Джерело</th><th></th>
          </tr>
        </thead>
        <tbody>
          {rows.map((v) => (
            <tr key={v.id}>
              <td style={{ cursor: 'pointer', fontWeight: 600 }} onClick={() => setOpenId(v.id)}>{v.company || '—'}</td>
              <td style={{ cursor: 'pointer', maxWidth: 340 }} onClick={() => setOpenId(v.id)}>{v.title}</td>
              <td>
                <select className={`select status ${v.status}`} value={v.status} onChange={(e) => setRowStatus(v, e.target.value as Status)}>
                  {BOARD_COLUMNS.map((c) => <option key={c.status} value={c.status}>{c.label}</option>)}
                </select>
              </td>
              <td className="muted">{ddmm(v.applied_at)}</td>
              <td className={v.resume_title ? '' : 'dim'}>{v.resume_title || '—'}</td>
              <td className={v.cover_letter_title ? '' : 'dim'}>{v.cover_letter_title || '—'}</td>
              <td className={v.contacts_count ? '' : 'dim'}>{v.contacts_count || '—'}</td>
              <td className="muted">{vacancySources(v).map((s) => SOURCE_LABEL[s.source] ?? s.source).join(', ')}</td>
              <td>{v.url && <a className="btn ghost sm icon" href={v.url} target="_blank" rel="noreferrer" onClick={vacancyLinkClick({ id: v.id, title: v.title, company: v.company, url: v.url })} title="Оригінал"><IExternal size={14} /></a>}</td>
            </tr>
          ))}
          {rows.length === 0 && (
            <tr><td colSpan={9} className="muted" style={{ textAlign: 'center', padding: 40 }}>
              Поки немає відгуків. Перейди в «Відгукнутися», щоб переглянути нові вакансії.
            </td></tr>
          )}
        </tbody>
      </table>
      {openId !== null && <VacancyDrawer id={openId} onClose={() => setOpenId(null)} />}
    </div>
  )
}
