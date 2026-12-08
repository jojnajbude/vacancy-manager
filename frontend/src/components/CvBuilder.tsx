import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { cvApi, type Doc } from '../api'
import { useStore } from '../store'
import { ITrash } from '../icons'
import {
  LANG_LEVELS, emptyCert, emptyEdu, emptyJob, emptyProfile, emptyProject, normalizeProfile, profileToMarkdown,
  type CvProfile,
} from '../cv/profile'

// Форма-конструктор оригінального CV. З неї генерується текст, з яким працює агент.
export default function CvBuilder({ original, onSaved }: { original?: Doc; onSaved: () => void }) {
  const { toast, meta } = useStore()
  const [p, setP] = useState<CvProfile | null>(null)
  const [saved, setSaved] = useState('')
  const [fresh, setFresh] = useState(false) // профілю ще немає в базі
  const [busy, setBusy] = useState(false)
  const [preview, setPreview] = useState(false)

  useEffect(() => {
    cvApi.profile().then(({ profile }) => {
      const prof = profile ? normalizeProfile(profile) : emptyProfile()
      setP(prof)
      setFresh(!profile)
      setSaved(profile ? JSON.stringify(prof) : '')
    }).catch((e) => toast((e as Error).message, true))
  }, [])

  const md = useMemo(() => (p ? profileToMarkdown(p) : ''), [p])
  if (!p) return <p className="small dim">Завантаження форми…</p>
  const dirty = JSON.stringify(p) !== saved

  const set = (patch: Partial<CvProfile>) => setP({ ...p, ...patch })
  // Оновити елемент списку за індексом.
  const upd = <K extends keyof CvProfile>(key: K, i: number, patch: object) =>
    set({ [key]: (p[key] as any[]).map((x, j) => (j === i ? { ...x, ...patch } : x)) } as Partial<CvProfile>)
  const del = <K extends keyof CvProfile>(key: K, i: number) =>
    set({ [key]: (p[key] as any[]).filter((_, j) => j !== i) } as Partial<CvProfile>)
  const add = <K extends keyof CvProfile>(key: K, item: object) => set({ [key]: [...(p[key] as any[]), item] } as Partial<CvProfile>)
  const move = <K extends keyof CvProfile>(key: K, i: number, d: -1 | 1) => {
    const list = [...(p[key] as any[])]
    const j = i + d
    if (j < 0 || j >= list.length) return
    ;[list[i], list[j]] = [list[j], list[i]]
    set({ [key]: list } as Partial<CvProfile>)
  }

  const save = async () => {
    if (!p.name.trim()) return toast('Вкажи імʼя', true)
    setBusy(true)
    try {
      await cvApi.save(p, md)
      setSaved(JSON.stringify(p))
      setFresh(false)
      toast('CV збережено: агент працюватиме з новим текстом')
      onSaved()
    } catch (e) {
      toast((e as Error).message, true)
    } finally {
      setBusy(false)
    }
  }

  const extract = async () => {
    if (!original?.content.trim()) return toast('Спершу завантаж CV з текстом', true)
    if (!fresh && !window.confirm('Замінити поля форми тим, що модель витягне з тексту завантаженого CV? Збережеться лише після «Зберегти».')) return
    setBusy(true)
    try {
      const r = await cvApi.extract()
      setP(normalizeProfile(r.profile))
      toast(`Форму заповнено (${r.model}). Перевір і збережи`)
    } catch (e) {
      toast((e as Error).message, true)
    } finally {
      setBusy(false)
    }
  }

  const field = (label: string, value: string, onChange: (v: string) => void, ph = '', wide = false) => (
    <label className={`cvb-f ${wide ? 'wide' : ''}`}>
      <span className="label">{label}</span>
      <input className="input" value={value} placeholder={ph} onChange={(e) => onChange(e.target.value)} />
    </label>
  )
  const itemBar = (key: keyof CvProfile, i: number, len: number) => (
    <div className="cvb-bar">
      <button className="btn ghost sm icon" title="Вище" disabled={i === 0} onClick={() => move(key, i, -1)}>↑</button>
      <button className="btn ghost sm icon" title="Нижче" disabled={i === len - 1} onClick={() => move(key, i, 1)}>↓</button>
      <button className="btn ghost sm icon" title="Видалити" onClick={() => del(key, i)}><ITrash size={13} /></button>
    </div>
  )
  const bullets = (list: string[], onChange: (b: string[]) => void) => (
    <label className="cvb-f wide">
      <span className="label">Досягнення й обовʼязки (кожне з нового рядка)</span>
      <textarea className="textarea" style={{ minHeight: 80 }} value={list.join('\n')}
        onChange={(e) => onChange(e.target.value.split('\n'))} />
    </label>
  )

  return (
    <div className="cvb">
      {fresh && (
        <div className="cvb-hint">
          Форма ще порожня. Заповни її вручну або {meta?.ai_enabled
            ? <>натисни «Заповнити з тексту CV»: один запит до {meta.company_model || 'Flash Lite'}.</>
            : <>додай ключ у «Налаштуваннях», щоб заповнити її з тексту CV.</>}
        </div>
      )}

      <Section title="Контакти">
        <div className="cvb-grid">
          {field('Імʼя', p.name, (v) => set({ name: v }), 'Full Name')}
          {field('Посада в заголовку', p.title, (v) => set({ title: v }), 'Senior Full Stack Developer')}
          {field('Місто, країна', p.location, (v) => set({ location: v }), 'Kyiv, Ukraine')}
          {field('Телефон', p.phone, (v) => set({ phone: v }), '+380…')}
          {field('Email', p.email, (v) => set({ email: v }), 'name@example.com', true)}
        </div>
        <span className="label" style={{ marginTop: 10 }}>Посилання</span>
        {p.links.map((l, i) => (
          <div className="cvb-row" key={i}>
            <input className="input" style={{ width: 130 }} value={l.label} placeholder="GitHub" onChange={(e) => upd('links', i, { label: e.target.value })} />
            <input className="input grow" value={l.url} placeholder="https://…" onChange={(e) => upd('links', i, { url: e.target.value })} />
            <button className="btn ghost sm icon" title="Видалити" onClick={() => del('links', i)}><ITrash size={13} /></button>
          </div>
        ))}
        <button className="btn sm ghost" onClick={() => add('links', { label: '', url: '' })}>+ Посилання</button>
      </Section>

      <Section title="Summary">
        <textarea className="textarea" style={{ minHeight: 110 }} value={p.summary} onChange={(e) => set({ summary: e.target.value })} />
      </Section>

      <Section title={`Досвід (${p.experience.length})`}>
        {p.experience.map((j, i) => (
          <div className="cvb-item" key={i}>
            {itemBar('experience', i, p.experience.length)}
            <div className="cvb-grid">
              {field('Посада', j.title, (v) => upd('experience', i, { title: v }))}
              {field('Компанія', j.company, (v) => upd('experience', i, { company: v }))}
              {field('Локація', j.location, (v) => upd('experience', i, { location: v }), 'Kyiv, Ukraine / Remote')}
              <div className="cvb-f cvb-dates">
                {field('Початок', j.start, (v) => upd('experience', i, { start: v }), 'MM/YYYY')}
                {field('Кінець', j.end, (v) => upd('experience', i, { end: v }), 'Present')}
              </div>
              {field('Технології', j.tech, (v) => upd('experience', i, { tech: v }), 'React, Node.js, …', true)}
              {bullets(j.bullets, (b) => upd('experience', i, { bullets: b }))}
            </div>
          </div>
        ))}
        <button className="btn sm ghost" onClick={() => add('experience', emptyJob())}>+ Місце роботи</button>
      </Section>

      <Section title={`Проєкти (${p.projects.length})`} closed={!p.projects.length}>
        {p.projects.map((x, i) => (
          <div className="cvb-item" key={i}>
            {itemBar('projects', i, p.projects.length)}
            <div className="cvb-grid">
              {field('Назва', x.name, (v) => upd('projects', i, { name: v }))}
              {field('Роль', x.role, (v) => upd('projects', i, { role: v }))}
              {field('Посилання', x.url, (v) => upd('projects', i, { url: v }), 'https://…')}
              <div className="cvb-f cvb-dates">
                {field('Початок', x.start, (v) => upd('projects', i, { start: v }))}
                {field('Кінець', x.end, (v) => upd('projects', i, { end: v }))}
              </div>
              {field('Технології', x.tech, (v) => upd('projects', i, { tech: v }), '', true)}
              {bullets(x.bullets, (b) => upd('projects', i, { bullets: b }))}
            </div>
          </div>
        ))}
        <button className="btn sm ghost" onClick={() => add('projects', emptyProject())}>+ Проєкт</button>
      </Section>

      <Section title="Навички">
        {p.skills.map((k, i) => (
          <div className="cvb-row" key={i}>
            <input className="input" style={{ width: 150 }} value={k.group} placeholder="Група" onChange={(e) => upd('skills', i, { group: e.target.value })} />
            <input className="input grow" value={k.items} placeholder="через кому" onChange={(e) => upd('skills', i, { items: e.target.value })} />
            {itemBar('skills', i, p.skills.length)}
          </div>
        ))}
        <button className="btn sm ghost" onClick={() => add('skills', { group: '', items: '' })}>+ Група навичок</button>
      </Section>

      <Section title="Мови">
        {p.languages.map((l, i) => (
          <div className="cvb-row" key={i}>
            <input className="input grow" value={l.language} placeholder="Мова англійською (English)" onChange={(e) => upd('languages', i, { language: e.target.value })} />
            <input className="input" style={{ width: 150 }} list="cvb-levels" value={l.level} placeholder="Рівень"
              onChange={(e) => upd('languages', i, { level: e.target.value })} />
            <button className="btn ghost sm icon" title="Видалити" onClick={() => del('languages', i)}><ITrash size={13} /></button>
          </div>
        ))}
        <datalist id="cvb-levels">{LANG_LEVELS.map((x) => <option key={x} value={x} />)}</datalist>
        <button className="btn sm ghost" onClick={() => add('languages', { language: '', level: 'B2' })}>+ Мова</button>
        <p className="small dim" style={{ margin: '6px 0 0' }}>Агент копіює мови й рівні точно так, як тут.</p>
      </Section>

      <Section title="Освіта">
        {p.education.map((e, i) => (
          <div className="cvb-item" key={i}>
            {itemBar('education', i, p.education.length)}
            <div className="cvb-grid">
              {field('Ступінь / спеціальність', e.degree, (v) => upd('education', i, { degree: v }))}
              {field('Заклад', e.institution, (v) => upd('education', i, { institution: v }))}
              {field('Локація', e.location, (v) => upd('education', i, { location: v }))}
              <div className="cvb-f cvb-dates">
                {field('Початок', e.start, (v) => upd('education', i, { start: v }), 'YYYY')}
                {field('Кінець', e.end, (v) => upd('education', i, { end: v }), 'YYYY')}
              </div>
            </div>
          </div>
        ))}
        <button className="btn sm ghost" onClick={() => add('education', emptyEdu())}>+ Освіта</button>
      </Section>

      <Section title={`Сертифікати (${p.certifications.length})`} closed={!p.certifications.length}>
        {p.certifications.map((c, i) => (
          <div className="cvb-row" key={i}>
            <input className="input grow" value={c.name} placeholder="Назва" onChange={(e) => upd('certifications', i, { name: e.target.value })} />
            <input className="input" style={{ width: 120 }} value={c.issuer} placeholder="Видав" onChange={(e) => upd('certifications', i, { issuer: e.target.value })} />
            <input className="input" style={{ width: 70 }} value={c.year} placeholder="Рік" onChange={(e) => upd('certifications', i, { year: e.target.value })} />
            <input className="input" style={{ width: 150 }} value={c.url} placeholder="https://…" onChange={(e) => upd('certifications', i, { url: e.target.value })} />
            <button className="btn ghost sm icon" title="Видалити" onClick={() => del('certifications', i)}><ITrash size={13} /></button>
          </div>
        ))}
        <button className="btn sm ghost" onClick={() => add('certifications', emptyCert())}>+ Сертифікат</button>
      </Section>

      <div className="cvb-foot">
        <button className="btn sm ghost" onClick={() => setPreview(!preview)}>{preview ? 'Сховати текст' : 'Текст для агента'}</button>
        {meta?.ai_enabled && original?.content && (
          <button className="btn sm ghost" disabled={busy} title="Один запит до моделі оцінки компаній; нічого не зберігає" onClick={extract}>Заповнити з тексту CV</button>
        )}
        <span className="grow small dim">{dirty ? 'Є незбережені зміни' : fresh ? '' : 'Збережено'}</span>
        <button className="btn sm primary" disabled={busy || !dirty} onClick={save}>Зберегти CV</button>
      </div>
      {preview && <textarea className="textarea mono" readOnly style={{ minHeight: 320, marginTop: 8 }} value={md} />}
    </div>
  )
}

function Section({ title, closed, children }: { title: string; closed?: boolean; children: ReactNode }) {
  return (
    <details className="cvb-sec" open={!closed}>
      <summary>{title}</summary>
      <div className="cvb-body">{children}</div>
    </details>
  )
}
