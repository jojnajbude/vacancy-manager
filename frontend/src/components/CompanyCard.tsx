import { useEffect, useState } from 'react'
import { api, type Company, type Vacancy } from '../api'
import { useStore } from '../store'
import { IBuilding, IRefresh, ISparkle } from '../icons'
import { ago } from '../util'

const CONFIDENCE = { low: 'мало даних', medium: 'середня впевненість', high: 'висока впевненість' }

function scoreClass(s: number): string {
  if (s < 4) return 'bad'
  if (s < 6) return 'risky'
  if (s < 8) return 'ok'
  return 'good'
}

/** Картка компанії в стрічці: оцінка агента за відгуками з DOU і посилання. */
export default function CompanyCard({ v }: { v: Vacancy }) {
  const { version, meta, enqueueCompanyRating, companyJobFor } = useStore()
  const [state, setState] = useState<{ key: string; supported: boolean; company: Company | null } | null>(null)

  useEffect(() => {
    setState(null)
    api.vacancyCompany(v.id).then(setState).catch(() => {})
  }, [v.id, version])

  const c = state?.company
  const rated = !!c?.rated_at
  const verdict = c && 'summary' in c.verdict ? c.verdict : null
  const job = state?.key ? companyJobFor(state.key) : null
  const busy = job ? (job.job.status === 'running' ? 'Агент читає відгуки…' : `У черзі (${job.place})`) : ''

  const rateBtn = (label: string, small?: boolean) => (
    <button className={`btn sm ${small ? 'ghost' : ''}`} disabled={!!job || !meta?.company_ai}
      title={meta?.company_ai ? 'Агент прочитає сторінку компанії й відгуки на DOU та поставить оцінку' : 'Ввімкни провайдера для оцінки компаній у «Налаштуваннях»'}
      onClick={() => enqueueCompanyRating(v.id)}>
      {small ? <IRefresh size={13} /> : <ISparkle size={14} />}{busy || label}
    </button>
  )

  const links = v.company && (
    <div className="row" style={{ justifyContent: 'center', marginTop: 12 }}>
      <a className="btn sm" target="_blank" rel="noreferrer" href={c?.url || douCompanyUrl(v)}>DOU</a>
      {c?.info.reviews_total ? (
        <a className="btn sm" target="_blank" rel="noreferrer" href={(c.url || douCompanyUrl(v)) + 'reviews/'}>
          Відгуки ({c.info.reviews_total})
        </a>
      ) : null}
      <a className="btn sm" target="_blank" rel="noreferrer"
        href={`https://www.linkedin.com/search/results/companies/?${new URLSearchParams({ keywords: v.company })}`}>LinkedIn</a>
    </div>
  )

  if (!rated) {
    return (
      <div className="side-card">
        <div className="ico"><IBuilding size={26} /></div>
        <div style={{ color: 'var(--text)', fontWeight: 600 }}>Інформації про компанію поки немає</div>
        {state?.supported ? (
          <>
            <p className="cc-hint">Агент прочитає сторінку компанії та відгуки працівників на DOU і оцінить її як роботодавця від 0 до 10.</p>
            {rateBtn('Оцінити компанію')}
          </>
        ) : state ? (
          <p className="cc-hint">Оцінка поки працює лише для компаній з DOU.</p>
        ) : null}
        {links}
      </div>
    )
  }

  const info = [c!.info.size, c!.info.offices].filter(Boolean)
  return (
    <div className="side-card cc">
      <div className="cc-top">
        {c!.score !== null ? (
          <div className={`cc-score ${scoreClass(c!.score)}`}>
            <b>{c!.score.toFixed(1)}</b><span>/10</span>
          </div>
        ) : (
          <div className="cc-score none"><b>—</b></div>
        )}
        <div className="cc-meta">
          {info.map((x) => <div key={x}>{x}</div>)}
          {verdict?.confidence && <div className="dim">{CONFIDENCE[verdict.confidence]}{c!.info.reviews_total ? ` · ${c!.info.reviews_total} відгуків` : ''}</div>}
        </div>
      </div>
      {verdict?.summary && <p className="cc-summary">{verdict.summary}</p>}
      {!!verdict?.red_flags?.length && (
        <div className="cc-block flags">
          <div className="cc-h">Червоні прапорці</div>
          <ul>{verdict.red_flags.map((x, i) => <li key={i}>{x}</li>)}</ul>
        </div>
      )}
      {!!verdict?.pros?.length && (
        <div className="cc-block pros">
          <div className="cc-h">Плюси</div>
          <ul>{verdict.pros.map((x, i) => <li key={i}>{x}</li>)}</ul>
        </div>
      )}
      {!!verdict?.cons?.length && (
        <div className="cc-block cons">
          <div className="cc-h">Мінуси</div>
          <ul>{verdict.cons.map((x, i) => <li key={i}>{x}</li>)}</ul>
        </div>
      )}
      <div className="cc-foot">
        <span>Оцінено {ago(c!.rated_at)}{c!.model ? ` · ${c!.model}` : ''}</span>
        {rateBtn('Оновити', true)}
      </div>
      {links}
    </div>
  )
}

/** Сторінка компанії на DOU: для вакансій з DOU — пряме посилання з URL вакансії, інакше пошук за назвою. */
export function douCompanyUrl(v: Vacancy): string {
  const slug = v.url.match(/jobs\.dou\.ua\/companies\/([^/?#]+)/)?.[1]
  if (slug) return `https://jobs.dou.ua/companies/${slug}/`
  return `https://jobs.dou.ua/companies/?${new URLSearchParams({ name: v.company })}`
}
