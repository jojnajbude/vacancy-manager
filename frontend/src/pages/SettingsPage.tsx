import { useEffect, useState } from 'react'
import { settingsApi, type AISettingsView, type KeyView, type PromptInfo } from '../api'
import { useStore } from '../store'
import { ICheck, IChevronDown, IChevronRight, IKey, ITrash } from '../icons'

/** «Налаштування»: ключі API, моделі й усі промпти агента. */
export default function SettingsPage() {
  return (
    <div className="page settings" style={{ maxWidth: 1100 }}>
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
  const list = (v: string) => v.split(',').map((x) => x.trim()).filter(Boolean)

  return (
    <section className="panel" style={{ marginBottom: 20 }}>
      <h2>Ключі API і моделі</h2>
      <p className="muted small">
        Зберігаються в локальній базі (data/vacancies.db), а не в .env. Ключ ніколи не показується повністю — лише останні символи.
        Зміни діють одразу, без перезапуску.
      </p>
      <div className="ai-status small">
        {s.active_provider
          ? <>Агент увімкнений. CV пише: <b>{s.chain.join(' → ')}</b>. Компанії оцінює: <b>{s.company_chain.join(' → ')}</b>.</>
          : <span className="warn">Агент вимкнений: додай ключ Gemini або Claude.</span>}
      </div>

      <div className="grid2">
        <KeyField label="Gemini API key" provider="gemini" view={s.gemini_key}
          link="https://aistudio.google.com/apikey" onSave={(k, m) => save({ gemini_key: k }, m)} />
        <KeyField label="Claude API key (запасний)" provider="anthropic" view={s.anthropic_key}
          link="https://console.anthropic.com/settings/keys" onSave={(k, m) => save({ anthropic_key: k }, m)} />
      </div>

      <div className="field" style={{ marginTop: 6 }}>
        <label className="label">Хто пише першим</label>
        <select className="select" style={{ maxWidth: 320 }} value={s.provider}
          onChange={(e) => save({ provider: e.target.value }, 'Порядок моделей змінено')}>
          <option value="">Автоматично (Gemini, якщо є ключ)</option>
          <option value="gemini">Gemini, запасний Claude</option>
          <option value="anthropic">Claude, запасний Gemini</option>
        </select>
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
        gemini_model: models.gemini_model, gemini_fallbacks: list(models.gemini_fallbacks),
        company_model: models.company_model, company_fallbacks: list(models.company_fallbacks),
        anthropic_model: models.anthropic_model,
      }, 'Моделі збережено')}>Зберегти моделі</button>
    </section>
  )
}

function KeyField({ label, provider, view, link, onSave }: {
  label: string; provider: 'gemini' | 'anthropic'; view: KeyView; link: string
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
      <label className="label">{label} · <a href={link} target="_blank" rel="noreferrer">отримати ключ</a></label>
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
          <button className="btn sm ghost" disabled={checking} title="Запит списку моделей — ліміт генерацій не витрачає" onClick={check}>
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
