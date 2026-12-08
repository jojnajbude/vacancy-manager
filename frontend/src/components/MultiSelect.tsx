import { useEffect, useRef, useState } from 'react'
import { IChevronDown, IX } from '../icons'

interface Option { value: string; label: string }

interface Props {
  value: string[]
  onChange: (v: string[]) => void
  options: (string | Option)[]
  placeholder?: string
  allowCustom?: boolean // можна ввести своє значення (місто, слово)
}

export default function MultiSelect({ value, onChange, options, placeholder, allowCustom }: Props) {
  const opts: Option[] = options.map((o) => (typeof o === 'string' ? { value: o, label: o } : o))
  const labelOf = (v: string) => opts.find((o) => o.value === v)?.label ?? v
  const [open, setOpen] = useState(false)
  const [text, setText] = useState('')
  const [hl, setHl] = useState(0)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const close = (e: MouseEvent) => { if (!ref.current?.contains(e.target as Node)) setOpen(false) }
    document.addEventListener('mousedown', close)
    return () => document.removeEventListener('mousedown', close)
  }, [])

  const available = opts.filter((o) => !value.includes(o.value) && o.label.toLowerCase().includes(text.toLowerCase()))
  const add = (v: string) => {
    if (v && !value.includes(v)) onChange([...value, v])
    setText('')
    setHl(0)
  }

  return (
    <div className="ms" ref={ref} onClick={() => { setOpen(true); ref.current?.querySelector('input')?.focus() }}>
      {value.map((v) => (
        <span className="tag" key={v}>
          {labelOf(v)}
          <button onClick={(e) => { e.stopPropagation(); onChange(value.filter((x) => x !== v)) }}><IX size={12} /></button>
        </span>
      ))}
      <input
        value={text}
        placeholder={value.length ? '' : placeholder}
        onChange={(e) => { setText(e.target.value); setOpen(true); setHl(0) }}
        onFocus={() => setOpen(true)}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown') { e.preventDefault(); setHl((h) => Math.min(h + 1, available.length - 1)) }
          if (e.key === 'ArrowUp') { e.preventDefault(); setHl((h) => Math.max(h - 1, 0)) }
          if (e.key === 'Enter') {
            e.preventDefault()
            if (available[hl]) add(available[hl].value)
            else if (allowCustom && text.trim()) add(text.trim())
          }
          if (e.key === 'Backspace' && !text && value.length) onChange(value.slice(0, -1))
          if (e.key === 'Escape') setOpen(false)
        }}
      />
      {value.length > 0
        ? <button className="ms-clear" title="Очистити" onClick={(e) => { e.stopPropagation(); onChange([]) }}><IX size={16} /></button>
        : <span className="ms-clear"><IChevronDown size={18} /></span>}
      {open && (available.length > 0 || (allowCustom && text.trim())) && (
        <div className="ms-list">
          {available.slice(0, 50).map((o, i) => (
            <div key={o.value} className={i === hl ? 'hl' : ''} onMouseDown={(e) => { e.preventDefault(); add(o.value) }}>{o.label}</div>
          ))}
          {allowCustom && text.trim() && !opts.some((o) => o.label.toLowerCase() === text.trim().toLowerCase()) && (
            <div onMouseDown={(e) => { e.preventDefault(); add(text.trim()) }}>Додати «{text.trim()}»</div>
          )}
        </div>
      )}
    </div>
  )
}
