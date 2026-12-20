import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import type { RestStub } from './RestStubList'
import { operations, statefulMappings, type Operation } from './generateStatefulMappings'
import './MockAssistant.css'

type Draft = { name: string, body: string, path: string, method: string, status: number, request: string, identifier: string }
type Task = 'stub' | 'collection' | 'csv'
type Props = { project: string, stubs: RestStub[], refresh: () => Promise<void> }

function visibleFields(stub: RestStub) {
    return { name: stub.name, method: stub.method, path: stub.path, status: stub.response_status, body: stub.response_body }
}

export default function MockAssistant({ project, stubs, refresh }: Props) {
    const client = useQueryClient()
    const [open, setOpen] = useState(false)
    const [task, setTask] = useState<Task>('stub')
    const [id, setId] = useState('')
    const [prompt, setPrompt] = useState('')
    const [draft, setDraft] = useState<Draft>()
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState('')
    const [message, setMessage] = useState('')
    const root = BASE_URL + '/projects/' + project
    const editable = stubs.filter(s => String(s.project_id) === project && s.type === 'json' &&
        !s.request_conditions?.url && (!s.response_sequence || s.response_sequence === '[]'))
    const current = editable.find(s => String(s.id) === id)
    const mappings = draft && task === 'collection'
        ? statefulMappings(draft.path, draft.request, draft.body, draft.identifier, Object.keys(operations) as Operation[]) : undefined

    function reset() {
        setId(''); setPrompt(''); setDraft(undefined); setError('')
    }
    async function generate() {
        setBusy(true); setError('')
        try {
            const { data } = await apiClient<Draft>({ method: 'POST', url: root + '/assistant', data: { task, prompt } })
            setDraft(data)
        } catch (cause) {
            setError(isAxiosError(cause) && cause.response?.status === 503
                ? 'Ask your administrator to configure the AI assistant.'
                : 'Could not generate a valid draft. Check your instructions and try again.')
        } finally { setBusy(false) }
    }
    async function save() {
        if (!draft || (id && !current)) return
        setBusy(true); setError('')
        try {
            if (task === 'csv') {
                await apiClient({ method: 'POST', url: root + '/csv-sources/' + encodeURIComponent(draft.name),
                    headers: { 'Content-Type': 'text/csv' }, data: draft.body })
            } else if (mappings) {
                await apiClient({ method: 'POST', url: root + '/wiremock', data: { mappings } })
            } else {
                const base = current ? (await apiClient<RestStub>({ url: root + '/stub/' + id })).data : undefined
                if (current && (!base || base.type !== 'json' || JSON.stringify(visibleFields(base)) !== JSON.stringify(visibleFields(current)))) {
                    setError('This stub changed. Reload the project before editing it.'); return
                }
                const data = {
                    response_headers: '{}', query_params: '{}', response_sequence: '[]', response_delay_ms: 0,
                    ...base, project_id: Number(project), type: 'json', name: draft.name, method: draft.method,
                    path: draft.path, response_status: draft.status, response_body: draft.body,
                }
                await apiClient({ method: current ? 'PUT' : 'POST', url: root + '/stub' + (current ? '/' + id : ''), data })
            }
            reset(); setOpen(false); setMessage('Saved ' + draft.name + '.')
            try {
                if (task === 'csv') await client.invalidateQueries({queryKey: ['csvSources', project]})
                else {
                    if (id) await client.invalidateQueries({queryKey: ['getStubById', project, id]})
                    await refresh()
                }
            } catch { setMessage('Saved. Reload the project to see the changes.') }
        } catch { setError('Could not save. Check project permissions and existing names or routes.') }
        finally { setBusy(false) }
    }
    return <div className="mock-assistant">
        <button type="button" aria-expanded={open} disabled={busy} onClick={() => {
            setOpen(!open); setMessage(''); reset()
        }}>AI assistant</button>
        {message && <span role="status">{message}</span>}
        {open && <section aria-label="AI assistant">
            <h3>Draft with AI</h3>
            <fieldset disabled={busy}>
                <label>Draft type<select value={task} onChange={e => { reset(); setTask(e.target.value as Task) }}>
                    <option value="stub">JSON stub</option><option value="collection">Stateful CRUD collection</option>
                    <option value="csv">CSV data source</option>
                </select></label>
                {task === 'stub' && <label>Target<select value={id} onChange={e => {
                    const selected = editable.find(s => String(s.id) === e.target.value)
                    reset(); setId(e.target.value)
                    if (selected) setPrompt('Edit this JSON stub: ' + JSON.stringify(visibleFields(selected)) + '\n')
                }}>
                    <option value="">New stub</option>
                    {editable.map(s => <option key={s.id} value={s.id}>{s.method} {s.path} · {s.name}</option>)}
                </select></label>}
                <label>Instructions<textarea value={prompt} maxLength={16000} rows={5}
                    placeholder={task === 'csv' ? 'Generate five sample products with SKU and price' :
                        task === 'collection' ? 'Manage books with a title and an ISBN under /books' :
                            'Return a sample invoice from GET /invoices/123'}
                    onChange={e => {setPrompt(e.target.value); setDraft(undefined); setError('')}} /></label>
                <small>Only this text and the draft type go to the configured AI provider. Remove secrets and personal data first.</small>
                <button type="button" disabled={!prompt.trim() || prompt.length > 16000 || !!id && !current} onClick={generate}>
                    {busy ? 'Working…' : 'Generate draft'}
                </button>
                {draft && <div>
                    <h4>Review {draft.name}</h4>
                    {mappings && <p>{mappings.length} operations on {draft.path}, including collection deletion.</p>}
                    <pre>{task === 'csv' ? draft.body : JSON.stringify(mappings ?? {...draft, body: JSON.parse(draft.body)}, null, 2)}</pre>
                    <button type="button" onClick={() => {
                        setPrompt('Revise this draft: ' + JSON.stringify(draft) + '\n'); setDraft(undefined)
                    }}>Refine draft</button>
                    <button type="button" disabled={!!id && !current} onClick={save}>{current ? 'Update stub' : 'Save draft'}</button>
                </div>}
                <button type="button" onClick={() => { reset(); setOpen(false) }}>Cancel</button>
            </fieldset>
            {error && <p role="alert">{error}</p>}
        </section>}
    </div>
}
