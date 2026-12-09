import { useState } from 'react'
import { api, type Doc } from '../api'
import { useStore } from '../store'
import { ICopy, IExternal, ITrash } from '../icons'
import { downloadCvPdf, previewCv } from '../cv/download'

/** Документи, які агент згенерував під конкретну вакансію: перегляд, правка, копіювання. */
export default function TailoredDocs({ docs, onChange }: { docs: Doc[]; onChange: () => void }) {
  const { toast } = useStore()
  const [open, setOpen] = useState<number | null>(null)
  const [draft, setDraft] = useState('')
  const [busy, setBusy] = useState<number | null>(null)
  const [checksOpen, setChecksOpen] = useState<number | null>(null)

  const pdf = async (d: Doc) => {
    setBusy(d.id)
    try {
      await downloadCvPdf(d)
    } catch (e) {
      toast((e as Error).message, true)
    } finally {
      setBusy(null)
    }
  }

  if (!docs.length) return <p className="small dim" style={{ margin: 0 }}>Адаптованих документів ще немає.</p>

  return (
    <div>
      {docs.map((d) => (
        <div className="contact" key={d.id}>
          <div className="row">
            <b className="grow" style={{ cursor: 'pointer' }} onClick={() => { setOpen(open === d.id ? null : d.id); setDraft(d.content) }}>
              {d.kind === 'cv' ? '📄 ' : '✉️ '}{d.title}
            </b>
            {d.kind === 'cv' && (
              <>
                <button className="btn ghost sm icon" title="Переглянути верстку" onClick={() => previewCv(d)}><IExternal size={14} /></button>
                <button className="btn sm" title="Завантажити CV у PDF (дві колонки)" disabled={busy === d.id} onClick={() => pdf(d)}>
                  {busy === d.id ? '…' : 'PDF'}
                </button>
              </>
            )}
            <button className="btn ghost sm icon" title="Скопіювати" onClick={() => navigator.clipboard.writeText(d.content).then(() => toast('Скопійовано'))}>
              <ICopy size={14} />
            </button>
            <button className="btn ghost sm icon" title="Видалити" onClick={async () => { await api.deleteDocument(d.id); onChange() }}>
              <ITrash size={14} />
            </button>
          </div>
          {d.kind === 'cv' && !!d.checks?.length && (
            <button className="pill check-pill" title="Агент міг додати те, чого в цій роботі немає"
              onClick={() => setChecksOpen(checksOpen === d.id ? null : d.id)}>
              перевір · {d.checks.length} {checksOpen === d.id ? '▴' : '▾'}
            </button>
          )}
          {checksOpen === d.id && !!d.checks?.length && (
            <ul className="cv-checks">
              {d.checks.map((c, i) => <li key={i}>{c}</li>)}
            </ul>
          )}
          {open === d.id && (
            <>
              <textarea className="textarea" style={{ minHeight: 280, marginTop: 10, fontSize: 13 }} value={draft} onChange={(e) => setDraft(e.target.value)} />
              <div className="row" style={{ justifyContent: 'flex-end', marginTop: 8 }}>
                <button className="btn sm primary" disabled={draft === d.content}
                  onClick={async () => { await api.updateDocument(d.id, { content: draft }); toast('Збережено'); onChange() }}>Зберегти правки</button>
              </div>
            </>
          )}
        </div>
      ))}
    </div>
  )
}
