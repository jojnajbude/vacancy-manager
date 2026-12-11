import { useEffect, useState, type ChangeEvent } from 'react'
import { settingsApi, type AISettingsView, type CustomProviderPatch, type CustomProviderView, type KeyView, type ChainItem, type PromptInfo, type ProviderOrderItem } from '../api'
import { useStore } from '../store'
import { ICheck, IChevronDown, IChevronRight, IKey, IPlus, ITrash } from '../icons'

/** «Налаштування»: ключі API, моделі й усі промпти агента. */
export default function SettingsPage() {
  return (
    <div className="page settings">
      <AISection />
      <PromptsSection />
    </div>
  )
}

// ---------- Ключі й моделі ----------

function AISection() {
  const { toast, reloadMeta } = useStore()
  const [s, setS] = useState<AISettingsView | null>(null)
  const [models, setModels] = useState({ gemini_model: '', gemini_fallbacks: '', company_model: '', company_fallbacks: '', anthropic_model: '' })

  const take = (v: AISettingsView) => {
    setS(v)
    setModels({
      gemini_model: v.gemini_model, gemini_fallbacks: v.gemini_fallbacks.join(', '),
      company_model: v.company_model, company_fallbacks: v.company_fallbacks.join(', '),
      anthropic_model: v.anthropic_model,
    })
  }
  useEffect(() => { settingsApi.ai().then(take).catch((e) => toast(e.message, true)) }, [toast])

  // Після зміни ключа оновлюємо й meta (чи увімкнений агент) — перезавантаження сторінки не потрібне.
  const save = async (patch: Parameters<typeof settingsApi.saveAI>[0], msg: string) => {
    try {
      take(await settingsApi.saveAI(patch))
      toast(msg)
      reloadMeta()
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  if (!s) return <section className="panel">Завантаження…</section>

  return (
    <section className="panel" style={{ marginBottom: 20 }}>
      <h2>Ключі API і моделі</h2>
      <p className="muted small">
        Зберігаються в локальній базі (data/vacancies.db), а не в .env. Ключ ніколи не показується повністю — лише останні символи.
        Зміни діють одразу, без перезапуску.
      </p>
      <div className="ai-status small">
        {s.chain.length
          ? <>CV пише: <b>{s.chain.join(' → ')}</b>.</>
          : <span className="warn">Агент CV вимкнений: додай ключ і ввімкни провайдера для CV.</span>}{' '}
        {s.company_chain.length
          ? <>Компанії оцінює: <b>{s.company_chain.join(' → ')}</b>.</>
          : <span className="warn">Оцінка компаній вимкнена.</span>}
      </div>

      <div className="grid2">
        <KeyField label="Gemini API key" provider="gemini" view={s.gemini_key}
          link="https://aistudio.google.com/apikey" onSave={(k, m) => save({ gemini_key: k }, m)} />
        <KeyField label="Claude API key (запасний)" provider="anthropic" view={s.anthropic_key}
          link="https://console.anthropic.com/settings/keys" onSave={(k, m) => save({ anthropic_key: k }, m)} />
        <KeyField label="Serper API key (пошук рекрутерів)" provider="serper" view={s.serper_key}
          link="https://serper.dev/api-keys" onSave={(k, m) => save({ serper_key: k }, m)} />
        <KeyField label="Brave Search API key (запасний)" provider="brave" view={s.search_key}
          link="https://api-dashboard.search.brave.com/app/keys" onSave={(k, m) => save({ search_key: k }, m)} />
      </div>
      <p className="muted small" style={{ marginTop: -4 }}>
        Ключ пошуку потрібен лише для кнопки «Знайти рекрутерів»: вона шукає профілі LinkedIn рекрутерів компанії. Якщо задано
        обидва ключі, працює Serper (результати Google, 2500 безкоштовних запитів після реєстрації); без ключів беруться тільки
        контакти з опису вакансії. Один пошук — один запит.
        {' '}{s.search_provider ? <>Зараз шукає: <b>{s.search_provider === 'serper' ? 'Serper' : 'Brave'}</b>.</> : 'Пошук на LinkedIn вимкнений.'}
      </p>

      <div className="grid2">
        <ProviderOrder title="CV і персональні дані" items={s.cv_order}
          why="Сюди йде твоє CV: ім'я, контакти, досвід. Вмикай лише провайдерів, яким довіряєш ці дані."
          onChange={(cv_order) => save({ cv_order }, 'Провайдерів для CV змінено')} />
        <ProviderOrder title="Оцінка компаній" items={s.company_order}
          why="Лише публічні дані: назва компанії й відгуки з DOU. Тут можна безкоштовні моделі будь-кого."
          onChange={(company_order) => save({ company_order }, 'Провайдерів для оцінки змінено')} />
      </div>

      <div className="grid2">
        <div className="field"><label className="label">Модель для CV (Gemini)</label>
          <input className="input" placeholder={s.defaults.gemini_model} value={models.gemini_model}
            onChange={(e) => setModels({ ...models, gemini_model: e.target.value })} /></div>
        <div className="field"><label className="label">Запасні моделі для CV, через кому</label>
          <input className="input" placeholder={s.defaults.gemini_fallbacks.join(', ')} value={models.gemini_fallbacks}
            onChange={(e) => setModels({ ...models, gemini_fallbacks: e.target.value })} /></div>
        <div className="field"><label className="label">Модель для оцінки компаній</label>
          <input className="input" placeholder={s.defaults.company_model} value={models.company_model}
            onChange={(e) => setModels({ ...models, company_model: e.target.value })} /></div>
        <div className="field"><label className="label">Запасні для оцінки, через кому</label>
          <input className="input" placeholder={s.defaults.company_fallbacks.join(', ')} value={models.company_fallbacks}
            onChange={(e) => setModels({ ...models, company_fallbacks: e.target.value })} /></div>
        <div className="field"><label className="label">Модель Claude</label>
          <input className="input" placeholder={s.defaults.anthropic_model} value={models.anthropic_model}
            onChange={(e) => setModels({ ...models, anthropic_model: e.target.value })} /></div>
      </div>
      <p className="muted small" style={{ marginTop: -4 }}>Порожнє поле — стандартна модель (показана сірим).</p>
      <button className="btn sm" onClick={() => save({
        gemini_model: models.gemini_model, gemini_fallbacks: listOf(models.gemini_fallbacks),
        company_model: models.company_model, company_fallbacks: listOf(models.company_fallbacks),
        anthropic_model: models.anthropic_model,
      }, 'Моделі збережено')}>Зберегти моделі</button>

      <CustomProviders list={s.custom} save={save} />
    </section>
  )
}

// ---------- Пріоритет провайдерів ----------

/** Провайдери задачі за пріоритетом: перетягни рядок, щоб змінити порядок, галочка — чи можна йому цю задачу. */
function ProviderOrder({ title, why, items, onChange }: {
  title: string; why: string; items: ProviderOrderItem[]; onChange: (order: ChainItem[]) => void
}) {
  const [list, setList] = useState(items)
  const [dragId, setDragId] = useState<string | null>(null)
  useEffect(() => { setList(items) }, [items])

  // Під час перетягування рядки міняються місцями одразу, зберігаємо — коли відпустили.
  const over = (id: string) => {
    if (!dragId || dragId === id) return
    const from = list.findIndex((x) => x.id === dragId)
    const to = list.findIndex((x) => x.id === id)
    const next = [...list]
    next.splice(to, 0, next.splice(from, 1)[0])
    setList(next)
  }
  const pack = (xs: ProviderOrderItem[]) => xs.map(({ id, on }) => ({ id, on }))
  const end = () => {
    setDragId(null)
    if (list.map((x) => x.id).join() !== items.map((x) => x.id).join()) onChange(pack(list))
  }
  const toggle = (id: string) => onChange(pack(list.map((x) => (x.id === id ? { ...x, on: !x.on } : x))))

  return (
    <div className="field prio-field" style={{ marginTop: 6 }}>
      <label className="label">{title} · перетягни, щоб змінити порядок</label>
      <p className="muted small prio-why">{why}</p>
      <ol className="prio">
        {list.map((p, i) => (
          <li key={p.id} draggable className={`${dragId === p.id ? 'dragging' : ''} ${p.ready && p.on ? '' : 'off'}`}
            onDragStart={(e) => { e.dataTransfer.effectAllowed = 'move'; setDragId(p.id) }}
            onDragOver={(e) => { e.preventDefault(); over(p.id) }}
            onDrop={(e) => e.preventDefault()}
            onDragEnd={end}>
            <span className="grip" aria-hidden>⋮⋮</span>
            <span className="n">{i + 1}</span>
            <label className="prio-on" title={p.on ? 'Вимкнути для цієї задачі' : 'Ввімкнути для цієї задачі'}>
              <input type="checkbox" checked={p.on} onChange={() => toggle(p.id)} /><b>{p.name}</b>
            </label>
            <span className="muted small models">
              {!p.ready ? 'немає ключа або моделей' : p.on ? p.models.join(' → ') : 'вимкнено'}
            </span>
          </li>
        ))}
      </ol>
    </div>
  )
}

// ---------- Свої провайдери ----------

const listOf = (v: string) => v.split(',').map((x) => x.trim()).filter(Boolean)

/** Без key — ключ на сервері лишається як є. */
const toPatch = (p: CustomProviderView): CustomProviderPatch => ({
  id: p.id, name: p.name, base_url: p.base_url, models: p.models, company_models: p.company_models,
})

// Безкоштовні моделі OpenRouter, підібрані під задачі (див. README, «Свої провайдери»).
const OPENROUTER: CustomProviderPatch = {
  name: 'OpenRouter', base_url: 'https://openrouter.ai/api/v1',
  models: ['nvidia/nemotron-3-ultra-550b-a55b:free', 'google/gemma-4-31b-it:free', 'meta/muse-ember-1.1:free'],
  company_models: ['nvidia/nemotron-3.5-super-vl:free', 'google/gemma-4-26b-a4b-it:free', 'meta/muse-ember-1.1:free'],
}
const EMPTY: CustomProviderPatch = { name: '', base_url: '', models: [], company_models: [] }

function CustomProviders({ list, save }: {
  list: CustomProviderView[]
  save: (patch: { custom: CustomProviderPatch[] }, msg: string) => Promise<void>
}) {
  const [draft, setDraft] = useState<CustomProviderPatch | null>(null)
  const put = (i: number, p: CustomProviderPatch | null, msg: string) => {
    const next = list.map(toPatch)
    if (p) next.splice(i, 1, p)
    else next.splice(i, 1)
    return save({ custom: next }, msg)
  }

  return (
    <div style={{ marginTop: 24 }}>
      <h3>Свої провайдери</h3>
      <p className="muted small">
        Будь-який OpenAI-сумісний API (<code>…/chat/completions</code>): OpenRouter, Groq, Together, локальний Ollama чи LM Studio.
        Новий провайдер стає в обидва списки вище перед Claude: в оцінці компаній увімкнений, а для CV — вимкнений, поки сам не ввімкнеш.
      </p>
      {list.map((p, i) => (
        <CustomProviderCard key={p.id} p={toPatch(p)} keyView={p.key}
          onSave={(np, msg) => put(i, np, msg)} onDelete={() => put(i, null, 'Провайдера видалено')} />
      ))}
      {draft ? (
        <CustomProviderCard p={draft} onSave={async (np) => { await put(list.length, np, 'Провайдера додано'); setDraft(null) }}
          onDelete={() => setDraft(null)} />
      ) : (
        <div className="row">
          <button className="btn sm" onClick={() => setDraft(EMPTY)}><IPlus size={13} />Додати провайдера</button>
          {!list.some((p) => p.base_url.includes('openrouter.ai')) && (
            <button className="btn sm ghost" onClick={() => setDraft(OPENROUTER)}>OpenRouter з безкоштовними моделями</button>
          )}
        </div>
      )}
    </div>
  )
}

function CustomProviderCard({ p, keyView, onSave, onDelete }: {
  p: CustomProviderPatch; keyView?: KeyView
  onSave: (p: CustomProviderPatch, msg: string) => Promise<void>; onDelete: () => void
}) {
  const fromProps = () => ({ name: p.name, base_url: p.base_url, models: p.models.join(', '), company_models: p.company_models.join(', '), key: '' })
  const [f, setF] = useState(fromProps)
  useEffect(() => { setF(fromProps()) }, [p.name, p.base_url, p.models.join(), p.company_models.join()])
  const isNew = !p.id
  const patch = (): CustomProviderPatch => ({
    id: p.id, name: f.name, base_url: f.base_url, models: listOf(f.models), company_models: listOf(f.company_models),
    ...(isNew && f.key.trim() ? { key: f.key.trim() } : {}),
  })
  const set = (k: keyof typeof f) => (e: ChangeEvent<HTMLInputElement>) => setF({ ...f, [k]: e.target.value })

  return (
    <div className="custom-provider">
      <div className="grid2">
        <div className="field"><label className="label">Назва</label>
          <input className="input" placeholder="OpenRouter" value={f.name} onChange={set('name')} /></div>
        <div className="field"><label className="label">Адреса API (base URL)</label>
          <input className="input" placeholder="https://openrouter.ai/api/v1" value={f.base_url} onChange={set('base_url')} /></div>
        <div className="field"><label className="label">Моделі для CV, по черзі через кому</label>
          <input className="input" value={f.models} onChange={set('models')} /></div>
        <div className="field"><label className="label">Моделі для оцінки компаній</label>
          <input className="input" placeholder="порожньо — ті самі, що для CV" value={f.company_models} onChange={set('company_models')} /></div>
        {isNew && (
          <div className="field"><label className="label">API key (локальному серверу не потрібен)</label>
            <input className="input" type="password" autoComplete="off" placeholder="Встав ключ" value={f.key} onChange={set('key')} /></div>
        )}
      </div>
      {keyView?.set && f.base_url.trim() !== p.base_url && (
        <p className="small" style={{ color: 'var(--red)' }}>Адресу змінено: після збереження ключ треба ввести заново, старий на нову адресу не переноситься.</p>
      )}
      {keyView && p.id && (
        <KeyField label={`${p.name} API key`} provider={`custom:${p.id}`} view={keyView}
          link={p.base_url.includes('openrouter.ai') ? 'https://openrouter.ai/settings/keys' : undefined}
          onSave={(k, msg) => onSave({ ...p, key: k }, msg)} />
      )}
      <div className="row">
        <button className="btn sm dark" disabled={!f.name.trim() || !f.base_url.trim() || !listOf(f.models).length}
          onClick={() => onSave(patch(), 'Провайдера збережено')}>{isNew ? 'Додати' : 'Зберегти'}</button>
        <div className="grow" />
        <button className="btn sm ghost" onClick={() => {
          if (isNew || window.confirm(`Видалити провайдера ${p.name}?`)) onDelete()
        }}>{isNew ? 'Скасувати' : 'Видалити провайдера'}</button>
      </div>
    </div>
  )
}

function KeyField({ label, provider, view, link, onSave }: {
  label: string; provider: string; view: KeyView; link?: string
  onSave: (key: string, msg: string) => Promise<void>
}) {
  const { toast } = useStore()
  const [value, setValue] = useState('')
  const [editing, setEditing] = useState(!view.set)
  const [checking, setChecking] = useState(false)
  useEffect(() => { setEditing(!view.set) }, [view.set])

  const check = async () => {
    setChecking(true)
    try {
      const r = await settingsApi.checkAI(provider)
      toast(r.ok ? 'Ключ працює' : `Ключ не працює: ${r.error}`, !r.ok)
    } catch (e) {
      toast((e as Error).message, true)
    } finally {
      setChecking(false)
    }
  }

  return (
    <div className="field keyfield">
      <label className="label">{label}{link && <> · <a href={link} target="_blank" rel="noreferrer">отримати ключ</a></>}</label>
      {editing ? (
        <form className="row" onSubmit={async (e) => {
          e.preventDefault()
          if (!value.trim()) return
          await onSave(value.trim(), 'Ключ збережено')
          setValue('')
        }}>
          <input className="input" type="password" autoComplete="off" placeholder="Встав ключ" value={value}
            onChange={(e) => setValue(e.target.value)} />
          <button className="btn sm dark" disabled={!value.trim()}>Зберегти</button>
          {view.set && <button type="button" className="btn sm ghost" onClick={() => { setEditing(false); setValue('') }}>Скасувати</button>}
        </form>
      ) : (
        <div className="row">
          <span className="keyhint"><IKey size={14} />ключ задано <code>{view.hint}</code></span>
          <button className="btn sm ghost" onClick={() => setEditing(true)}>Змінити</button>
          <button className="btn sm ghost" disabled={checking} title={provider === 'brave' || provider === 'serper' ? 'Один пробний пошук — витрачає 1 запит з ліміту' : 'Запит списку моделей — ліміт генерацій не витрачає'} onClick={check}>
            {checking ? 'Перевіряю…' : <><ICheck size={13} />Перевірити</>}
          </button>
          <button className="btn sm ghost icon" title="Видалити ключ" onClick={() => {
            if (window.confirm(`Видалити ${label}?`)) onSave('', 'Ключ видалено')
          }}><ITrash size={14} /></button>
        </div>
      )}
    </div>
  )
}

// ---------- Промпти ----------

function PromptsSection() {
  const { toast } = useStore()
  const [list, setList] = useState<PromptInfo[]>([])
  const [open, setOpen] = useState<string | null>(null)
  useEffect(() => { settingsApi.prompts().then(setList).catch((e) => toast(e.message, true)) }, [toast])
  const replace = (p: PromptInfo) => setList((xs) => xs.map((x) => (x.key === p.key ? p : x)))

  return (
    <section className="panel">
      <h2>Промпти агента</h2>
      <p className="muted small">
        Усе, що програма надсилає моделі. Кожен промпт — текстовий файл у папці prompts/; зміни діють з наступного запиту.
        {' '}<code>{'{{змінні}}'}</code> програма заповнює сама. Вимога писати CV і листи лише англійською додається до запиту окремо, тож її не загубити.
      </p>
      <div className="prompts">
        {list.map((p) => (
          <PromptCard key={p.key} p={p} open={open === p.key} onToggle={() => setOpen(open === p.key ? null : p.key)} onChange={replace} />
        ))}
      </div>
    </section>
  )
}

function PromptCard({ p, open, onToggle, onChange }: {
  p: PromptInfo; open: boolean; onToggle: () => void; onChange: (p: PromptInfo) => void
}) {
  const { toast } = useStore()
  const [text, setText] = useState(p.content)
  const [busy, setBusy] = useState(false)
  useEffect(() => { setText(p.content) }, [p.content])
  const dirty = text !== p.content

  const save = async () => {
    setBusy(true)
    try {
      onChange(await settingsApi.savePrompt(p.key, text))
      toast('Промпт збережено')
    } catch (e) {
      toast((e as Error).message, true)
    } finally {
      setBusy(false)
    }
  }
  const reset = async () => {
    if (!window.confirm('Повернути стандартний текст? Твої зміни в цьому промпті пропадуть.')) return
    try {
      onChange(await settingsApi.resetPrompt(p.key))
      toast('Повернуто стандартний текст')
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  return (
    <div className={`prompt ${open ? 'open' : ''}`}>
      <button className="prompt-h" onClick={onToggle}>
        {open ? <IChevronDown size={15} /> : <IChevronRight size={15} />}
        <span className="t">{p.title}</span>
        {p.custom && <span className="pill">змінено</span>}
        {dirty && <span className="pill unsaved">не збережено</span>}
        <span className="file">prompts/{p.file}</span>
      </button>
      {open && (
        <div className="prompt-b">
          <p className="muted small">{p.help}</p>
          {Object.keys(p.vars).length > 0 && (
            <div className="vars small">
              {Object.entries(p.vars).map(([k, v]) => (
                <span key={k} className="var" title={v}><code>{`{{${k}}}`}</code> {v}</span>
              ))}
            </div>
          )}
          <textarea className="textarea mono" spellCheck={false} value={text} rows={Math.min(32, Math.max(8, text.split('\n').length + 1))}
            onChange={(e) => setText(e.target.value)} />
          <div className="row" style={{ marginTop: 10 }}>
            <button className="btn sm dark" disabled={!dirty || busy} onClick={save}>{busy ? 'Зберігаю…' : 'Зберегти'}</button>
            <button className="btn sm ghost" disabled={!dirty} onClick={() => setText(p.content)}>Скасувати зміни</button>
            <div className="grow" />
            <button className="btn sm ghost" disabled={!p.custom} onClick={reset}>Повернути стандартний</button>
          </div>
        </div>
      )}
    </div>
  )
}
