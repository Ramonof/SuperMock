import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import type { ProjectSummary } from './ProjectEditor'

export default function ServingHost({id, project}: {id: string, project: ProjectSummary}) {
    const [host, setHost] = useState(project.mockHost)
    const [busy, setBusy] = useState(false)
    const [error, setError] = useState(false)
    const client = useQueryClient()
    const hosts = project.availableMockHosts ?? []
    const missing = !hosts.some(item => item.id === project.mockHost)
    async function move() {
        setBusy(true); setError(false)
        try {
            await apiClient({ method: 'PUT', url: BASE_URL + '/mock-apis/' + id + '/host', data: { mockHost: host } })
            await client.invalidateQueries({queryKey: ['projectName', id]})
            await client.invalidateQueries({queryKey: ['projects']})
        } catch { setError(true) } finally { setBusy(false) }
    }
    return <div className="project-host-url">
        <label>Serving host <select value={host} disabled={busy} onChange={e => setHost(e.target.value)}>
            {missing && <option disabled value={project.mockHost}>Unavailable</option>}
            {hosts.map(item => <option key={item.id} value={item.id}>{item.id} · {item.domain}</option>)}
        </select></label>
        {host !== project.mockHost && <>
            <span>The current HTTP address will stop serving this project.</span>
            <button className="project-edit" type="button" disabled={busy} onClick={move}>Move API</button>
        </>}
        {error && <span role="alert">Could not move this API. Check your permissions and the host.</span>}
    </div>
}
