import GrpcurlCommand from './GrpcurlCommand'
import { useGrpcExamples, useGrpcMethods } from './grpcMethods'
import { useState } from 'react'
import { isAxiosError } from 'axios'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

type Reply = { code: number; reason?: string; body?: unknown }
export default function GrpcRequester({ project }: { project: string }) {
    const cache = useQueryClient()
    const url = BASE_URL + `/projects/${project}/grpc`
    const methods = useGrpcMethods(project)
    const [showCommand, setShowCommand] = useState(false)
    const [selection, setSelection] = useState('')
    const [body, setBody] = useState('{}')
    const [headers, setHeaders] = useState('')
    const method = methods.data?.includes(selection) ? selection : methods.data?.[0] ?? ''
    const examples = useGrpcExamples(project, method)
    const call = useMutation<Reply, Error, void>({ mutationFn: async () => {
        const input = body.trim() || '{}'
        const metadata = headers.trim() || '{}'
        JSON.parse(input)
        JSON.parse(metadata)
        const result = await apiClient({ url: url + '/request', method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            data: `{"method":${JSON.stringify(method)},"body":${input},"metadata":${metadata}}` })
        return result.data
    }, onSuccess: () => cache.invalidateQueries({ queryKey: ['restRequestLogs', project] }) })
    return <form onSubmit={event => { event.preventDefault(); call.mutate() }}>
        <fieldset disabled={call.isPending}>
            <legend>Test a gRPC method</legend>
            <label>RPC to call <select required value={method} onChange={e => { setSelection(e.target.value); call.reset() }}>
                {methods.data?.map(m => <option key={m}>{m}</option>)}
            </select></label>
            {methods.isError && <p role="alert">Could not load project methods.</p>}
            {methods.data?.length === 0 && <p>Upload a schema with a unary method to send a request.</p>}
            <label>Request JSON <textarea aria-label="Request JSON" value={body} onChange={e => { setBody(e.target.value); call.reset() }} /></label>
            <button type="button" disabled={!examples.data} onClick={() => {
                if (examples.data) { setBody(JSON.stringify(examples.data.request, null, 2)); call.reset() }
            }}>Use example request</button>
            <label>RPC metadata (optional JSON) <textarea value={headers} placeholder={'{"x-trace":["test"]}'}
                onChange={e => { setHeaders(e.target.value); call.reset() }} /></label>
            <button disabled={!method}>Send gRPC request</button>
        </fieldset>
        <details onToggle={e => setShowCommand(e.currentTarget.open)}>
            <summary>Run with grpcurl</summary>
            {showCommand && <GrpcurlCommand project={project} method={method} body={body} headers={headers} />}
        </details>
        {call.isError && <p role="alert">{isAxiosError(call.error) && typeof call.error.response?.data === 'string'
            ? call.error.response.data : call.error instanceof SyntaxError ? 'Enter valid JSON.' : 'Could not send request.'}</p>}
        {call.data && <div aria-label="gRPC result"><p role="status">gRPC status {call.data.code} {call.data.reason}</p>
            {call.data.body !== undefined && <pre>{JSON.stringify(call.data.body, null, 2)}</pre>}</div>}
    </form>
}
