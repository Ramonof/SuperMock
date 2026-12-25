import { useGrpcExamples, useGrpcMethods } from './grpcMethods'
import ProtoFiles from '../tools/ProtoFiles'
import ToolDialog from '../tools/ToolDialog'
import { useRef, useState } from 'react'
import { focusSection, useShortcut } from '@/components/generic/Shortcuts'
import GrpcRequester from './GrpcRequester'
import GrpcJournal from './GrpcJournal'
import { isAxiosError } from 'axios'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Help } from '@/components/stub/rest/WorkspaceHelp'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

const codes = ['OK', 'CANCELLED', 'UNKNOWN', 'INVALID_ARGUMENT', 'DEADLINE_EXCEEDED', 'NOT_FOUND',
    'ALREADY_EXISTS', 'PERMISSION_DENIED', 'RESOURCE_EXHAUSTED', 'FAILED_PRECONDITION', 'ABORTED',
    'OUT_OF_RANGE', 'UNIMPLEMENTED', 'INTERNAL', 'UNAVAILABLE', 'DATA_LOSS', 'UNAUTHENTICATED']
type Stub = { id?: number; name: string; path: string; response_body: string; status_code?: number; status_reason?: string; response_template?: boolean; request_matcher?: object }
const blank: Stub = { name: '', path: '', response_body: '{}', status_code: 0, status_reason: '' }

export default function GrpcStubs({ project }: { project: string }) {
    const url = BASE_URL + `/projects/${project}/grpc/stub`
    const key = ['grpcStubs', project]
    const stubList = useRef<HTMLUListElement>(null)
    const [showRequester, setShowRequester] = useState(true)
    const requesterToggle = useRef<HTMLButtonElement>(null)
    useShortcut('T', 'Toggle gRPC test requester', () => {
        setShowRequester(shown => !shown)
        focusSection(requesterToggle.current)
    })
    useShortcut('S', 'Go to gRPC stubs', () => focusSection(stubList.current))
    const cache = useQueryClient()
    const list = useQuery<Stub[]>({ queryKey: key, queryFn: async () => (await apiClient({ url })).data ?? [] })
    const [stub, setStub] = useState<Stub>(blank)
    const methods = useGrpcMethods(project)
    const examples = useGrpcExamples(project, methods.data?.includes(stub.path) ? stub.path : '')
    const [autoResponse, setAutoResponse] = useState(true)
    const responseBody = autoResponse && examples.data ? JSON.stringify(examples.data.response, null, 2) : stub.response_body
    const [matcher, setMatcher] = useState('')
    const [descriptor, setDescriptor] = useState<File | null>(null)
    const upload = useMutation({
        mutationFn: (file: File) => apiClient({ url: BASE_URL + `/projects/${project}/grpc/descriptor-set`,
            method: 'PUT', headers: { 'Content-Type': 'application/octet-stream' }, data: file }),
        onSuccess: () => cache.invalidateQueries({ queryKey: ['grpcMethods', project] }),
    })
    const save = useMutation({
        mutationFn: async (s: Stub) => {
            const fields = JSON.stringify({ name: s.name, path: s.path, status_code: s.status_code ?? 0,
                response_template: !s.status_code && Boolean(s.response_template),
                status_reason: s.status_code ? s.status_reason : '', response_body: s.status_code ? '' : s.response_body })
            const rule = matcher.trim() || 'null'
            JSON.parse(rule)
            // Preserve numeric literals in the user's JSON when sending the matcher.
            return apiClient({ url: s.id ? `${url}/${s.id}` : url, method: s.id ? 'PUT' : 'POST',
                headers: { 'Content-Type': 'application/json' }, data: `{"request_matcher":${rule},${fields.slice(1)}` })
        },
        onSuccess: async () => {
            await cache.invalidateQueries({ queryKey: key })
            setAutoResponse(true)
            setStub(blank)
            setMatcher('')
        },
    })
    const remove = useMutation({
        mutationFn: async (id: number) => apiClient({ url: `${url}/${id}`, method: 'DELETE' }),
        onSuccess: async () => {
            await cache.invalidateQueries({ queryKey: key })
            setAutoResponse(true)
            setStub(blank)
            setMatcher('')
            save.reset()
        },
    })
    const edit = (value: Stub) => {
        save.reset()
        remove.reset()
        setAutoResponse(!value.id)
        setStub(value)
        setMatcher(value.request_matcher ? JSON.stringify(value.request_matcher, null, 2) : '')
    }
    return <section className="surface-card grpc-editor" aria-label="gRPC stubs">
        <h2>gRPC stubs</h2>
        <Help topic="grpc" />
        <ToolDialog title="Protobuf files"><ProtoFiles project={project} /></ToolDialog>
        <form onSubmit={e => { e.preventDefault(); if (descriptor) upload.mutate(descriptor) }}>
            <label>Protobuf descriptor set <input type="file" required accept=".dsc,.pb,.protoset,.bin" disabled={upload.isPending}
                onChange={e => { setDescriptor(e.target.files?.[0] ?? null); upload.reset() }} /></label>
            <small>Include imported files. Uploading replaces this project’s previous descriptor set.</small>
            <button disabled={!descriptor || upload.isPending}>Upload descriptor set</button>
            {upload.isSuccess && <p role="status">Descriptor set saved.</p>}
            {upload.isError && <p role="alert">{isAxiosError(upload.error) && typeof upload.error.response?.data === 'string'
                ? upload.error.response.data : 'Could not upload descriptor set.'}</p>}
        </form>
        <button type="button" ref={requesterToggle} aria-expanded={showRequester}
            aria-controls="grpc-test-panel" aria-keyshortcuts="Shift+T"
            onClick={() => setShowRequester(shown => !shown)}>
            {showRequester ? 'Hide gRPC tester' : 'Show gRPC tester'}
        </button>
        <div id="grpc-test-panel" hidden={!showRequester}>
            <GrpcRequester key={project} project={project} />
        </div>
        <GrpcJournal key={'journal-' + project} project={project} />
        {list.isError && <p role="alert">Could not load gRPC stubs.</p>}
        <ul ref={stubList} tabIndex={-1} aria-label="Configured gRPC stubs">{list.data?.map(s => <li key={s.id}>
            <button type="button" disabled={save.isPending || remove.isPending} onClick={() => edit(s)}>{s.name}</button>
            {' В· '}{s.path}{' В· '}{codes[s.status_code ?? 0]}
        </li>)}</ul>
        <form onSubmit={e => { e.preventDefault(); remove.reset(); save.mutate({ ...stub, response_body: responseBody }) }}>
            <fieldset disabled={save.isPending || remove.isPending}>
                <legend>{stub.id ? 'Edit gRPC stub' : 'New gRPC stub'}</legend>
                <label>Stub name <input required value={stub.name} onChange={e => setStub({ ...stub, name: e.target.value })} /></label>
                <label>Protobuf method <input required list="grpc-editor-methods" placeholder="package.Service.Method" value={stub.path} onChange={e => setStub({ ...stub, path: e.target.value })} /></label>
                <datalist id="grpc-editor-methods">{methods.data?.map(name => <option key={name} value={name} />)}</datalist>
                {examples.isError && <p role="alert">Could not generate examples for this method.</p>}
                <label>Request matcher (optional JSON) <textarea value={matcher}
                    placeholder={'{"matchesJsonPath":"$.orderId"}'} onChange={e => setMatcher(e.target.value)} /></label>
                <button type="button" disabled={!examples.data} onClick={() => {
                    if (examples.data) setMatcher(JSON.stringify({ equalToJson: JSON.stringify(examples.data.request) }, null, 2))
                }}>Use example equality matcher</button>
                <small>Use equalToJson, matchesJsonPath or matchesJsonSchema. Leave empty to match any message.</small>
                <label>gRPC status <select value={stub.status_code ?? 0} onChange={e => setStub({ ...stub, status_code: Number(e.target.value) })}>
                    {codes.map((c, i) => <option key={i} value={i}>{i} {c}</option>)}
                </select></label>
                {!stub.status_code && <label><input type="checkbox" checked={Boolean(stub.response_template)}
                    onChange={e => setStub({ ...stub, response_template: e.target.checked })} /> Template response from request</label>}
                {!stub.status_code && stub.response_template && <small>Use a JSONPath expression such as <code>{"{{jsonPath request.body '$.text'}}"}</code> for a protobuf JSON value.</small>}
                {stub.status_code ? <label>Status reason <textarea required value={stub.status_reason ?? ''} onChange={e => setStub({ ...stub, status_reason: e.target.value })} /></label> :
                    <label>Response JSON <textarea required value={responseBody} onChange={e => { setAutoResponse(false); setStub({ ...stub, response_body: e.target.value }) }} /></label>}
                {!stub.status_code && <button type="button" disabled={!examples.data} onClick={() => setAutoResponse(true)}>Use example response</button>}
                <button type="submit" disabled={!stub.status_code && autoResponse && examples.isFetching}>Save gRPC stub</button>
                {stub.id && <button type="button" onClick={() => edit(blank)}>Cancel edit</button>}
                {stub.id && <button type="button" onClick={() => {
                    if (stub.id && window.confirm(`Delete gRPC stub вЂњ${stub.name}вЂќ?`)) remove.mutate(stub.id)
                }}>Delete gRPC stub</button>}
            </fieldset>
        </form>
        {save.isSuccess && <p role="status">gRPC stub saved.</p>}
        {remove.isSuccess && <p role="status">gRPC stub deleted.</p>}
        {remove.isError && <p role="alert">Could not delete gRPC stub.</p>}
        {save.isError && <p role="alert">{isAxiosError(save.error) && typeof save.error.response?.data === 'string'
            ? save.error.response.data : save.error instanceof SyntaxError ? 'Enter valid JSON for the request matcher.' : 'Could not save gRPC stub.'}</p>}
    </section>
}
