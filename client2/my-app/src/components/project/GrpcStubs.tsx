import { useState } from 'react'
import GrpcRequester from './GrpcRequester'
import { isAxiosError } from 'axios'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

const codes = ['OK', 'CANCELLED', 'UNKNOWN', 'INVALID_ARGUMENT', 'DEADLINE_EXCEEDED', 'NOT_FOUND',
    'ALREADY_EXISTS', 'PERMISSION_DENIED', 'RESOURCE_EXHAUSTED', 'FAILED_PRECONDITION', 'ABORTED',
    'OUT_OF_RANGE', 'UNIMPLEMENTED', 'INTERNAL', 'UNAVAILABLE', 'DATA_LOSS', 'UNAUTHENTICATED']
type Stub = { id?: number; name: string; path: string; response_body: string; status_code?: number; status_reason?: string; request_matcher?: object }
const blank: Stub = { name: '', path: '', response_body: '{}', status_code: 0, status_reason: '' }

export default function GrpcStubs({ project }: { project: string }) {
    const url = BASE_URL + `/projects/${project}/grpc/stub`
    const key = ['grpcStubs', project]
    const cache = useQueryClient()
    const list = useQuery<Stub[]>({ queryKey: key, queryFn: async () => (await apiClient({ url })).data ?? [] })
    const [stub, setStub] = useState<Stub>(blank)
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
                status_reason: s.status_code ? s.status_reason : '', response_body: s.status_code ? '' : s.response_body })
            const rule = matcher.trim() || 'null'
            JSON.parse(rule)
            // Preserve numeric literals in the user's JSON when sending the matcher.
            return apiClient({ url: s.id ? `${url}/${s.id}` : url, method: s.id ? 'PUT' : 'POST',
                headers: { 'Content-Type': 'application/json' }, data: `{"request_matcher":${rule},${fields.slice(1)}` })
        },
        onSuccess: async () => {
            await cache.invalidateQueries({ queryKey: key })
            setStub(blank)
            setMatcher('')
        },
    })
    const remove = useMutation({
        mutationFn: async (id: number) => apiClient({ url: `${url}/${id}`, method: 'DELETE' }),
        onSuccess: async () => {
            await cache.invalidateQueries({ queryKey: key })
            setStub(blank)
            setMatcher('')
            save.reset()
        },
    })
    const edit = (value: Stub) => {
        save.reset()
        remove.reset()
        setStub(value)
        setMatcher(value.request_matcher ? JSON.stringify(value.request_matcher, null, 2) : '')
    }
    return <section className="surface-card grpc-editor" aria-label="gRPC stubs">
        <h2>gRPC stubs</h2>
        <form onSubmit={e => { e.preventDefault(); if (descriptor) upload.mutate(descriptor) }}>
            <label>Protobuf descriptor set <input type="file" required accept=".dsc,.pb,.protoset,.bin" disabled={upload.isPending}
                onChange={e => { setDescriptor(e.target.files?.[0] ?? null); upload.reset() }} /></label>
            <small>Include imported files. Uploading replaces this project’s previous descriptor set.</small>
            <button disabled={!descriptor || upload.isPending}>Upload descriptor set</button>
            {upload.isSuccess && <p role="status">Descriptor set saved.</p>}
            {upload.isError && <p role="alert">{isAxiosError(upload.error) && typeof upload.error.response?.data === 'string'
                ? upload.error.response.data : 'Could not upload descriptor set.'}</p>}
        </form>
        <GrpcRequester key={project} project={project} />
        {list.isError && <p role="alert">Could not load gRPC stubs.</p>}
        <ul>{list.data?.map(s => <li key={s.id}>
            <button type="button" disabled={save.isPending || remove.isPending} onClick={() => edit(s)}>{s.name}</button>
            {' В· '}{s.path}{' В· '}{codes[s.status_code ?? 0]}
        </li>)}</ul>
        <form onSubmit={e => { e.preventDefault(); remove.reset(); save.mutate(stub) }}>
            <fieldset disabled={save.isPending || remove.isPending}>
                <legend>{stub.id ? 'Edit gRPC stub' : 'New gRPC stub'}</legend>
                <label>Stub name <input required value={stub.name} onChange={e => setStub({ ...stub, name: e.target.value })} /></label>
                <label>Protobuf method <input required placeholder="package.Service.Method" value={stub.path} onChange={e => setStub({ ...stub, path: e.target.value })} /></label>
                <label>Request matcher (optional JSON) <textarea value={matcher}
                    placeholder={'{"matchesJsonPath":"$.orderId"}'} onChange={e => setMatcher(e.target.value)} /></label>
                <small>Use equalToJson or matchesJsonPath. Leave empty to match any message.</small>
                <label>gRPC status <select value={stub.status_code ?? 0} onChange={e => setStub({ ...stub, status_code: Number(e.target.value) })}>
                    {codes.map((c, i) => <option key={i} value={i}>{i} {c}</option>)}
                </select></label>
                {stub.status_code ? <label>Status reason <textarea required value={stub.status_reason ?? ''} onChange={e => setStub({ ...stub, status_reason: e.target.value })} /></label> :
                    <label>Response JSON <textarea required value={stub.response_body} onChange={e => setStub({ ...stub, response_body: e.target.value })} /></label>}
                <button type="submit">Save gRPC stub</button>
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
