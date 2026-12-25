import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { LuSend, LuX } from 'react-icons/lu'
import { Help } from '@/components/stub/rest/WorkspaceHelp'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { requestMethods } from '@/utils/httpMethods'
import { focusSection, useShortcut } from '@/components/generic/Shortcuts'
import RunViaCLI from './RunViaCLI'
import './httpRequester.css'

type Result = {
  status: number
  elapsedMs: number
  headers: Record<string, string[]>
  body?: string
  base64Body?: string
  truncated?: boolean
  aborted?: boolean
}

function Response({ result }: { result: Result }) {
  const headers = Object.entries(result.headers).flatMap(([name, values]) =>
    values.map(value => name + ': ' + value))
  return <section aria-label="HTTP test result" className="http-result">
    <p role="status"><strong>{result.status ? 'HTTP ' + result.status : 'No HTTP status'}</strong>
      <span>{result.elapsedMs} ms</span></p>
    {result.aborted && <p role="alert">The mock closed the connection.</p>}
    {result.truncated && <p role="alert">Only the first 1 MiB is shown.</p>}
    <details>
      <summary>Response headers ({headers.length})</summary>
      <pre>{headers.join('\n')}</pre>
    </details>
    {result.base64Body && <p>Binary response · Base64</p>}
    <pre>{result.base64Body ?? result.body ?? 'Empty response body'}</pre>
  </section>
}

export default function HttpRequester({ project, children }: { project: string; children?: React.ReactNode }) {
  const cache = useQueryClient()
  const [open, setOpen] = useState(false)
  const [method, setMethod] = useState('GET')
  const [path, setPath] = useState('/')
  const [headers, setHeaders] = useState('')
  const [body, setBody] = useState('')
  const [binary, setBinary] = useState(false)
  const [pending, setPending] = useState(false)
  const [result, setResult] = useState<Result>()
  const [error, setError] = useState('')
  const request = useRef<AbortController | null>(null)
  const toggle = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  useEffect(() => () => request.current?.abort(), [])
  useEffect(() => { if (open) focusSection(panel.current) }, [open])
  function togglePanel() {
    if (open) toggle.current?.focus()
    setOpen(shown => !shown)
  }
  useShortcut('T', 'Toggle HTTP test requester', togglePanel)

  async function send(event: FormEvent) {
    event.preventDefault()
    if (request.current) return
    setResult(undefined)
    setError('')
    if (!path.startsWith('/') || path.startsWith('//') || /[\s#\\]/.test(path)) {
      setError('Enter a project path starting with /, without an origin or fragment.')
      return
    }
    const fields = headers.trim() || '{}'
    try {
      const parsed = JSON.parse(fields)
      if (!parsed || Array.isArray(parsed) || typeof parsed !== 'object') throw new Error()
    } catch {
      setError('Enter headers as a JSON object with text values or arrays of text.')
      return
    }
    const controller = new AbortController()
    request.current = controller
    setPending(true)
    try {
      // Let the API validate duplicate names before JSON parsing can discard them.
      const payload = JSON.stringify({ method, path, [binary ? 'base64Body' : 'body']: body })
      const response = await apiClient<Result>({
        method: 'POST', url: BASE_URL + '/mock-apis/' + project + '/request',
        headers: { 'Content-Type': 'application/json' }, signal: controller.signal,
        data: payload.slice(0, -1) + ',"headers":' + fields + '}',
      })
      setResult(response.data)
    } catch (err) {
      if (controller.signal.aborted) setError('Request cancelled.')
      else if (isAxiosError(err) && err.response?.status === 403) setError('Sending a test request requires write access.')
      else setError(isAxiosError(err) && typeof err.response?.data === 'string'
        ? err.response.data : 'Could not send the test request.')
    } finally {
      request.current = null
      setPending(false)
      void cache.invalidateQueries({ queryKey: ['restRequestLogs', project] })
    }
  }

  return <div className="http-tester">
    <button type="button" ref={toggle} className="http-toggle" aria-expanded={open}
      aria-controls="http-test-panel" aria-keyshortcuts="Shift+T" onClick={togglePanel}>
      {open ? <LuX /> : <LuSend />} Test request
    </button>
    <RunViaCLI project={project} />
    {children}
    <div id="http-test-panel" className="http-panel" hidden={!open} tabIndex={-1} ref={panel}>
      <form aria-label="Test HTTP request" onSubmit={send} autoComplete="off">
        <fieldset disabled={pending}>
          <Help topic="requester" />
          <div className="http-target">
            <select aria-label="Test method" value={method} onChange={e => setMethod(e.target.value)}>
              {requestMethods.map(m => <option key={m}>{m}</option>)}
            </select>
            <input aria-label="Test path" required maxLength={16384} value={path}
              placeholder="/orders?limit=5" onChange={e => setPath(e.target.value)} />
            <button type="submit" className="primary-action"><LuSend /> Send request</button>
          </div>
          <p>Uses this project's mock, including its authentication, state and webhooks.</p>
          <div className="http-fields">
            <label>Test headers (JSON)
              <textarea rows={4} spellCheck={false} value={headers} onChange={e => setHeaders(e.target.value)}
                placeholder='{"Content-Type":"application/json"}' />
            </label>
            <label>Test body
              <textarea rows={4} spellCheck={false} value={body} onChange={e => setBody(e.target.value)} />
            </label>
          </div>
          <label className="http-binary"><input type="checkbox" checked={binary}
            onChange={e => setBinary(e.target.checked)} /> Body is Base64</label>
        </fieldset>
        {pending && <button type="button" onClick={() => request.current?.abort()}>Cancel request</button>}
        {error && <p role="alert">{error}</p>}
      </form>
      {result && <Response result={result} />}
    </div>
  </div>
}
