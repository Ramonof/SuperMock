import { useState } from 'react'
import { isAxiosError } from 'axios'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

const codes = ['OK', 'CANCELLED', 'UNKNOWN', 'INVALID_ARGUMENT', 'DEADLINE_EXCEEDED', 'NOT_FOUND',
    'ALREADY_EXISTS', 'PERMISSION_DENIED', 'RESOURCE_EXHAUSTED', 'FAILED_PRECONDITION', 'ABORTED',
    'OUT_OF_RANGE', 'UNIMPLEMENTED', 'INTERNAL', 'UNAVAILABLE', 'DATA_LOSS', 'UNAUTHENTICATED']
type Stub = { id?: number; name: string; path: string; response_body: string; status_code?: number; status_reason?: string }
const blank: Stub = { name: '', path: '', response_body: '{}', status_code: 0, status_reason: '' }

export default function GrpcStubs({ project }: { project: string }) {
    const url = BASE_URL + `/projects/${project}/grpc/stub`
    const key = ['grpcStubs', project]
    const cache = useQueryClient()
    const list = useQuery<Stub[]>({ queryKey: key, queryFn: async () => (await apiClient({ url })).data ?? [] })
    const [stub, setStub] = useState<Stub>(blank)
    const save = useMutation({
        mutationFn: async (s: Stub) => apiClient({
            url: s.id ? `${url}/${s.id}` : url, method: s.id ? 'PUT' : 'POST',
            data: { name: s.name, path: s.path, status_code: s.status_code ?? 0,
                status_reason: s.status_code ? s.status_reason : '', response_body: s.status_code ? '' : s.response_body }
        }),
        onSuccess: async () => {
            await cache.invalidateQueries({ queryKey: key })
            setStub(blank)
        },
    })
    const edit = (value: Stub) => { save.reset(); setStub(value) }
    return <section className="surface-card grpc-editor" aria-label="gRPC stubs">
        <h2>gRPC stubs</h2>
        {list.isError && <p role="alert">Could not load gRPC stubs.</p>}
        <ul>{list.data?.map(s => <li key={s.id}>
            <button type="button" disabled={save.isPending} onClick={() => edit(s)}>{s.name}</button>
            {' · '}{s.path}{' · '}{codes[s.status_code ?? 0]}
        </li>)}</ul>
        <form onSubmit={e => { e.preventDefault(); save.mutate(stub) }}>
            <fieldset disabled={save.isPending}>
                <legend>{stub.id ? 'Edit gRPC stub' : 'New gRPC stub'}</legend>
                <label>Stub name <input required value={stub.name} onChange={e => setStub({ ...stub, name: e.target.value })} /></label>
                <label>Protobuf method <input required placeholder="package.Service.Method" value={stub.path} onChange={e => setStub({ ...stub, path: e.target.value })} /></label>
                <label>gRPC status <select value={stub.status_code ?? 0} onChange={e => setStub({ ...stub, status_code: Number(e.target.value) })}>
                    {codes.map((c, i) => <option key={i} value={i}>{i} {c}</option>)}
                </select></label>
                {stub.status_code ? <label>Status reason <textarea required value={stub.status_reason ?? ''} onChange={e => setStub({ ...stub, status_reason: e.target.value })} /></label> :
                    <label>Response JSON <textarea required value={stub.response_body} onChange={e => setStub({ ...stub, response_body: e.target.value })} /></label>}
                <button type="submit">Save gRPC stub</button>
                {stub.id && <button type="button" onClick={() => edit(blank)}>Cancel edit</button>}
            </fieldset>
        </form>
        {save.isSuccess && <p role="status">gRPC stub saved.</p>}
        {save.isError && <p role="alert">{isAxiosError(save.error) && typeof save.error.response?.data === 'string'
            ? save.error.response.data : 'Could not save gRPC stub.'}</p>}
    </section>
}
