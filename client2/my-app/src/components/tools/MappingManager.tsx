import MappingFields from './MappingFields'
import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { download,problem } from './ToolDialog'

type Rule = {id:string;name?:string;request:{method?:string;url?:string;urlPath?:string};response?:{status?:number};persistent?:boolean}
type Page = {mappings:Rule[];meta:{total:number}}
const jsonHeaders={'Content-Type':'application/json'}

export function MetadataFilter({value,change}:{value:string;change:(v:string)=>void}) {
  const [mode,setMode]=useState('path')
  const [path,setPath]=useState('')
  const [text,setText]=useState('')
  function update(next:string,key:string,match:string){
    setMode(next); setPath(key); setText(match)
    change(next==='missing'?'{"absent":true}':next==='path' && key.trim() ?
      JSON.stringify({matchesJsonPath:match?{expression:key.trim(),equalTo:match}:key.trim()}):'')
  }
  return <>
    <div className="tool-row">
      <label>Metadata match<select value={mode} onChange={e=>update(e.target.value,path,text)}>
        <option value="path">JSONPath</option><option value="missing">No metadata</option><option value="custom">Custom matcher</option>
      </select></label>
      {mode==='path' && <>
        <label>Metadata path<input placeholder="$.suite" value={path} onChange={e=>update(mode,e.target.value,text)} /></label>
        <label>Value equals<input placeholder="Any value" value={text} onChange={e=>update(mode,path,e.target.value)} /></label>
      </>}
    </div>
    {mode==='custom' && <label>Metadata matcher (JSON)<textarea value={value} onChange={e=>change(e.target.value)} /></label>}
  </>
}

export default function MappingManager({project,refresh}:{project:string;refresh:()=>Promise<void>}) {
  const [scope,setScope]=useState('mock-apis')
  const url=BASE_URL+'/'+scope+'/'+project+'/mappings'
  const [result,setResult]=useState<Page>()
  const [offset,setOffset]=useState(0)
  const [selected,setSelected]=useState<string[]>([])
  const [filter,setFilter]=useState('')
  const [search,setSearch]=useState('')
  const [lookup,setLookup]=useState('')
  const [draft,setDraft]=useState<{id:string;body:string}>()
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState('')
  const [message,setMessage]=useState('')
  const [file,setFile]=useState<File>()
  const [prune,setPrune]=useState(false)
  const [overwrite,setOverwrite]=useState(false)
  const client=useQueryClient()
  const size=20
  function clear(){setResult(undefined);setSelected([]);setSearch('');setDraft(undefined)}
  async function run(action:()=>Promise<void>){
    setBusy(true);setError('');setMessage('')
    try {await action()} catch(err){setError(problem(err,'Could not complete this action.'))}
    finally {setBusy(false)}
  }
  async function read(start:number,match=''){
    if (match) JSON.parse(match)
    const {data}=await apiClient<Page>(match?
      {url:url+'/find-by-metadata',method:'POST',data:match,headers:jsonHeaders}:
      {url,params:{limit:size,offset:start}})
    setSearch(match);setSelected([]);setResult(data);setOffset(start)
  }
  async function edit(id:string){
    if (!/^(?:[0-9]+|[0-9a-f-]{36})$/i.test(id)) throw new Error('Enter a valid mapping ID.')
    const {data}=await apiClient<string>({url:url+'/'+id,responseType:'text',transformResponse:[body=>body]})
    setDraft({id,body:data})
  }
  async function save(path:string,method:string,question:string,data?:unknown){
    if (question && !window.confirm(question)) return
    await apiClient({url:url+path,method,data,headers:typeof data==='string'?jsonHeaders:undefined})
    clear();setLookup('');setMessage('Mappings updated.')
    await client.invalidateQueries({queryKey:['getRestStubs',project]})
    await refresh().catch(()=>setError('Changes saved. Reload the endpoint list.'))
  }
  async function batch(){
    if (!file) return
    const text=await file.text()
    const source=JSON.parse(text)
    if (!Array.isArray(source?.mappings) || (prune && !source.mappings.length)) throw new Error('Choose a mappings export with entries.')
    if (source.importOptions || Object.keys(source).some(k=>k!=='mappings' && k!=='meta')) throw new Error('Use an export with only mappings and optional meta.')
    const options={duplicatePolicy:overwrite?'OVERWRITE':'IGNORE',deleteAllNotInImport:prune}
    // Preserve exact numeric values in imported matchers and response bodies.
    const payload=text.trim().slice(0,-1)+',"importOptions":'+JSON.stringify(options)+'}'
    await save('/import','POST','Import '+source.mappings.length+' mappings? '+(prune?'Other mappings will be deleted.':''),payload)
  }
  return <fieldset disabled={busy}>
    <p>Work with HTTP stubs in WireMock format. Native sequences and scripts may require the regular endpoint editor.</p>
    <div className="tool-row">
      <label>Mapping identifiers<select value={scope} onChange={e=>{setScope(e.target.value);clear();setLookup('')}}>
        <option value="mock-apis">UUID</option><option value="projects">Local ID</option>
      </select></label>
      <button onClick={()=>run(()=>read(0))}>List mappings</button>
      <button className="tool-primary" onClick={()=>setDraft({id:'',body:JSON.stringify({name:'Example',persistent:true,request:{method:'GET',urlPath:'/example'},response:{status:200,body:'Hello'}},null,2)})}>New mapping</button>
    </div>
    <div className="tool-row">
      <label>Mapping ID<input value={lookup} onChange={e=>setLookup(e.target.value)} /></label>
      <button disabled={!lookup.trim()} onClick={()=>run(()=>edit(lookup.trim()))}>Open by ID</button>
    </div>
    <details><summary>Search by metadata</summary>
      <div className="tool-stack">
        <MetadataFilter value={filter} change={v=>{setFilter(v);setResult(undefined)}} />
        <button disabled={!filter.trim()} onClick={()=>run(()=>read(0,filter))}>Find mappings</button>
      </div>
    </details>
    {result && <>
      <h3>{result.meta.total} matching mappings</h3>
      {(result.mappings??[]).map(row=><div key={row.id} className="tool-row tool-card">
        <label><input type="checkbox" checked={selected.includes(row.id)} onChange={e=>setSelected(e.target.checked?[...selected,row.id]:selected.filter(id=>id!==row.id))} />
          {row.name || row.id} · {row.request?.method} {row.request?.urlPath || row.request?.url} {row.persistent===false?' · temporary':''}</label>
        <button onClick={()=>run(()=>edit(row.id))}>Edit {row.name || row.id}</button>
      </div>)}
      <div className="tool-row">
        {!search && offset>0 && <button onClick={()=>run(()=>read(offset-size))}>Previous mappings</button>}
        {!search && offset+size<result.meta.total && <button onClick={()=>run(()=>read(offset+size))}>Next mappings</button>}
        <button disabled={!selected.length} className="tool-danger" onClick={()=>run(()=>save('/remove','POST','Remove '+selected.length+' selected mappings?',{mappings:selected.map(id=>({id}))}))}>Delete selected ({selected.length})</button>
        {search && result.meta.total>0 && <button className="tool-danger" onClick={()=>run(()=>save('/remove-by-metadata','POST','Delete all mappings matching this metadata now, including new matches?',search))}>Delete by metadata</button>}
      </div>
    </>}
    {draft && <div className="tool-card tool-stack">
      <h3>{draft.id?'Edit mapping '+draft.id:'Create a mapping'}</h3>
      <p>Saving replaces the entire rule. Use the JSON editor for additional matchers, metadata and transformations.</p>
      <MappingFields body={draft.body} change={body=>setDraft({...draft,body})} />
      <label>WireMock mapping (JSON)<textarea rows={13} spellCheck={false} value={draft.body} onChange={e=>setDraft({...draft,body:e.target.value})} /></label>
      <div className="tool-row">
        <button className="tool-primary" onClick={()=>run(async()=>{
          const doc=JSON.parse(draft.body)
          if (!doc?.request || !doc.response) throw new Error('Include a request and response.')
          await save(draft.id?'/'+draft.id:'',draft.id?'PUT':'POST',draft.id?'Replace this mapping?':'',draft.body)
        })}>Save mapping</button>
        <button onClick={()=>download('mapping.json',new Blob([draft.body]))}>Download mapping</button>
        <button onClick={()=>setDraft(undefined)}>Cancel edit</button>
        {draft.id && <button className="tool-danger" onClick={()=>run(()=>save('/'+draft.id,'DELETE','Delete this mapping?'))}>Delete mapping</button>}
      </div>
    </div>}
    <details><summary>Merge a mappings export</summary>
      <div className="tool-stack">
        <label>Mappings file<input type="file" accept=".json" onChange={e=>setFile(e.target.files?.[0])} /></label>
        <label><input type="checkbox" checked={overwrite} onChange={e=>setOverwrite(e.target.checked)} />Overwrite matching IDs</label>
        <label><input type="checkbox" checked={prune} onChange={e=>setPrune(e.target.checked)} />Delete mappings absent from this file</label>
        <button disabled={!file} onClick={()=>run(batch)}>Merge mappings</button>
      </div>
    </details>
    <div className="tool-row">
      <button onClick={()=>run(()=>save('/save','POST','Make all active temporary mappings permanent?'))}>Keep temporary mappings</button>
      <button onClick={()=>run(()=>save('/reset','POST','Discard temporary changes and restore saved mappings?'))}>Reset temporary mappings</button>
    </div>
    {busy && <p role="status">Updating…</p>}
    {message && <p role="status">{message}</p>}
    {error && <p role="alert">{error}</p>}
  </fieldset>
}
