import { api, type Doc } from '../api'
import { buildCvHtml, linksFromOriginal, parseCv } from './renderCv'

async function cvHtml(doc: Doc): Promise<{ html: string; filename: string }> {
  // Посилання з оригінального CV — на випадок, якщо агент написав «LinkedIn» без адреси.
  const originals = await api.documents('cv').then((d) => d.filter((x) => x.original)).catch(() => [] as Doc[])
  const knownLinks = originals.flatMap((d) => linksFromOriginal(d.content))
  const name = parseCv(doc.content).name || 'CV'
  // Назва документа «CV: Компанія — Посада (модель)» → компанія для назви файлу.
  const company = doc.title.replace(/^CV:\s*/, '').split(/\s+—\s+/)[0].replace(/\s*\(.*\)$/, '').trim()
  const filename = [name.replace(/\s+/g, '_'), 'CV', company.replace(/\s+/g, '_')].filter(Boolean).join('_')
  return { html: buildCvHtml(doc.content, { knownLinks, docTitle: filename }), filename }
}

/** Відкрити верстку CV у новій вкладці (там же можна Cmd+P → «Зберегти як PDF»). */
export async function previewCv(doc: Doc) {
  const { html } = await cvHtml(doc)
  const url = URL.createObjectURL(new Blob([html], { type: 'text/html' }))
  window.open(url, '_blank', 'noopener')
  window.setTimeout(() => URL.revokeObjectURL(url), 60_000)
}

/** Завантажити CV у PDF. Якщо на бекенді немає Chrome — відкриваємо друк у браузері. */
export async function downloadCvPdf(doc: Doc) {
  const { html, filename } = await cvHtml(doc)
  const res = await fetch('/api/pdf', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ html, filename }),
  })
  if (res.status === 501) {
    const w = window.open('', '_blank')
    if (!w) throw new Error('Браузер заблокував нове вікно')
    w.document.write(html)
    w.document.close()
    w.onload = () => w.print()
    return
  }
  if (!res.ok) {
    const err = await res.json().catch(() => ({}))
    throw new Error((err as { error?: string }).error || `PDF: HTTP ${res.status}`)
  }
  const url = URL.createObjectURL(await res.blob())
  const a = document.createElement('a')
  a.href = url
  a.download = filename + '.pdf'
  document.body.appendChild(a)
  a.click()
  a.remove()
  window.setTimeout(() => URL.revokeObjectURL(url), 10_000)
}
