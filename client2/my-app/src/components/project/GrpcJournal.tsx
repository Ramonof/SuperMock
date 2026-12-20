import { useRef, useState } from 'react'
import { focusSection, useShortcut } from '@/components/generic/Shortcuts'
import { useQuery } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { RecordedRequestData } from '../stub/rest/JournalCapture'

type Call = { request_id: string; path: string; created_at: string; grpc_code: number; grpc_reason?: string;
    grpc_stub_id?: number; matched: boolean; has_request_body?: boolean; has_request_fields?: boolean }

export default function GrpcJournal({ project }: { project: string }) {
    const [open, setOpen] = useState(false)
    const log = useRef<HTMLDetailsElement>(null)
    const summary = useRef<HTMLElement>(null)
    useShortcut('R', 'Go to gRPC request log', () => {
        if (log.current) log.current.open = true
        focusSection(summary.current)
    })
    const calls = useQuery<Call[]>({ queryKey: ['restRequestLogs', project, 'grpc'], enabled: open,
        queryFn: async () => (await apiClient({ url: BASE_URL + `/projects/${project}/stub-requests?protocol=grpc&limit=100` })).data })
    return <details ref={log} onToggle={e => setOpen(e.currentTarget.open)}>
        <summary ref={summary}>gRPC request log</summary>
        {open && <>
            <button type="button" disabled={calls.isFetching} onClick={() => calls.refetch()}>Refresh gRPC calls</button>
            {calls.isError && <p role="alert">Could not load gRPC calls.</p>}
            {calls.data?.length === 0 && <p>No gRPC calls recorded.</p>}
            <ul aria-label="Recorded gRPC calls">{calls.data?.map(call => <li key={call.request_id}>
                <p>{new Date(call.created_at).toLocaleString()} · {call.path} · gRPC {call.grpc_code} {call.grpc_reason}
                    {' · '}{call.matched ? `matched stub ${call.grpc_stub_id}` : 'unmatched'}</p>
                {(call.has_request_body || call.has_request_fields) &&
                    <RecordedRequestData project={project} id={call.request_id} hasFields={call.has_request_fields} />}
            </li>)}</ul>
        </>}
    </details>
}
