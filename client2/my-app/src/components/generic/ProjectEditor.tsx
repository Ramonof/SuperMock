import { useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import './projectEditor.css'
import DeleteProject from './DeleteProject'

export type ProjectSummary = {
  name: string
  description?: string
  hostname?: string
  host?: string
  baseUrl?: string
  mockHost?: string
  availableMockHosts?: {id: string, domain: string, origin?: string}[]
  role?: 'admin' | 'read' | 'write'
}

export default function ProjectEditor({ id, project, inline }: { inline?: boolean; id: string; project: ProjectSummary }) {
  const [draft, setDraft] = useState<ProjectSummary | null>(null)
  const [revision, setRevision] = useState(0)
  if (inline) return <EditForm key={revision} id={id} initial={project} close={() => setRevision(v => v + 1)} />
  if (!draft) return <button type="button" className="project-edit" onClick={() => setDraft(project)}>Edit project</button>
  return <EditForm id={id} initial={draft} close={() => setDraft(null)} />
}

function EditForm({ id, initial, close }: { id: string; initial: ProjectSummary; close: () => void }) {
  const client = useQueryClient()
  const [deleting, setDeleting] = useState(false)
  const [name, setName] = useState(initial.name)
  const [description, setDescription] = useState(initial.description ?? '')
  const [hostname, setHostname] = useState(initial.hostname ?? '')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const label = hostname.trim().toLowerCase()
  const validHost = !label || /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label)
  const validDescription = Array.from(description).length <= 4096
  const patch: Partial<Pick<ProjectSummary, 'name' | 'hostname' | 'description'>> = {}
  if (name.trim() !== initial.name) patch.name = name.trim()
  if (label !== (initial.hostname ?? '')) patch.hostname = label
  if (description !== (initial.description ?? '')) patch.description = description
  const canSave = name.trim() && validHost && validDescription && Object.keys(patch).length > 0

  async function save(event: FormEvent) {
    event.preventDefault()
    if (!canSave || busy) return
    if (patch.hostname !== undefined && initial.host &&
        !window.confirm('Release ' + initial.host + '? Another project may claim this address.')) return
    setBusy(true)
    setError('')
    try {
      const response = await apiClient({ method: 'PUT', url: BASE_URL + '/mock-apis/' + id, data: { mockApi: patch } })
      const updated = response.data.mockApi
      if (updated?.id !== id || !updated.name) throw new Error('Invalid project response')
      await client.cancelQueries({ queryKey: ['projectName', id] })
      client.setQueryData(['projectName', id], updated)
      await client.cancelQueries({ queryKey: ['projects'] })
      void client.invalidateQueries({ queryKey: ['projects'] })
      close()
    } catch (reason) {
      const status = isAxiosError(reason) && reason.response?.status
      setError(status === 409 ? 'That project name or subdomain is in use. Choose another.' :
        status === 403 ? 'Only an administrator can edit this project.' : 'Could not save project changes. Please try again.')
    } finally {
      setBusy(false)
    }
  }

  if (deleting) return <DeleteProject id={id} name={initial.name} close={() => setDeleting(false)}
    onDeleted={() => window.location.assign('/projects')} />
  return <form className="project-editor" onSubmit={save} aria-label="Edit project">
    <fieldset disabled={busy}>
      <label>Project name<input value={name} required onChange={event => setName(event.target.value)} /></label>
      <label>Subdomain<input value={hostname} aria-invalid={!validHost} onChange={event => setHostname(event.target.value)} /></label>
      {!validHost ? <p role="alert">Use up to 63 letters, digits or internal hyphens.</p> :
        initial.host && <p>Clear the subdomain to release {initial.host}.</p>}
      <label>Description<textarea rows={3} value={description} aria-invalid={!validDescription}
        onChange={event => setDescription(event.target.value)} /></label>
      {!validDescription && <p role="alert">Use up to 4096 characters.</p>}
      {error && <p role="alert">{error}</p>}
      <div>
        <button type="submit" disabled={!canSave}>{busy ? 'Saving…' : 'Save changes'}</button>
        <button type="button" onClick={close}>Cancel</button>
        <button className="delete-project" type="button" onClick={() => setDeleting(true)}>Delete project</button>
      </div>
    </fieldset>
  </form>
}
