import { Fragment, useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { api, SOURCE_LABEL, vacancySources, type Doc, type Vacancy } from '../api'
import { dismissClosedQuestion, openVacancyTab, useVacancyTab } from '../vacancyTab'
import { useStore } from '../store'
import {
  IBars, IBuilding, ICalendar, ICheck, IChevronLeft, IChevronRight, IExternal, IFile, IFilter, IMonitor, IPin, IPlus,
  ISend, ISparkle, IStar, IX,
} from '../icons'
import { ago, formatText, levelText, locationText } from '../util'
import ApplyDialog from '../components/ApplyDialog'
import TailoredDocs from '../components/TailoredDocs'
import TailorQueue from '../components/TailorQueue'
import VacancyDescription from '../components/VacancyDescription'
import CompanyCard from '../components/CompanyCard'

type Tab = 'new' | 'not_interested' | 'saved'

const TABS: Tab[] = ['new', 'not_interested', 'saved']

export default function FeedPage() {
  const { id: idParam } = useParams()
  const routeId = idParam && /^\d+$/.test(idParam) ? Number(idParam) : null
  const nav = useNavigate()
  const { refresh, toast, meta, filters, setFilterOpen, version, enqueueTailor, jobFor } = useStore()
  // Підказка про шаблон листа — лише поки шаблону немає.
  const [hasLetter, setHasLetter] = useState<boolean | null>(null)
  useEffect(() => {
    api.documents().then((d) => setHasLetter(d.some((x) => x.kind === 'cover_letter' && x.vacancy_id === null))).catch(() => {})
  }, [])
  const [tab, setTab] = useState<Tab>('new')
  const [lists, setLists] = useState<Record<Tab, Vacancy[]>>({ new: [], not_interested: [], saved: [] })
  const [loaded, setLoaded] = useState(false)
  const [opened, setOpened] = useState<Vacancy | null>(null) // вакансія поза вкладками стрічки («Буду подаватися»)
  const [shortNav, setShortNav] = useState<Vacancy[] | null>(null)
  const [asked, setAsked] = useState(false) // після «Відгукнутися» питаємо, чи подався
  const vtab = useVacancyTab() // вкладка вакансії на сайті-джерелі, яку відкрили ми
  // «Буду подаватися»: скільки всього і скільки ще без CV — агент пише їх пачками по meta.tailor_batch
  const [short, setShort] = useState<{ total: number; noCv: number } | null>(null)
  useEffect(() => {
    api.board().then((b) => {
      const s = b.filter((x) => x.status === 'shortlist')
      setShort({ total: s.length, noCv: s.filter((x) => !x.has_tailored_cv).length })
    }).catch(() => {})
  }, [version])
  const [applyFor, setApplyFor] = useState<Vacancy | null>(null)
  const [docs, setDocs] = useState<Doc[]>([])

  const load = useCallback(async () => {
    const [n, ni, s] = await Promise.all([api.feed('new'), api.feed('not_interested'), api.feed('saved')])
    setLists({ new: n, not_interested: ni, saved: s })
    setLoaded(true)
  }, [])

  useEffect(() => { load().catch((e) => toast(e.message, true)) }, [load, toast, version])

  // Вкладка, якій належить вакансія з адреси. Поточна вкладка має пріоритет,
  // бо збережена вакансія є і в «Нових», і в «Збережених».
  const activeTab: Tab = routeId != null && lists[tab].some((v) => v.id === routeId)
    ? tab
    : (TABS.find((t) => routeId != null && lists[t].some((v) => v.id === routeId)) ?? tab)
  const inFeed = routeId != null && TABS.some((t) => lists[t].some((v) => v.id === routeId))
  const shortItem = !inFeed ? shortNav?.find((s) => s.id === routeId) : undefined
  const browsingShort = !inFeed && ((opened?.id === routeId && opened.status === 'shortlist') || shortItem?.status === 'shortlist')
  const list = browsingShort ? (shortNav?.length ? shortNav : opened ? [opened] : []) : lists[activeTab]
  const idx = routeId == null ? -1 : list.findIndex((v) => v.id === routeId)
  const raw = idx >= 0 ? list[idx] : undefined
  const v: Vacancy | undefined = raw && opened?.id === raw.id ? { ...raw, ...opened } : raw

  // /feed без id відкриває першу вакансію поточної вкладки: /feed/123
  useEffect(() => {
    if (!loaded || routeId != null) return
    const first = lists[tab][0]
    if (first) nav(`/feed/${first.id}`, { replace: true })
  }, [loaded, routeId, tab, lists, nav])

  // id немає у стрічці — це «Буду подаватися» з дошки. Показуємо її і сусідів тієї ж стадії.
  useEffect(() => {
    if (!loaded || routeId == null) return
    if (TABS.some((t) => lists[t].some((v) => v.id === routeId))) {
      setOpened(null)
      setShortNav(null)
      return
    }
    let cancel = false
    api.vacancy(routeId).then(async (d) => {
      if (cancel) return
      if (d.status !== 'shortlist') {
        const fallback = lists.new[0] ?? lists.saved[0] ?? lists.not_interested[0]
        nav(fallback ? `/feed/${fallback.id}` : '/feed', { replace: true })
        return
      }
      setOpened(d)
      const board = await api.board()
      if (cancel) return
      const shorts = board.filter((s) => s.status === 'shortlist').map((s) => (s.id === d.id ? { ...s, ...d } : s))
      setShortNav(shorts.length ? shorts : [d])
    }).catch((e) => {
      if (cancel) return
      toast((e as Error).message, true)
      const fallback = lists.new[0] ?? lists.saved[0] ?? lists.not_interested[0]
      nav(fallback ? `/feed/${fallback.id}` : '/feed', { replace: true })
    })
    return () => { cancel = true }
  }, [loaded, routeId, lists, nav, toast])

  useEffect(() => { setAsked(false); window.scrollTo(0, 0) }, [v?.id])
  useEffect(() => {
    setDocs([])
    if (v) api.vacancy(v.id).then((d) => setDocs(d.documents)).catch(() => {})
  }, [v?.id, version]) // id, не весь об'єкт; version — щоб підтягнути щойно готове CV

  const go = useCallback((d: number) => {
    const next = list[idx + d]
    if (next) nav(`/feed/${next.id}`)
  }, [list, idx, nav])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest('input, textarea, select') || applyFor) return
      if (e.key === 'ArrowRight') go(1)
      if (e.key === 'ArrowLeft') go(-1)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [go, applyFor])

  const done = async () => {
    // Вакансія пішла з поточного списку — відкриваємо сусідню, її id лишається в адресі.
    const next = list[idx + 1] ?? list[idx - 1]
    await load()
    refresh()
    if (next && next.id !== v?.id) nav(`/feed/${next.id}`, { replace: true })
    else nav('/feed', { replace: true })
  }

  const notInterested = async () => {
    if (!v) return
    await api.patchVacancy(v.id, { status: !browsingShort && activeTab === 'not_interested' ? 'new' : 'not_interested' })
    done()
  }

  // «Буду подаватися»: збираюсь податись — CV адаптуються пачкою одним запитом.
  const shortlist = async () => {
    if (!v || v.status === 'shortlist') return
    try {
      await api.patchVacancy(v.id, { status: 'shortlist' })
      toast('Додано в «Буду подаватися» на дошці')
    } catch (e) {
      toast((e as Error).message, true)
      return
    }
    done()
  }

  const toggleStar = async () => {
    if (!v) return
    const starred = !v.starred
    await api.patchVacancy(v.id, { starred })
    if (opened?.id === v.id) setOpened({ ...opened, starred })
    await load()
  }

  // Вакансія відкривається в нашій керованій вкладці: коли вирішиш (подався / не цікаво /
  // буду подаватися), вона закриється сама; закриєш її сам — спитаємо, що там було.
  const openSite = (url = v?.url) => {
    if (!v || !url) return
    openVacancyTab({ id: v.id, title: v.title, company: v.company, url })
    setAsked(true)
  }
  const respond = () => openSite()
  const closedHere = !!v && vtab.closedUndecided?.id === v.id
  const askNow = asked || closedHere || (!!v && vtab.open?.id === v.id)

  // Адаптація йде у фоні: ставимо в чергу й можна гортати далі.
  const tailor = () => {
    if (!v) return
    if (!meta?.ai_enabled) return toast('Агент вимкнений: додай ключ і ввімкни провайдера для CV у «Налаштуваннях»', true)
    enqueueTailor(v.id)
  }
  const queued = v ? jobFor(v.id) : null

  const userTech = useMemo(() => new Set((filters?.technologies ?? []).map((t) => t.toLowerCase())), [filters])

  return (
    <div className="feed">
      <header className="feed-top">
        <button className="icon-btn" onClick={() => nav('/')}><IChevronLeft size={20} /></button>
        <h1>Вакансії</h1>
        <div className="tabs">
          {([['new', 'Нові'], ['not_interested', 'Нецікаві'], ['saved', 'Збережені']] as [Tab, string][]).map(([t, l]) => (
            <button key={t} className={!browsingShort && activeTab === t ? 'on' : ''} onClick={() => {
              setTab(t)
              const first = lists[t][0]
              nav(first ? `/feed/${first.id}` : '/feed')
            }}>{l} ({lists[t].length})</button>
          ))}
        </div>
        <button className="btn sm ghost" title="Таблиця всіх вакансій з парсерів: джерело, дата, зарплата, фільтри" onClick={() => nav('/vacancies')}>
          <IBars size={15} /><span className="lbl-long">Усі вакансії</span>
        </button>
        <button className="icon-btn" title="Фільтр" onClick={() => setFilterOpen(true)}><IFilter size={18} /></button>
        {short && (() => {
          const batch = meta?.tailor_batch || 15
          const inBatch = short.noCv % batch
          const toFull = inBatch ? batch - inBatch : 0
          return (
            <button className={`short-pill ${short.noCv > 0 && toFull === 0 ? 'full' : ''}`} onClick={() => nav('/')}
              title={`«Буду подаватися»: ${short.total}, з них без CV ${short.noCv}.\nАгент пише CV пачками по ${batch} за один запит, тож найвигідніше, коли вакансій без CV кратно ${batch}.`
                + (short.noCv === 0 ? '' : toFull ? `\nДо повної пачки ще ${toFull}.` : '\nПачка повна — можна запускати «Адаптувати».')}>
              <ISend size={13} /><b>{short.total}</b>
              {short.noCv > 0 && <span className="dim">без CV {short.noCv}/{Math.ceil(short.noCv / batch) * batch}</span>}
            </button>
          )
        })()}
        <div className="grow" />
        {hasLetter === false && (
          <>
            <div className="hint"><IFile size={22} />Додай шаблон супровідного листа, щоб легко адаптувати його під різні вакансії</div>
            <button className="btn dark" onClick={() => nav('/documents')}>Додати супровідний лист <IPlus /></button>
          </>
        )}
        <TailorQueue />
        <button className="btn dark" title="Адаптувати CV і лист під цю вакансію" disabled={!v || !!queued} onClick={tailor}>
          <ISparkle />{queued ? (queued.job.status === 'running' ? 'Агент пише…' : `У черзі (${queued.place})`) : <><span className="lbl-long">Адаптувати під цю вакансію</span><span className="lbl-short">Адаптувати</span></>}
        </button>
      </header>

      {loaded && !v && routeId == null && (
        <div className="feed-empty">
          <h2>{activeTab === 'new' ? 'Нових вакансій немає' : 'Тут порожньо'}</h2>
          <p>{activeTab === 'new'
            ? 'Парсер перевіряє Djinni і DOU кожні 4 години. Можна запустити його зараз або розширити фільтр.'
            : 'Сюди потраплять вакансії, які ти позначиш.'}</p>
          {activeTab === 'new' && (
            <div className="row" style={{ justifyContent: 'center' }}>
              <button className="btn" onClick={() => setFilterOpen(true)}>Змінити фільтр</button>
              <button className="btn primary" onClick={() => nav('/parsers')}>До парсерів</button>
            </div>
          )}
        </div>
      )}

      {v && (
        <div className="feed-wrap">
          <article className="feed-main">
            <div className="row">
              <div className="feed-idx">{idx + 1}/{list.length}</div>
              <div className="grow" />
              <button className="btn ghost sm icon" disabled={idx <= 0} onClick={() => go(-1)}><IChevronLeft /></button>
              <button className="btn ghost sm icon" disabled={idx < 0 || idx >= list.length - 1} onClick={() => go(1)}><IChevronRight /></button>
              <span className="kbd">← →</span>
            </div>
            <h1 className="feed-title">{v.title}</h1>
            <div className="feed-meta">
              {v.company && <span><IBuilding size={14} />{v.company}</span>}
              {locationText(v) && <><i className="sep" /><span><IPin size={14} />{locationText(v)}</span></>}
              {formatText(v) && <><i className="sep" /><span><IMonitor size={14} />{formatText(v)}</span></>}
              {v.level && <><i className="sep" /><span><IBars size={14} />{levelText(v.level)}</span></>}
              <i className="sep" /><span><ICalendar size={14} />{ago(v.published_at || v.found_at)}</span>
              {v.salary && <><i className="sep" /><span>💰 {v.salary}</span></>}
              {vacancySources(v).map((s) => (
                <Fragment key={s.source}><i className="sep" /><a href={s.url} target="_blank" rel="noreferrer" onClick={(e) => { e.preventDefault(); openSite(s.url) }} title={s.count > 1 ? `Опубліковано ${s.count} рази (різні міста)` : 'Відкрити на сайті'}>
                  {SOURCE_LABEL[s.source] ?? s.source}{s.count > 1 ? ` ×${s.count}` : ''} <IExternal size={12} /></a></Fragment>
              ))}
            </div>

            {v.skills.length > 0 && (
              <>
                <h2>Навички та технології</h2>
                <div className="chips">
                  {v.skills.map((s) => <span key={s} className={`chip ${userTech.has(s.toLowerCase()) ? 'hit' : ''}`}>{s}</span>)}
                </div>
              </>
            )}

            <h2>Опис вакансії</h2>
            <VacancyDescription html={v.description || ''} />

            <div className="facts">
              {v.experience && <p><b>Experience requirement:</b> {v.experience}</p>}
              {v.english && <p><b>English level:</b> {v.english}</p>}
              <p><b>Work format:</b> {formatText(v) || 'не вказано'}</p>
              {v.level && <p><b>Level:</b> {levelText(v.level)}</p>}
            </div>
          </article>

          <aside className="feed-side">
            <h3 className="side-title">{v.company || 'Компанія'}</h3>
            <CompanyCard v={v} />
            <h3 className="side-title" style={{ fontSize: 15 }}>Під цю вакансію</h3>
            <TailoredDocs docs={docs} onChange={() => api.vacancy(v.id).then((d) => setDocs(d.documents))} />
          </aside>
        </div>
      )}

      {v && (
        <div className="actionbar">
          {askNow && <span className="q">{closedHere ? 'Ти закрив сторінку вакансії. Подався?' : 'Ти подався на цю вакансію?'}</span>}
          {askNow ? (
            <>
              <button className="btn dark" onClick={() => setApplyFor(v)}>Так, я подався <ICheck /></button>
              <button className="btn light icon" title="Відкрити ще раз" onClick={() => openSite()}><IExternal /></button>
              {closedHere && <button className="btn light" title="Ще нічого не зробив: питання зникне, вакансія лишиться" onClick={() => { dismissClosedQuestion(); setAsked(false) }}>Ще ні</button>}
            </>
          ) : (
            <button className="btn dark" onClick={respond}>Відгукнутися <IExternal /></button>
          )}
          {v.status !== 'shortlist' && (
            <button className="btn light" title="Збираюсь податися: у колонку «Буду подаватися» на дошці, звідти CV адаптуються пачкою одним запитом" onClick={shortlist}>
              <ISend size={16} />Буду подаватися
            </button>
          )}
          <button className="btn light" onClick={notInterested}>
            {!browsingShort && activeTab === 'not_interested' ? <>Повернути в нові</> : <><IX />Не цікаво</>}
          </button>
          <button className="btn light icon" title={v.starred ? 'Прибрати із збережених' : 'Зберегти'} onClick={toggleStar}>
            <IStar filled={v.starred} />
          </button>
        </div>
      )}

      {applyFor && (
        <ApplyDialog vacancy={applyFor} onClose={() => setApplyFor(null)} onDone={() => { setApplyFor(null); done() }} />
      )}
    </div>
  )
}

