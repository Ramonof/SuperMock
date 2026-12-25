import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import apiClient from '@/utils/request'
import { BASE_URL } from '@/main'
import { download, problem } from './ToolDialog'

export default function WireProject({project,refresh}:{project?:string; refresh?:()=>Promise<void>}) {
  const [name,setName] = useState('')
  const [file,setFile] = useState<File>()
  const [snapshot,setSnapshot] = useState<{body:Blob; tag:string}>()
  const [result,setResult] = useState<{id?:number; imported?:number}>()
  const [busy,setBusy] = useState(false)
  const [error,setError] = useState('')
  const client = useQueryClient()
  const url = BASE_URL+'/projects/'+project+'/wiremock'
  async function review() {
    setBusy(true)
    setError('')
    setSnapshot(undefined)
    try {
      const res = await apiClient({url,responseType:'blob'})
      if (!res.headers.etag) throw new Error('The export has no version. Check server CORS settings.')
      setSnapshot({body:res.data,tag:res.headers.etag})
    } catch (err) { setError(problem(err,'Could not export this project.')) }
    finally { setBusy(false) }
  }
  async function submit() {
    if (busy || !file || (project ? !snapshot : !name.trim())) return
    if (project && !window.confirm('Replace all HTTP mappings in project #'+project+' with '+file.name+'?')) return
    setBusy(true)
    setError('')
    try {
      const type = file.name.toLowerCase().endsWith('.zip') ? 'application/zip' : 'application/json'
      const response = await apiClient({
        ...(project ? {url,method:'PUT'} : {url:BASE_URL+'/projects/from-wiremock',method:'POST',params:{name:name.trim()}}),
        data:file, headers:{'Content-Type':type,...(snapshot ? {'If-Match':snapshot.tag} : {})},
      })
      setResult(project ? {} : response.data)
      if (project) await refresh?.().catch(() => setError('Saved. Reload the page to refresh the list.'))
      else await client.invalidateQueries({queryKey:['projects']})
    } catch(err) {
      if (isAxiosError(err) && err.response?.status===412) {
        setSnapshot(undefined)
        setError('This project changed. Review the latest export before replacing it.')
      } else setError(problem(err,'Could not import the file.'))
    } finally { setBusy(false) }
  }
  return <>
    {result ? <div role="status">{project ? 'Project mappings replaced.' :
      <a href={'/project/'+result.id}>Open {name} · {result.imported} mappings imported</a>}</div> :
    <form onSubmit={e => {e.preventDefault(); void submit()}}>
      <fieldset disabled={busy}>
        {project ? <>
          <p>Replace the full set of HTTP mappings. Download a backup before continuing. If the project changes, the replacement will stop.</p>
          <button type="button" onClick={review}>Read current version</button>
          {snapshot && <button type="button" onClick={() => download('project-'+project+'.json',snapshot.body)}>Download current mappings</button>}
        </> : <label>New project name<input value={name} onChange={e => setName(e.target.value)} required /></label>}
        <label>WireMock export or ZIP<input type="file" accept=".json,.zip" aria-required="true" onChange={e => setFile(e.target.files?.[0])} /></label>
        <button className={project ? 'tool-danger':'tool-primary'} disabled={!file || (project ? !snapshot : !name.trim())}>
          {project ? 'Replace all mappings':'Create from file'}
        </button>
      </fieldset>
    </form>}
    {busy && <p role="status">Processing project…</p>}
    {error && <p role="alert">{error}</p>}
  </>
}
