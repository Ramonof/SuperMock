import { Help, type HelpTopic } from '@/components/stub/rest/WorkspaceHelp'
import { useId, useRef, useState, type ReactNode } from 'react'
import { LuX } from 'react-icons/lu'
import { isAxiosError } from 'axios'
import './tools.css'

export function problem(error: unknown, fallback: string) {
  if (!isAxiosError(error)) return error instanceof Error ? error.message : fallback
  const {data, status} = error.response ?? {}
  if (status === 403) return 'Your account does not have permission to do this.'
  if (typeof data === 'string' && data.length < 800 && !data.includes('<html')) return data.trim() || fallback
  return data?.errors?.[0]?.detail || fallback
}

export function download(name: string, value: unknown) {
  const blob = value instanceof Blob ? value : new Blob([JSON.stringify(value, null, 2)], {type:'application/json'})
  const link = document.createElement('a')
  link.href = URL.createObjectURL(blob)
  link.download = name
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 1000)
}

export default function ToolDialog({title, children, topic}: {title: string; children: ReactNode; topic?: HelpTopic}) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  const [open, setOpen] = useState(false)
  return <>
    <button className="tool-trigger" type="button" aria-haspopup="dialog" onClick={() => {
      setOpen(true)
      ref.current?.showModal()
    }}>{title}</button>
    <dialog ref={ref} className="feature-dialog" aria-labelledby={id} onClose={() => setOpen(false)}>
      <header><h2 id={id}>{title}</h2>{topic && <Help topic={topic} />}
        <button type="button" aria-label="Close" onClick={() => ref.current?.close()}><LuX /></button>
      </header>
      {open && <div className="feature-body">{children}</div>}
    </dialog>
  </>
}
