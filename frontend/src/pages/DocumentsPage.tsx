import { useEffect, useRef, useState } from 'react'
import { downloadCvPdf, previewCv } from '../cv/download'
import { api, type Doc } from '../api'
import { useStore } from '../store'
import { IExternal, IFile, ITrash, IUpload } from '../icons'
import { dateTime } from '../util'

export default function DocumentsPage() {
  const { toast, meta } = useStore()
  const [docs, setDocs] = useState<Doc[]>([])
  const [cvText, setCvText] = useState('')
  const [over, setOver] = useState(false)
  const [letter, setLetter] = useState<{ id?: number; title: string; content: string } | null>(null)
  const fileRef = useRef<HTMLInputElement>(null)
  const extraRef = useRef<HTMLInputElement>(null)

  const load = () => api.documents().then((d) => {
    setDocs(d)
    setCvText(d.find((x) => x.kind === 'cv' && x.original)?.content ?? '')
  })
  useEffect(() => { load().catch((e) => toast(e.message, true)) }, [])

  const original = docs.find((d) => d.kind === 'cv' && d.original)
  const otherCvs = docs.filter((d) => d.kind === 'cv' && !d.original && d.vacancy_id === null)
  const letters = docs.filter((d) => d.kind === 'cover_letter' && d.vacancy_id === null)
  const tailored = docs.filter((d) => d.vacancy_id !== null)

  const upload = async (file: File, asOriginal: boolean) => {
    const form = new FormData()
    form.set('kind', 'cv')
    form.set('file', file)
    form.set('original', String(asOriginal))
    try {
      const d = await api.uploadDocument(form)
      await load()
      toast(d.content ? 'CV завантажено, текст витягнуто' : 'CV завантажено. Текст не витягнувся — встав його вручну нижче', !d.content)
    } catch (e) {
      toast((e as Error).message, true)
    }
  }

  const saveLetter = async () => {
    if (!letter?.content.trim()) return
    if (letter.id) await api.updateDocument(letter.id, { title: letter.title, content: letter.content })
    else {
      const form = new FormData()
      form.set('kind', 'cover_letter')
      form.set('title', letter.title || 'Шаблон листа')
      form.set('content', letter.content)
      await api.uploadDocument(form)
    }
    setLetter(null)
    load()
  }

  const del = async (d: Doc) => {
    if (!window.confirm(`Видалити «${d.title}»?`)) return
    await api.deleteDocument(d.id)
    load()
  }

  return (
    <div className="page">
      <div className="grid2">
        <section className="panel">
          <h2>Оригінальне CV</h2>
          <p className="small muted" style={{ marginTop: 0 }}>Еталон: з нього агент робитиме резюме під кожну вакансію.</p>
          <input ref={fileRef} type="file" accept=".pdf,.docx,.txt,.md" hidden
            onChange={(e) => e.target.files?.[0] && upload(e.target.files[0], true)} />
          {original ? (
            <div className="doc">
              <IFile size={20} />
              <div className="grow">
                <div className="name">{original.title} <span className="badge">оригінал</span></div>
                <div className="small dim">{dateTime(original.created_at)}</div>
              </div>
              {original.has_file && <a className="btn sm" href={`/api/documents/${original.id}/file`} target="_blank" rel="noreferrer">Відкрити <IExternal size={13} /></a>}
              <button className="btn sm" onClick={() => fileRef.current?.click()}>Замінити</button>
            </div>
          ) : (
            <div className={`dropzone ${over ? 'over' : ''}`} onClick={() => fileRef.current?.click()}
              onDragOver={(e) => { e.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)}
              onDrop={(e) => { e.preventDefault(); setOver(false); e.dataTransfer.files[0] && upload(e.dataTransfer.files[0], true) }}>
              <IUpload size={26} /><div style={{ marginTop: 8 }}>Перетягни сюди CV (PDF, DOCX) або натисни, щоб обрати</div>
            </div>
          )}
          {original && (
            <>
              <label className="label" style={{ marginTop: 16 }}>Текст CV, з яким працює агент (можна правити)</label>
              <textarea className="textarea" style={{ minHeight: 320, fontSize: 13 }} value={cvText} onChange={(e) => setCvText(e.target.value)} />
              <div className="row" style={{ marginTop: 8 }}>
                <span className="small dim grow">{meta?.ai_enabled ? `Агент адаптації увімкнений: ${meta.ai_provider === 'gemini' ? 'Gemini' : 'Claude'} (${meta.ai_model})${meta.ai_fallbacks?.length ? `, запасні: ${meta.ai_fallbacks.join(', ')}` : ''}` : 'Агент вимкнений: потрібен GEMINI_API_KEY у .env'}</span>
                <button className="btn sm primary" disabled={cvText === original.content}
                  onClick={async () => { await api.updateDocument(original.id, { content: cvText }); toast('Збережено'); load() }}>Зберегти текст</button>
              </div>
            </>
          )}
        </section>

        <div>
          <section className="panel" style={{ marginBottom: 20 }}>
            <div className="row">
              <h2 className="grow">Шаблони супровідних листів</h2>
              <button className="btn sm" onClick={() => setLetter({ title: '', content: '' })}>+ Додати</button>
            </div>
            <p className="small muted" style={{ marginTop: 4 }}>Перший шаблон агент бере за основу стилю.</p>
            {letter && (
              <div style={{ margin: '10px 0' }}>
                <input className="input" placeholder="Назва (напр. «Загальний, укр»)" value={letter.title}
                  onChange={(e) => setLetter({ ...letter, title: e.target.value })} style={{ marginBottom: 8 }} />
                <textarea className="textarea" style={{ minHeight: 200 }} placeholder="Добрий день! Мене звати…" value={letter.content}
                  onChange={(e) => setLetter({ ...letter, content: e.target.value })} />
                <div className="row" style={{ justifyContent: 'flex-end', marginTop: 8 }}>
                  <button className="btn sm ghost" onClick={() => setLetter(null)}>Скасувати</button>
                  <button className="btn sm primary" onClick={saveLetter}>Зберегти</button>
                </div>
              </div>
            )}
            {letters.map((d) => (
              <div className="doc" key={d.id}>
                <span>✉️</span>
                <div className="grow name" style={{ cursor: 'pointer' }} onClick={() => setLetter({ id: d.id, title: d.title, content: d.content })}>{d.title}</div>
                <button className="btn ghost sm icon" onClick={() => del(d)}><ITrash size={14} /></button>
              </div>
            ))}
            {!letters.length && !letter && <p className="small dim">Шаблонів ще немає.</p>}
          </section>

          <section className="panel" style={{ marginBottom: 20 }}>
            <div className="row">
              <h2 className="grow">Інші версії CV</h2>
              <input ref={extraRef} type="file" accept=".pdf,.docx,.txt,.md" hidden
                onChange={(e) => e.target.files?.[0] && upload(e.target.files[0], false)} />
              <button className="btn sm" onClick={() => extraRef.current?.click()}>+ Завантажити</button>
            </div>
            <p className="small muted" style={{ marginTop: 4 }}>Напр. англійська версія або CV під React Native.</p>
            {otherCvs.map((d) => (
              <div className="doc" key={d.id}>
                <IFile size={18} />
                <div className="grow name">{d.title}</div>
                <button className="btn ghost sm" onClick={async () => { await api.updateDocument(d.id, { original: true }); load() }}>Зробити оригіналом</button>
                {d.has_file && <a className="btn ghost sm icon" href={`/api/documents/${d.id}/file`} target="_blank" rel="noreferrer"><IExternal size={14} /></a>}
                <button className="btn ghost sm icon" onClick={() => del(d)}><ITrash size={14} /></button>
              </div>
            ))}
          </section>

          <section className="panel">
            <h2>Адаптовані під вакансії ({tailored.length})</h2>
            <p className="small muted" style={{ marginTop: 4 }}>Створює агент кнопкою «Адаптувати під цю вакансію».</p>
            {tailored.slice(0, 30).map((d) => (
              <div className="doc" key={d.id}>
                <span>{d.kind === 'cv' ? '📄' : '✉️'}</span>
                <div className="grow">{d.title}<div className="small dim">{dateTime(d.created_at)}</div></div>
                {d.kind === 'cv' && (
                  <>
                    <button className="btn ghost sm icon" title="Переглянути верстку" onClick={() => previewCv(d)}><IExternal size={14} /></button>
                    <button className="btn sm" title="Завантажити CV у PDF (дві колонки)"
                      onClick={() => downloadCvPdf(d).catch((e) => toast((e as Error).message, true))}>PDF</button>
                  </>
                )}
                <button className="btn ghost sm icon" title="Скопіювати" onClick={() => navigator.clipboard.writeText(d.content).then(() => toast('Скопійовано'))}>⧉</button>
                <button className="btn ghost sm icon" onClick={() => del(d)}><ITrash size={14} /></button>
              </div>
            ))}
          </section>
        </div>
      </div>
    </div>
  )
}
