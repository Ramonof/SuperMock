import { Help } from '@/components/stub/rest/WorkspaceHelp'
import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { LuBraces, LuSearch, LuX } from 'react-icons/lu'
import apiClient from '@/utils/request'
import { BASE_URL } from '@/main'
import './operationBrowser.css'

type Operation = { method: string; path: string }
type Values = Record<string, string>
const key = (op: Operation) => op.method + ' ' + op.path
const parameter = /\{(\w+)\}/g

export function operationURL(path: string, fields: Values, query: string) {
  if (!/^\/[a-zA-Z0-9_{}./-]+$/.test(path) || path.includes('//')) throw new Error('Invalid API path.')
  const expanded = path.replace(parameter, (_, name: string) => {
    const value = fields[name]?.trim()
    if (!value || /[/\\]/.test(value) || value === '.' || value === '..') throw new Error('Enter a valid ' + name.replaceAll('_', ' ') + '.')
    return encodeURIComponent(value)
  })
  if (/[{}]/.test(expanded) || expanded.split('/').some(p => p === '..' || p === '.')) throw new Error('Invalid API path.')
  const suffix = new URLSearchParams(query.trim()).toString()
  return BASE_URL + expanded + (suffix ? '?' + suffix : '')
}

export default function OperationBrowser({ project }: { project?: string }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [open, setOpen] = useState(false)
  return <>
    <button type="button" className="operation-trigger" title="Explore management API" aria-label="API explorer"
      onClick={() => { setOpen(true); dialog.current?.showModal() }}><LuBraces aria-hidden="true" /><span>API explorer</span></button>
    <dialog className="operations" ref={dialog} aria-label="Management API explorer" onClose={() => setOpen(false)}>
      <header><div><h2>API explorer</h2><p>Manage this workspace with your current permissions. <Help topic="api" /></p></div>
        <button aria-label="Close explorer" onClick={() => dialog.current?.close()}><LuX /></button></header>
      {open && <OperationList project={project} />}
    </dialog>
  </>
}

export function OperationList({ project }: { project?: string }) {
  const [search, setSearch] = useState('')
  const [method, setMethod] = useState('')
  const [selected, select] = useState<Operation>()
  const catalog = useQuery<Operation[]>({
    queryKey: ['operationCatalog'], queryFn: async ({signal}) => (await apiClient({ url: BASE_URL + '/operations', signal })).data,
  })
  const words = search.toLowerCase().trim().split(/\s+/)
  const rows = (catalog.data ?? []).filter(op => (!method || method === op.method) &&
    words.every(word => key(op).toLowerCase().includes(word)))
  return <div className="operation-layout">
    <div className="operation-picker">
      <div className="operation-filters"><LuSearch /><input type="search" autoFocus aria-label="Search operations" placeholder="Find a path or method" value={search} onChange={e => setSearch(e.target.value)} />
        <select aria-label="Filter method" value={method} onChange={e => setMethod(e.target.value)}><option value="">All</option>
          {[...new Set(catalog.data?.map(op => op.method))].sort().map(m => <option key={m}>{m}</option>)}</select></div>
      {catalog.isError ? <button onClick={() => catalog.refetch()}>Could not load operations. Retry</button> :
        <p role="status">{catalog.isLoading ? 'Loading operations…' : rows.length + ' operations'}</p>}
      <div className="operation-results">{rows.map(op => <button key={key(op)} aria-pressed={op === selected} onClick={() => select(op)}>
        <b data-method={op.method}>{op.method}</b><code>{op.path}</code></button>)}</div>
    </div>
    {selected ? <OperationForm key={key(selected)} operation={selected} project={project} /> :
      <div className="operation-empty"><LuBraces /><h3>Select an operation</h3><p>Try searching for requests, mappings, users or settings. No request runs until you send it.</p></div>}
  </div>
}

function OperationForm({operation: op, project}: {operation: Operation; project?: string}) {
  const [fields, setFields] = useState<Values>({project_id: project ?? ''})
  const [query, setQuery] = useState('')
  const [body, setBody] = useState('')
  const [format, setFormat] = useState('application/json')
  const [file, setFile] = useState<File>()
  const [part, setPart] = useState(op.path.endsWith('/upload-proto') ? 'proto' : 'file')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState<{status:number; text:string; file?:Blob}>()
  const controller = useRef<AbortController | null>(null)
  const client = useQueryClient()
  useEffect(() => () => controller.current?.abort(), [])
  const writable = !['GET','HEAD'].includes(op.method)
  const download = (blob: Blob) => {
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'response'
    link.click()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  }
  async function send() {
    setError('')
    setResult(undefined)
    try {
      const url = operationURL(op.path, fields, query)
      let data: string | FormData | File | undefined
      if (writable && format === 'multipart/form-data') {
        if (!file || !part.trim()) throw new Error('Choose a file and enter its field name.')
        data = new FormData()
        data.append(part.trim(), file)
        if (body.trim()) new URLSearchParams(body).forEach((v,k) => (data as FormData).append(k,v))
      } else if (writable && format === 'application/octet-stream') {
        if (!file) throw new Error('Choose a file.')
        data = file
      } else if (writable && body.trim()) {
        if (format === 'application/json') JSON.parse(body)
        data = body
      }
      if (writable && !window.confirm('Send ' + op.method + ' ' + url + '? This may change workspace data.')) return
      setBusy(true)
      controller.current = new AbortController()
      const response = await apiClient({url, method:op.method, data, responseType:'blob', signal:controller.current.signal,
        headers: data && !(data instanceof FormData) ? {'Content-Type':format} : undefined, validateStatus: () => true})
      const blob: Blob = response.data
      const readable = !blob.type || /json|text|xml|yaml|csv|javascript/.test(blob.type)
      const raw = readable ? await blob.slice(0, 100000).text() : ''
      setResult({status:response.status, text: raw || (blob.size ? 'Binary response' : 'No response body'), file:blob.size ? blob : undefined})
      if (writable && response.status < 400) await client.invalidateQueries()
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'Could not send request.')
    } finally { setBusy(false) }
  }
  return <form className="operation-form" onSubmit={event => { event.preventDefault(); void send() }}>
    <h3><code>{key(op)}</code></h3>
    {Array.from(op.path.matchAll(parameter), ([,name]) => <label key={name}>{name.replaceAll('_',' ')}
      <input required value={fields[name] ?? ''} onChange={e => setFields({...fields, [name]:e.target.value})} /></label>)}
    <label>Query parameters<input placeholder="limit=25&offset=0" value={query} onChange={e => setQuery(e.target.value)} /></label>
    {writable && <><label>Body format<select value={format} onChange={e => setFormat(e.target.value)}>
      {['application/json','text/plain','application/yaml','multipart/form-data','application/octet-stream','application/x-www-form-urlencoded'].map(f => <option key={f}>{f}</option>)}
    </select></label>
    {format === 'multipart/form-data' && <label>File field<input value={part} onChange={e => setPart(e.target.value)} /></label>}
    {(format === 'multipart/form-data' || format === 'application/octet-stream') && <label>Upload file<input type="file" onChange={e => setFile(e.target.files?.[0])} /></label>}
    {format !== 'application/octet-stream' && <label>{format === 'multipart/form-data' ? 'Additional form fields (key=value&…) ' : 'Request body'}
      <textarea rows={5} value={body} spellCheck={false} onChange={e => setBody(e.target.value)} /></label>}</>}
    {busy ? <button type="button" onClick={() => controller.current?.abort()}>Cancel request</button> :
      <button type="submit" className="primary-link">Send request</button>}
    {error && <p role="alert">{error}</p>}
    {result && <section aria-live="polite"><strong>HTTP {result.status}</strong>
      {result.file && <button type="button" onClick={() => download(result.file!)}>Download response</button>}
      {result.file && result.file.size > 100000 && <p>Preview limited to 100 KB.</p>}
      <pre>{result.text}</pre></section>}
  </form>
}
