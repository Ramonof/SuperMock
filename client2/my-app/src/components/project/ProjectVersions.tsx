import { useState } from 'react'
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { useAuth } from '@/context/auth'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

type Version = { id: string; created_at: string; baseline: boolean; change_count: number; actor?: string }
type VersionPage = { versions: Version[]; next_before?: string }
type Change = { asset: string; key: string; name: string; action: string; current_side?: 'before' | 'after'; before?: Record<string, unknown>; after?: Record<string, unknown> }
type Diff = { head: string; changes: Change[] }
const labels: Record<string, string> = { rest_stub: 'REST stub', grpc_stub: 'gRPC stub', grpc_proto: 'Protobuf definition',
    grpc_descriptor: 'gRPC descriptor', rate_limit: 'Rate limit', graphql: 'GraphQL schema', openapi: 'OpenAPI contract',
    state_settings: 'Dynamic state settings', chaos: 'Chaos settings', delay: 'Response delay', journal_settings: 'Journal settings' }
const settingsQueries: Record<string, string> = { state_settings: 'stateSettings', chaos: 'projectChaos', delay: 'projectDelay', journal_settings: 'journalSettings' }

function restoreQueryKeys(item: Change, project: string): string[][] {
    switch (item.asset) {
        case 'rest_stub': return [['getRestStubs', project], ['getStubById', project], ['restScenarios', project]]
        case 'openapi': return [['openapiContract', project]]
        case 'grpc_stub': return [['grpcStubs', project]]
        case 'grpc_proto':
        case 'grpc_descriptor': return [['grpcMethods', project]]
        case 'rate_limit': return [['restRateLimits', project], ['getRestStubs', project]]
        case 'graphql': {
            const url = BASE_URL + `/projects/${project}/graphql-schema`
            return [['graphqlSchema', project], ['graphqlRecording', url], ['graphqlGeneration', url], ['graphqlValidation', url]]
        }
        default: return settingsQueries[item.asset] ? [[settingsQueries[item.asset], project]] : []
    }
}

function display(value: unknown) {
    if (value === undefined) return '—'
    return typeof value === 'string' && value.length ? value : JSON.stringify(value, null, 2)
}

function ChangedFields({ change, latest }: { change: Change; latest: boolean }) {
    const fields = new Set([...Object.keys(change.before ?? {}), ...Object.keys(change.after ?? {})])
    return <div className="version-fields">
        {change.asset === 'grpc_descriptor' && <p>Binary descriptor sizes are shown in bytes.</p>}
        <table aria-label="Changed version fields">
            <thead><tr><th scope="col">Field</th><th scope="col">{latest ? 'Selected version' : 'Before'}</th><th scope="col">{latest ? 'Latest version' : 'After'}</th></tr></thead>
            <tbody>{Array.from(fields).filter(key => change.asset === 'grpc_descriptor' ||
                JSON.stringify(change.before?.[key]) !== JSON.stringify(change.after?.[key])).sort().map(key => <tr key={key}>
                <th scope="row">{key}</th><td><pre>{display(change.before?.[key])}</pre></td><td><pre>{display(change.after?.[key])}</pre></td>
            </tr>)}</tbody>
        </table>
    </div>
}

function RestoreError({ error }: { error: unknown }) {
    return <p role="alert">{isAxiosError(error) && error.response?.status === 409
        ? 'Restore conflicted with the current project. Refresh versions and review the differences.'
        : 'Could not restore the selected state.'}</p>
}

function RestoreAll({ url, version, diff, onRestored }: { url: string; version: string; diff: Diff; onRestored: (head: string) => void }) {
    const restore = useMutation({
        mutationFn: async () => (await apiClient<{ head: string }>({ url: url + '/' + version + '/restore',
            method: 'POST', data: { scope: 'project', head: diff.head } })).data,
        onSuccess: result => onRestored(result.head),
    })
    return <div>
        <button type="button" disabled={restore.isPending} onClick={() => {
            const count = diff.changes.length
            if (window.confirm(`Restore all ${count} changed ${count === 1 ? 'asset' : 'assets'} to version #${version}?`)) restore.mutate()
        }}>Restore all changes</button>
        {restore.isError && <RestoreError error={restore.error} />}
    </div>
}

function RestoreControls({ change, latest, url, head, onRestored }: {
    change: Change; latest: boolean; url: string; head: string; onRestored: (head: string) => void
}) {
    const restore = useMutation({
        mutationFn: async (side: 'before' | 'after') => (await apiClient<{ head: string }>({
            url: url + '/restore', method: 'POST',
            data: { asset: change.asset, key: change.key, head, side, compare: latest ? 'latest' : undefined },
        })).data,
        onSuccess: result => onRestored(result.head),
    })
    function button(side: 'before' | 'after', label: string) {
        if (change.current_side === side) return null
        const named = ['rest_stub', 'grpc_stub', 'rate_limit', 'grpc_proto'].includes(change.asset)
        const isContract = change.asset === 'graphql' || change.asset === 'openapi'
        let name = labels[change.asset]
        if (named) name = `${name} “${change.name || change.key}”`
        else if (!isContract) name = name.toLowerCase()
        let action = `Apply the displayed ${label.toLowerCase()} state to ${name}?`
        if (!change[side]) {
            if (named) action = `Delete ${name} to match the displayed ${label.toLowerCase()} state?`
            else if (isContract) action = `Remove the ${name} from this project?`
            else action = `Reset ${name} to project defaults?`
        }
        if (change.asset === 'grpc_descriptor') {
            action = change[side] ? 'Replace the current gRPC descriptor set and its package registrations with this version?'
                : 'Remove this gRPC descriptor set and its package registrations?'
        }
        return <button type="button" disabled={restore.isPending} onClick={() => {
            if (window.confirm(action)) restore.mutate(side)
        }}>Restore {label.toLowerCase()} state</button>
    }
    return <div>
        {button('before', latest ? 'Selected' : 'Before')}
        {!latest && button('after', 'After')}
        {restore.isError && <RestoreError error={restore.error} />}
    </div>
}

function VersionBrowser({ project, account }: { project: string; account: string }) {
    const url = BASE_URL + `/projects/${project}/versions`
    const queryKey = ['projectVersions', account, project]
    const client = useQueryClient()
    const [selected, setSelected] = useState('')
    const [latest, setLatest] = useState(false)
    const [item, setItem] = useState<Change | null>(null)
    const [restoredHead, setRestoredHead] = useState('')
    const history = useInfiniteQuery({
        queryKey: [...queryKey, 'list'], initialPageParam: '',
        queryFn: async ({ pageParam, signal }) => (await apiClient<VersionPage>({ url, params: { before: pageParam || undefined }, signal })).data,
        getNextPageParam: page => page.next_before,
    })
    const diffKey = [...queryKey, selected, latest]
    const params = { compare: latest ? 'latest' : undefined }
    const diff = useQuery({
        queryKey: diffKey, enabled: Boolean(selected),
        queryFn: async ({ signal }) => (await apiClient<Diff>({ url: url + '/' + selected, params, signal })).data,
    })
    const detail = useQuery({
        queryKey: [...diffKey, item?.asset, item?.key, diff.data?.head], enabled: Boolean(selected && item && diff.data),
        queryFn: async ({ signal }) => (await apiClient<Diff>({ url: url + '/' + selected,
            params: { ...params, asset: item?.asset, key: item?.key }, signal })).data,
    })
    const versions = history.data?.pages.flatMap(page => page.versions)
    const affected = item ? restoreQueryKeys(item, project) : []
    function restored(head: string, changes: Change[]) {
        setRestoredHead(head)
        setItem(null)
        const types = new Map(changes.map(change => [change.asset, change]))
        const keys = [...types.values()].flatMap(change => restoreQueryKeys(change, project))
        for (const key of [queryKey, ['projectAudit', account, project], ...keys]) {
            void client.invalidateQueries({ queryKey: key })
        }
    }
    return <>
        <button type="button" onClick={() => client.invalidateQueries({ queryKey })}>Refresh versions</button>
        {history.isPending && <p role="status">Loading versions…</p>}
        {history.isError && <p role="alert">Could not load API versions.</p>}
        {versions?.length === 0 && <p>No versions recorded yet.</p>}
        {Boolean(versions?.length) && <label>Version <select aria-label="Version" value={selected} onChange={e => { setSelected(e.target.value); setItem(null) }}>
            <option value="">Choose a version</option>
            {versions?.map(v => <option key={v.id} value={v.id}>#{v.id} · {v.baseline ? 'Initial snapshot' : new Date(v.created_at).toLocaleString()}
                {v.actor ? ' · ' + v.actor : ''} · {v.change_count} {v.change_count === 1 ? 'change' : 'changes'}</option>)}
        </select></label>}
        {history.hasNextPage && <button type="button" disabled={history.isFetchingNextPage} onClick={() => history.fetchNextPage()}>Load older versions</button>}
        {selected && <>
            <label><input type="checkbox" checked={latest} onChange={e => { setLatest(e.target.checked); setItem(null) }} /> Compare with latest</label>
            {diff.isPending && <p role="status">Loading changes…</p>}
            {diff.isError && <p role="alert">Could not load version changes.</p>}
            {diff.data?.changes.length === 0 && <p>No differences.</p>}
            {latest && diff.data && diff.data.changes.length > 0 && <RestoreAll key={JSON.stringify([selected,diff.data.head])}
                url={url} version={selected} diff={diff.data} onRestored={head => restored(head, diff.data.changes)} />}
            {!!diff.data?.changes.length && <ul aria-label="Version changes">{diff.data.changes.map(c =>
                <li key={JSON.stringify([c.asset, c.key])}><button type="button" onClick={() => setItem(c)}>
                    {labels[c.asset] ?? c.asset}{c.name ? ' · ' + c.name : c.key === 'project' ? '' : ' #' + c.key} · {c.action}
                </button></li>)}</ul>}
            {item && detail.isPending && <p role="status">Loading fields…</p>}
            {item && detail.isError && <p role="alert">Could not load version fields.</p>}
            {item && detail.data?.changes[0] && <>
                <ChangedFields change={detail.data.changes[0]} latest={latest} />
                {affected.length > 0 && <RestoreControls key={JSON.stringify([selected, latest, item.asset, item.key, detail.data.head])}
                    change={detail.data.changes[0]} latest={latest} url={url + '/' + selected} head={detail.data.head}
                    onRestored={head => restored(head, [item])} />}
            </>}
        </>}
        {restoredHead && <p role="status">Restore completed at version #{restoredHead}.</p>}
    </>
}

export default function ProjectVersions({ project, expanded = false }: { project: string; expanded?: boolean }) {
    const [open, setOpen] = useState(expanded)
    const { user } = useAuth()
    return <details open={open} className="surface-card surface-card--flat project-meta-card project-versions" onToggle={e => setOpen(e.currentTarget.open)}>
        <summary>API versions</summary>
        {open && user && <VersionBrowser key={JSON.stringify([project, user.user])} project={project} account={user.user} />}
    </details>
}
