import { useEffect, useRef, useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
import { useAuth } from '@/context/auth'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

type AuditEvent = {
    id: string
    occurred_at: string
    resource_type?: 'stub' | 'data_source' | 'setting' | 'rate_limit' | 'contract'
    resource_name?: string
    protocol?: 'REST' | 'gRPC'
    stub_id?: number
    stub_name?: string
    action: 'created' | 'updated' | 'deleted'
    changed_fields: string[]
    actor?: string
}

const resourceLabels = { data_source: 'CSV data source', setting: 'Project setting', rate_limit: 'Rate limit', contract: 'API contract' }
type AuditPage = { events: AuditEvent[]; next_before?: string }

function AuditDownload({ project }: { project: string }) {
    const active = useRef<AbortController | null>(null)
    const [state, setState] = useState<'idle' | 'loading' | 'error'>('idle')
    useEffect(() => () => active.current?.abort(), [])

    async function download() {
        if (active.current) return
        const controller = new AbortController()
        active.current = controller
        setState('loading')
        try {
            const { data } = await apiClient<Blob>({
                url: BASE_URL + `/projects/${project}/audit-events`,
                params: { scope: 'project', format: 'ndjson' }, responseType: 'blob', signal: controller.signal,
            })
            if (controller.signal.aborted) return
            const link = document.createElement('a')
            link.download = `project-${project}-audit.ndjson`
            link.href = URL.createObjectURL(data)
            try { link.click() }
            finally { setTimeout(() => URL.revokeObjectURL(link.href), 1000) }
            setState('idle')
        } catch {
            if (!controller.signal.aborted) setState('error')
        } finally {
            active.current = null
        }
    }
    return <>
        <button type="button" disabled={state === 'loading'} onClick={download}>
            {state === 'loading' ? 'Downloading history…' : 'Download history (NDJSON)'}
        </button>
        {state === 'error' && <p role="alert">Could not download change history. Please try again.</p>}
    </>
}

export default function StubAuditHistory({ project }: { project: string }) {
    const [open, setOpen] = useState(false)
    const { user } = useAuth()
    const history = useInfiniteQuery({
        queryKey: ['projectAudit', user?.user, project],
        enabled: open && Boolean(user),
        initialPageParam: '',
        queryFn: async ({ pageParam, signal }) => {
            const response = await apiClient<AuditPage>({
                url: BASE_URL + `/projects/${project}/audit-events`,
                params: { scope: 'project', before: pageParam || undefined }, signal,
            })
            return response.data
        },
        getNextPageParam: page => page.next_before,
    })
    const events = history.data?.pages.flatMap(page => page.events)
    return <details className="surface-card surface-card--flat project-meta-card"
        onToggle={e => setOpen(e.currentTarget.open)}>
        <summary>Project change history</summary>
        {open && <>
            <button type="button" disabled={history.isFetching} onClick={() => history.refetch()}>Refresh history</button>
            {user && <AuditDownload key={JSON.stringify([project, user.user])} project={project} />}
            {history.isPending && <p role="status">Loading changes…</p>}
            {history.isError && <p role="alert">Could not load change history.</p>}
            {events?.length === 0 && <p>No changes recorded.</p>}
            {events && events.length > 0 && <ol aria-label="Project changes">
                {events.map(event => <li key={event.id}>
                    <strong>{event.resource_name ?? event.stub_name}</strong>
                    {' · '}{event.resource_type && event.resource_type !== 'stub' ? resourceLabels[event.resource_type] : `${event.protocol} #${event.stub_id}`}
                    {' · '}{event.action}
                    {event.actor && <> by {event.actor}</>}
                    {' · '}<time dateTime={event.occurred_at}>{new Date(event.occurred_at).toLocaleString()}</time>
                    {event.changed_fields.length > 0 && <p>Changed fields: {event.changed_fields.join(', ')}</p>}
                </li>)}
            </ol>}
            {history.hasNextPage && <button type="button" disabled={history.isFetching}
                onClick={() => history.fetchNextPage()}>Load older changes</button>}
        </>}
    </details>
}
