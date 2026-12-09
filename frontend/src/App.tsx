import { NavLink, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { useState, type ReactNode } from 'react'
import { useStore } from './store'
import { IBars, IBook, IBoard, IChevronRight, IFile, IFilter, IRefresh, ISearch, ISliders, ITable } from './icons'
import BoardPage from './pages/BoardPage'
import FeedPage from './pages/FeedPage'
import TablePage from './pages/TablePage'
import DocumentsPage from './pages/DocumentsPage'
import ParsersPage from './pages/ParsersPage'
import SettingsPage from './pages/SettingsPage'
import AllVacanciesPage from './pages/AllVacanciesPage'
import AgentHistoryPage from './pages/AgentHistoryPage'
import DocsPage from './pages/DocsPage'
import FilterPanel from './components/FilterPanel'
import TailorQueue from './components/TailorQueue'
import VacancyTabPrompt from './components/VacancyTabPrompt'

export default function App() {
  const { filterOpen } = useStore()
  return (
    <>
      <Routes>
        <Route path="/" element={<Shell search><BoardPage /></Shell>} />
        <Route path="/table" element={<Shell search><TablePage /></Shell>} />
        <Route path="/vacancies" element={<Shell><AllVacanciesPage /></Shell>} />
        <Route path="/documents" element={<Shell><DocumentsPage /></Shell>} />
        <Route path="/parsers" element={<Shell><ParsersPage /></Shell>} />
        <Route path="/settings" element={<Shell><SettingsPage /></Shell>} />
        <Route path="/agent" element={<Shell><AgentHistoryPage /></Shell>} />
        <Route path="/docs" element={<Shell><DocsPage /></Shell>} />
        <Route path="/feed/:id?" element={<FeedPage />} />
      </Routes>
      {filterOpen && <FilterPanel />}
      <VacancyTabPrompt />
    </>
  )
}

/** Пошуковий рядок шапки передається сторінкам через ?q= */
function Shell({ children, search }: { children: ReactNode; search?: boolean }) {
  const { stats, setFilterOpen } = useStore()
  const nav = useNavigate()
  const loc = useLocation()
  const params = new URLSearchParams(loc.search)
  const [q, setQ] = useState(params.get('q') ?? '')
  const [searchOpen, setSearchOpen] = useState(!!q)

  const onSearch = (v: string) => {
    setQ(v)
    const p = new URLSearchParams(loc.search)
    if (v) p.set('q', v)
    else p.delete('q')
    nav({ pathname: loc.pathname, search: p.toString() }, { replace: true })
  }

  return (
    <>
      <header className="topbar">
        <h1>Вакансії</h1>
        <nav className="nav">
          <NavLink to="/" end><IBoard size={15} />Дошка</NavLink>
          <NavLink to="/table"><ITable size={15} />Таблиця</NavLink>
          <NavLink to="/vacancies"><IBars size={15} />Усі вакансії</NavLink>
          <NavLink to="/documents"><IFile size={15} />Мої CV</NavLink>
          <NavLink to="/parsers"><IRefresh size={15} />Парсери</NavLink>
          <NavLink to="/settings"><ISliders size={15} />Налаштування</NavLink>
          <NavLink to="/docs"><IBook size={15} />Docs</NavLink>
        </nav>
        <div className="spacer" />
        {search && (
          <div className="searchbox">
            {searchOpen && (
              <input autoFocus placeholder="Компанія, посада, нотатки…" value={q} onChange={(e) => onSearch(e.target.value)}
                onKeyDown={(e) => e.key === 'Escape' && (onSearch(''), setSearchOpen(false))} />
            )}
            <button className="icon-btn" title="Пошук" onClick={() => setSearchOpen(!searchOpen)}><ISearch size={20} /></button>
          </div>
        )}
        <TailorQueue />
        <div className="vsep" />
        <button className="icon-btn" title="Фільтр вакансій" onClick={() => setFilterOpen(true)}>
          <IFilter size={20} />
          <span className="dot" />
        </button>
        <a className="new-count" href="/feed" onClick={(e) => { e.preventDefault(); nav('/feed') }}>
          {stats?.new_matching ?? 0} нових
        </a>
        <button className="btn primary cta" onClick={() => nav('/feed')}>
          Відгукнутися <IChevronRight />
        </button>
      </header>
      {children}
    </>
  )
}
