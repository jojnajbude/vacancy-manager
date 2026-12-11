import { vacancyDecided } from './vacancyTab'
export type Status =
  | 'new' | 'not_interested' | 'shortlist' | 'applied' | 'followup' | 'test'
  | 'interview' | 'rejected' | 'offer' | 'archive'

export interface VacancyLink { source: string; url: string; salary: string }

/** Джерела вакансії без повторів: основне першим, далі інші сайти. url — перша публікація, count — скільки їх на сайті. */
export function vacancySources(v: Pick<Vacancy, 'source' | 'url' | 'salary' | 'links'>): { source: string; url: string; count: number }[] {
  const out: { source: string; url: string; count: number }[] = []
  for (const p of [{ source: v.source, url: v.url, salary: v.salary }, ...(v.links ?? [])]) {
    const have = out.find((o) => o.source === p.source)
    if (have) { have.count++; if (!have.url) have.url = p.url }
    else out.push({ source: p.source, url: p.url, count: 1 })
  }
  return out
}

export interface Vacancy {
  id: number
  source: string
  external_id: string
  url: string
  title: string
  company: string
  specialization: string
  level: string
  remote: boolean
  office: boolean
  cities: string[]
  country: string
  salary: string
  skills: string[]
  description?: string
  experience: string
  english: string
  published_at: string
  found_at: string
  status: Status
  starred: boolean
  manual: boolean
  notes: string
  resume_id: number | null
  cover_letter_id: number | null
  applied_at: string
  updated_at: string
  resume_title: string
  cover_letter_title: string
  contacts_count: number
  has_tailored_cv: boolean
  has_followup: boolean
  /** Автопошук (з LinkedIn) не знайшов рекрутерів, і контактів досі немає */
  recruiters_not_found: boolean
  /** Інші публікації тієї самої вакансії: інші сайти або інші міста того самого сайту */
  links?: VacancyLink[]
  matches?: boolean // лише в api.allVacancies: проходить фільтр стрічки
  company_score?: number | null // лише в api.allVacancies
}

export interface Contact {
  id: number
  vacancy_id: number
  name: string
  role: string
  email: string
  telegram: string
  linkedin: string
  phone: string
  notes: string
}

export interface Doc {
  id: number
  kind: 'cv' | 'cover_letter'
  title: string
  filename: string
  mime: string
  content: string
  original: boolean
  vacancy_id: number | null
  created_at: string
  has_file: boolean
  /** Що перевірити в адаптованому CV: технології не з тієї роботи, зниклий Shopify. */
  checks?: string[]
}

export interface Followup {
  subject: string
  message: string
  /** Нотатка до запиту на контакт у LinkedIn, до 300 символів */
  short: string
  model: string
  updated_at: string
}

export interface VacancyDetail extends Vacancy {
  contacts: Contact[]
  followup: Followup | null
  history: { from: string; to: string; at: string }[]
  documents: Doc[]
}

export interface TailorJob {
  id: number
  kind: 'tailor' | 'company'
  company_key: string
  vacancy_id: number
  status: 'queued' | 'running' | 'done' | 'error'
  error: string
  model: string
  cv_id: number | null
  letter_id: number | null
  created_at: string
  started_at: string
  finished_at: string
  dismissed: boolean
  title: string
  company: string
}

export interface CompanyVerdict {
  summary: string
  pros?: string[]
  cons?: string[]
  red_flags?: string[]
  confidence?: 'low' | 'medium' | 'high'
}

export interface Company {
  key: string
  name: string
  url: string
  info: { size?: string; offices?: string; site?: string; reviews_total?: number }
  fetched_at: string
  score: number | null
  verdict: CompanyVerdict | Record<string, never>
  model: string
  rated_at: string
}

export interface Filters {
  specializations: string[]
  levels: string[]
  technologies: string[]
  work_format: 'any' | 'office' | 'remote'
  office_locations: string[]
  remote_countries: string[]
  exclude_keywords: string[]
}

export interface Meta {
  specializations: { value: string; label: string }[]
  technologies: string[]
  office_locations: string[]
  remote_countries: string[]
  ai_enabled: boolean
  ai_provider?: string
  ai_model?: string
  ai_fallbacks?: string[]
  company_model?: string
  company_ai?: boolean // чи є провайдер для оцінки компаній
  cv_extract_model?: string // модель для розбору CV у форму
  tailor_batch?: number
  company_batch?: number
  parse_interval: string
}

export interface Stats {
  today: { applications: number; applications_goal: number; followups: number; followups_goal: number }
  by_status: Partial<Record<Status, number>>
  new_matching: number
  total_found: number
  last_parser_at: string
}

export interface Task {
  id: number
  title: string
  due_date: string
  done: boolean
  vacancy_id: number | null
  company?: string
}

export interface ParserSourceInfo {
  key: string; label: string; region: string; about: string; enabled: boolean; vacancies: number
  last: { at: string; found: number; inserted: number; error: string } | null
}

export interface ParserRun {
  id: number
  started_at: string
  finished_at: string
  trigger: string
  ok: boolean
  found: number
  inserted: number
  log: string
}

export type VacancyPatch = Partial<Pick<Vacancy,
  'url' | 'title' | 'company' | 'status' | 'starred' | 'notes' | 'salary' | 'level' | 'remote' | 'office' | 'cities' | 'description'>> & {
  resume_id?: number
  cover_letter_id?: number
  clear_resume?: boolean
  clear_cover_letter?: boolean
}

async function request<T>(method: string, url: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, headers: {} }
  if (body instanceof FormData) {
    init.body = body
  } else if (body !== undefined) {
    init.body = JSON.stringify(body)
    ;(init.headers as Record<string, string>)['Content-Type'] = 'application/json'
  }
  const res = await fetch(url, init)
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error((data as { error?: string }).error || `HTTP ${res.status}`)
  return data as T
}

export const api = {
  feed: (tab: 'new' | 'not_interested' | 'saved') =>
    request<Vacancy[]>('GET', `/api/vacancies?view=feed&tab=${tab}&full=1`),
  allVacancies: () => request<Vacancy[]>('GET', '/api/vacancies?view=all'),
  board: (q = '') => request<Vacancy[]>('GET', `/api/vacancies?view=board&q=${encodeURIComponent(q)}`),
  vacancy: (id: number) => request<VacancyDetail>('GET', `/api/vacancies/${id}`),
  createVacancy: (v: VacancyPatch & { title: string }) => request<Vacancy>('POST', '/api/vacancies', v),
  // Зміна стадії — рішення щодо вакансії: її керована вкладка на сайті-джерелі закривається.
  patchVacancy: (id: number, p: VacancyPatch) => request<Vacancy>('PATCH', `/api/vacancies/${id}`, p)
    .then((v) => { if (p.status) vacancyDecided(id); return v }),
  deleteVacancy: (id: number) => request<void>('DELETE', `/api/vacancies/${id}`),
  tailor: (id: number) => request<TailorJob>('POST', `/api/vacancies/${id}/tailor`),
  tailorJobs: () => request<TailorJob[]>('GET', '/api/tailor/jobs'),
  tailorBatch: (ids: number[]) =>
    request<{ queued: number; requests: number; batch_size: number }>('POST', '/api/tailor/batch', { vacancy_ids: ids }),
  rateNewCompanies: () => request<{ queued: number; batch_size: number }>('POST', '/api/companies/rate-new'),
  vacancyCompany: (id: number) =>
    request<{ key: string; supported: boolean; company: Company | null }>('GET', `/api/vacancies/${id}/company`),
  rateCompany: (vacancyId: number) => request<TailorJob>('POST', `/api/vacancies/${vacancyId}/company/rate`),
  retryTailorJob: (id: number) => request<TailorJob>('POST', `/api/tailor/jobs/${id}/retry`),
  deleteTailorJob: (id: number) => request<void>('DELETE', `/api/tailor/jobs/${id}`),
  dismissFinishedJobs: () => request<{ dismissed: number }>('POST', '/api/tailor/jobs/dismiss'),
  dismissTailorJob: (id: number) => request<void>('POST', `/api/tailor/jobs/${id}/dismiss`),
  tailorHistory: () => request<TailorJob[]>('GET', '/api/tailor/history'),

  findRecruiters: (vacancyId: number) => request<{ found: number; added: number; searched: boolean; search_key: boolean; error: string }>('POST', `/api/vacancies/${vacancyId}/recruiters/find`),
  followupBatch: (ids: number[]) => request<{
    items: { id: number; company: string; title: string; added: number; contacts: number; draft: '' | 'written' | 'kept' | 'skipped' | 'error'; error: string; not_found: boolean }[]
    model: string; search: boolean
  }>('POST', '/api/followup/batch', { ids, find: true, write: true }),
  writeFollowup: (vacancyId: number) => request<Followup>('POST', `/api/vacancies/${vacancyId}/followup`),
  saveFollowup: (vacancyId: number, f: Followup) => request<Followup>('PUT', `/api/vacancies/${vacancyId}/followup`, f),
  addContact: (vacancyId: number, c: Partial<Contact>) => request<Contact>('POST', `/api/vacancies/${vacancyId}/contacts`, c),
  updateContact: (c: Contact) => request<Contact>('PUT', `/api/contacts/${c.id}`, c),
  deleteContact: (id: number) => request<void>('DELETE', `/api/contacts/${id}`),

  documents: (kind?: 'cv' | 'cover_letter', scope?: 'general') => {
    const p = new URLSearchParams()
    if (kind) p.set('kind', kind)
    if (scope) p.set('scope', scope)
    return request<Doc[]>('GET', `/api/documents?${p}`)
  },
  uploadDocument: (form: FormData) => request<Doc>('POST', '/api/documents', form),
  updateDocument: (id: number, p: Partial<Pick<Doc, 'title' | 'content' | 'original'>>) =>
    request<Doc>('PATCH', `/api/documents/${id}`, p),
  deleteDocument: (id: number) => request<void>('DELETE', `/api/documents/${id}`),

  tasks: () => request<Task[]>('GET', '/api/tasks'),
  addTask: (t: Partial<Task>) => request<Task>('POST', '/api/tasks', t),
  updateTask: (id: number, p: Partial<Task>) => request<void>('PATCH', `/api/tasks/${id}`, p),
  deleteTask: (id: number) => request<void>('DELETE', `/api/tasks/${id}`),

  stats: () => request<Stats>('GET', '/api/stats'),
  meta: () => request<Meta>('GET', '/api/meta'),
  filters: () => request<Filters>('GET', '/api/settings/filters'),
  saveFilters: (f: Filters) => request<Filters>('PUT', '/api/settings/filters', f),
  previewFilters: (f: Filters) => request<{ count: number }>('POST', '/api/filters/preview', f),
  goals: () => request<{ daily_applications: number; daily_followups: number }>('GET', '/api/settings/goals'),
  saveGoals: (g: { daily_applications: number; daily_followups: number }) => request('PUT', '/api/settings/goals', g),

  parserRuns: () => request<{ running: boolean; interval: string; next_at: string; runs: ParserRun[] }>('GET', '/api/parsers/runs'),
  runParsers: (sources?: string[]) => request<{ started: boolean }>('POST', '/api/parsers/run', sources ? { sources } : undefined),
  parserSources: () => request<ParserSourceInfo[]>('GET', '/api/parsers/sources'),
  setParserSource: (key: string, enabled: boolean) => request<void>('PUT', `/api/parsers/sources/${key}`, { enabled }),
}

// ---------- Налаштування агента: ключі, моделі, промпти ----------

export interface KeyView { set: boolean; hint: string }
/** Свій OpenAI-сумісний провайдер (OpenRouter, Groq, Ollama…). */
export interface CustomProviderView {
  id: string; name: string; base_url: string; key: KeyView
  models: string[]; company_models: string[]
}
/** key: не передано — лишити як є, '' — видалити. */
export interface CustomProviderPatch {
  id?: string; name: string; base_url: string; key?: string
  models: string[]; company_models: string[]
}
/** Провайдер у списку пріоритету задачі: on — увімкнений для неї, ready — є ключ і моделі. */
export interface ProviderOrderItem { id: string; name: string; on: boolean; ready: boolean; models: string[] }
export type ChainItem = { id: string; on: boolean }
export interface AISettingsView {
  cv_order: ProviderOrderItem[]
  company_order: ProviderOrderItem[]
  gemini_key: KeyView
  anthropic_key: KeyView
  search_key: KeyView
  serper_key: KeyView
  search_provider: '' | 'serper' | 'brave'
  gemini_model: string
  gemini_fallbacks: string[]
  company_model: string
  company_fallbacks: string[]
  anthropic_model: string
  custom: CustomProviderView[]
  defaults: { gemini_model: string; gemini_fallbacks: string[]; company_model: string; company_fallbacks: string[]; anthropic_model: string }
  active_provider: string
  chain: string[]
  company_chain: string[]
}
export type AISettingsPatch = Partial<{
  cv_order: ChainItem[]; company_order: ChainItem[]; gemini_key: string; anthropic_key: string; search_key: string; serper_key: string; gemini_model: string; gemini_fallbacks: string[]
  company_model: string; company_fallbacks: string[]; anthropic_model: string
  custom: CustomProviderPatch[]
}>
export interface PromptInfo {
  key: string; file: string; title: string; help: string
  vars: Record<string, string>; content: string; default: string; custom: boolean
}

export const settingsApi = {
  ai: () => request<AISettingsView>('GET', '/api/settings/ai'),
  saveAI: (p: AISettingsPatch) => request<AISettingsView>('PUT', '/api/settings/ai', p),
  checkAI: (provider: string) => request<{ ok: boolean; error?: string }>('POST', '/api/settings/ai/check', { provider }),
  prompts: () => request<PromptInfo[]>('GET', '/api/prompts'),
  savePrompt: (key: string, content: string) => request<PromptInfo>('PUT', `/api/prompts/${key}`, { content }),
  resetPrompt: (key: string) => request<PromptInfo>('DELETE', `/api/prompts/${key}`),
}

export const cvApi = {
  profile: () => request<{ profile: unknown | null }>('GET', '/api/cv/profile'),
  save: (profile: unknown, content: string) => request<{ ok: boolean; document_id: number }>('PUT', '/api/cv/profile', { profile, content }),
  extract: () => request<{ profile: unknown; model: string }>('POST', '/api/cv/profile/extract'),
}

// ---------- Довідники для UI ----------

export const BOARD_COLUMNS: { status: Status; label: string; icon: string; empty?: string }[] = [
  { status: 'shortlist', label: 'Буду подаватися', icon: '➤', empty: 'Збираєшся податися?\nПозначай у стрічці «Буду подаватися»' },
  { status: 'applied', label: 'Відгуки', icon: '📋' },
  { status: 'followup', label: 'Фолоу-апи', icon: '📞' },
  { status: 'test', label: 'Тестові', icon: '📝', empty: 'Тестове надіслано?\nВітаємо, тягни сюди!' },
  { status: 'interview', label: 'Співбесіди', icon: '🎙', empty: 'Покликали на співбесіду?\nТи знаєш, що робити!' },
  { status: 'rejected', label: 'Відмови', icon: '✕', empty: 'Відмов поки немає' },
  { status: 'offer', label: 'Офери', icon: '💼', empty: 'Тут будуть твої офери' },
  { status: 'archive', label: 'Архів', icon: '🗄', empty: 'Порожньо' },
]

export const STATUS_LABEL: Record<Status, string> = {
  new: 'Нова',
  not_interested: 'Нецікаво',
  shortlist: 'Буду подаватися',
  applied: 'Відгук',
  followup: 'Фолоу-ап',
  test: 'Тестове',
  interview: 'Співбесіда',
  rejected: 'Відмова',
  offer: 'Офер',
  archive: 'Архів',
}

export const LEVEL_LABEL: Record<string, string> = {
  trainee: 'Trainee', junior: 'Junior', middle: 'Middle', senior: 'Senior', lead: 'Lead',
}

export const SOURCE_LABEL: Record<string, string> = {
  djinni: 'Djinni', dou: 'DOU', manual: 'Вручну', careers: 'Сайт компанії', nofluffjobs: 'No Fluff Jobs',
  justjoin: 'Just Join IT', arbeitnow: 'Arbeitnow', himalayas: 'Himalayas',
}
