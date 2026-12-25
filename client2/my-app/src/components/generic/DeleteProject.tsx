import { useState } from 'react'
import apiClient from '@/utils/request'
import { BASE_URL } from '@/main'

export default function DeleteProject({ id, name, onDeleted, close }: {
  id: string; name: string; onDeleted: () => void; close: () => void
}) {
  const [typed, setTyped] = useState('')
  const [failed, setFailed] = useState(false)
  const [busy, setBusy] = useState(false)
  async function remove() {
    if (busy || !name || typed !== name) return
    setBusy(true)
    setFailed(false)
    try {
      await apiClient({ method: 'DELETE', url: BASE_URL + '/mock-apis/' + encodeURIComponent(id) })
      onDeleted()
    } catch {
      setFailed(true)
      setBusy(false)
    }
  }
  return <section className="project-editor" aria-label="Confirm project deletion">
    <p>Deleting this project removes its stubs and request history. This cannot be undone.</p>
    <label>Type {name} to confirm<input autoComplete="off" disabled={busy} value={typed} onChange={e => setTyped(e.target.value)} /></label>
    {failed && <p role="alert">Could not delete this project. Check your permissions and try again.</p>}
    <button className="delete-project" type="button" disabled={busy || !name || typed !== name} onClick={remove}>Permanently delete project</button>
    <button type="button" disabled={busy} onClick={close}>Keep project</button>
  </section>
}
