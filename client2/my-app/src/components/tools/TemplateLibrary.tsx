import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { download, problem } from './ToolDialog'

type Entry = {slug:string; name:string}
type Plan = {revision:string; actions:Array<Entry & {action:string}>}
const root = BASE_URL+'/api-templates'

export default function TemplateLibrary() {
  const client = useQueryClient()
  const catalogue = useQuery<Entry[]>({queryKey:['api-templates','library'],retry:false,
    queryFn:async ({signal}) => (await apiClient({url:root,params:{includeBuiltins:true},signal})).data.templates ?? []})
  const [selected,setSelected] = useState('')
  const [prune,setPrune] = useState(false)
  const [file,setFile] = useState<File>()
  const [preview,setPreview] = useState<{plan:Plan; templates:unknown[]}>()
  const [busy,setBusy] = useState(false)
  const [error,setError] = useState('')
  const [published,setPublished] = useState(false)
  const reset = () => {setPreview(undefined); setPublished(false); setError('')}
  async function run(mode:'download'|'review'|'publish') {
    if (busy) return
    setError('')
    setBusy(true)
    try {
      if (mode==='download') {
        const {data} = await apiClient({url:root+'/'+encodeURIComponent(selected),responseType:'blob'})
        download(selected+'.json',data)
      } else if (mode==='review' && file) {
        reset()
        if (file.size > 64*1024*1024) throw new Error('Choose a catalogue smaller than 64 MiB.')
        const doc = JSON.parse(await file.text())
        const templates = Array.isArray(doc) ? doc : doc?.templates ?? [doc]
        if (!Array.isArray(templates) || templates.some(t=>!t?.slug || !t.name)) throw new Error('Each template needs a slug and name.')
        const {data} = await apiClient<Plan>({url:root+'/sync',method:'POST',data:{templates,dryRun:true,prune}})
        setPreview({plan:data,templates})
      } else if (mode==='publish' && preview) {
        const removed = preview.plan.actions.filter(a=>a.action==='delete').length
        if (!window.confirm('Publish the reviewed changes? '+removed+' templates will be removed.')) return
        setPreview(undefined)
        await apiClient({url:root+'/sync',method:'POST',data:{templates:preview.templates,revision:preview.plan.revision,dryRun:false,prune}})
        setPublished(true)
        setSelected('')
        await client.invalidateQueries({queryKey:['api-templates']})
      }
    } catch(err) { setError(problem(err,'Could not update the catalogue. Review the changes again.')) }
    finally {setBusy(false)}
  }
  return <fieldset disabled={busy}>
    <h3>Download a template</h3>
    <div className="tool-row">
      <label>Catalogue entry<select value={selected} onChange={e=>setSelected(e.target.value)}>
        <option value="">Choose a template</option>
        {catalogue.data?.map(t=><option key={t.slug} value={t.slug}>{t.name} · {t.slug}</option>)}
      </select></label>
      <button disabled={!selected} onClick={()=>run('download')}>Download JSON</button>
    </div>
    {catalogue.isError && <p role="alert">Could not load the catalogue.</p>}
    <h3>Publish workspace templates</h3>
    <p>Upload a template or a list of templates as JSON. For a copy of a built-in template, change its slug first. Built-in entries are read-only.</p>
    <label>Template file<input type="file" accept=".json" onChange={e=>{reset();setFile(e.target.files?.[0])}} /></label>
    <label><input type="checkbox" checked={prune} onChange={e=>{reset();setPrune(e.target.checked)}} />Remove workspace templates missing from the file</label>
    <button disabled={!file} onClick={()=>run('review')}>Preview changes</button>
    {preview && <>
      <ul>{preview.plan.actions.map(a=><li key={a.slug}><strong className={a.action==='delete'?'tool-danger':''}>{a.action}</strong> · {a.name} ({a.slug})</li>)}</ul>
      {preview.plan.actions.some(a=>['create','update','delete'].includes(a.action)) ?
        <button className="tool-primary" onClick={()=>run('publish')}>Publish changes</button> : <p>No changes to publish.</p>}
    </>}
    {published && <p role="status">Catalogue updated.</p>}
    {busy && <p role="status">Working…</p>}
    {error && <p role="alert">{error}</p>}
  </fieldset>
}
