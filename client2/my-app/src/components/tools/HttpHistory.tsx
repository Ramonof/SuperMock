import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { MetadataFilter } from './MappingManager'
import { download,problem } from './ToolDialog'

type Request = {id:string;method?:string;url?:string;request?:{method:string;url:string};responseDefinition?:{status:number}}
type Result = {requests?:Request[];meta?:{total:number};count?:number}
export default function HttpHistory({project}:{project:string}) {
  const root=BASE_URL+'/mock-apis/'+project+'/requests'
  const client=useQueryClient()
  const [since,setSince]=useState('')
  const [limit,setLimit]=useState('100')
  const [method,setMethod]=useState('')
  const [path,setPath]=useState('')
  const [extra,setExtra]=useState('')
  const [id,setId]=useState('')
  const [metadata,setMetadata]=useState('')
  const [error,setError]=useState('')
  const [busy,setBusy]=useState(false)
  const [result,setResult]=useState<Result>()
  const [removed,setRemoved]=useState(false)
  const [review,setReview]=useState('')
  const fingerprint=JSON.stringify([method,path,extra])
  async function run(action:string,uuid?:string){
    if(busy) return
    setError('');setBusy(true)
    try {
      let suffix='', verb='GET', body:string|undefined, params, question=''
      if(action==='list') params={since:since?new Date(since).toISOString():undefined,limit:limit || undefined}
      if(action==='unmatched') suffix='/unmatched'
      if(action==='lookup' || action==='delete'){
        if(!uuid || !/^[0-9a-f-]{36}$/i.test(uuid)) throw new Error('Enter a request UUID.')
        suffix='/'+uuid
        if(action==='delete'){verb='DELETE';question='Delete request '+uuid+'?'}
      }
      if(['count','find','remove'].includes(action)){
        const fields=extra.trim()?JSON.parse(extra):{}
        if(!fields || Array.isArray(fields) || typeof fields!=='object') throw new Error('Additional conditions must be a JSON object.')
        if('method' in fields || 'urlPath' in fields) throw new Error('Use the method and path fields above.')
        body=JSON.stringify({...fields,method:method || undefined,urlPath:path || undefined})
        verb='POST'; suffix='/'+action
        if(action==='remove') question='Delete all HTTP requests currently matching these conditions, including new arrivals?'
      }
      if(action==='metadata'){
        JSON.parse(metadata)
        verb='POST'; suffix='/remove-by-metadata'; body=metadata
        question='Delete HTTP requests matching the recorded metadata '+metadata+'? This cannot be undone.'
      }
      if(action==='clear'){verb='DELETE';question='Delete the entire HTTP history for project #'+project+'? gRPC calls will remain.'}
      if(question && !window.confirm(question)) return
      setResult(undefined);setReview('')
      const {data}=await apiClient({url:root+suffix,method:verb,params,data:body,headers:body?{'Content-Type':'application/json'}:undefined})
      setRemoved(!!question)
      if(question) await client.invalidateQueries({queryKey:['restRequestLogs',project]})
      if(action==='find' && data.requests?.length) setReview(fingerprint)
      setResult(action==='lookup'?{requests:[data]}:action==='clear'||action==='delete'?{}:data)
    } catch(err){setError(problem(err,'Could not process the journal request.'))}
    finally{setBusy(false)}
  }
  return <fieldset disabled={busy}>
    <p>Browse recorded HTTP events and export matching requests. Time is entered in your local time zone.</p>
    <div className="tool-row">
      <label>Since<input type="datetime-local" value={since} onChange={e=>setSince(e.target.value)} /></label>
      <label>Maximum events<input type="number" min={0} value={limit} onChange={e=>setLimit(e.target.value)} /></label>
      <button onClick={()=>run('list')}>List events</button>
      <button onClick={()=>run('unmatched')}>All unmatched</button>
    </div>
    <div className="tool-row">
      <label>Request UUID<input value={id} onChange={e=>setId(e.target.value)} /></label>
      <button disabled={!id.trim()} onClick={()=>run('lookup',id.trim())}>Open event</button>
    </div>
    <h3>Match HTTP requests</h3>
    <div className="tool-row">
      <label>HTTP method<input placeholder="Any" value={method} onChange={e=>setMethod(e.target.value.toUpperCase())} /></label>
      <label>Exact URL path<input placeholder="/orders" value={path} onChange={e=>setPath(e.target.value)} /></label>
    </div>
    <label>Additional conditions (JSON)<textarea placeholder={'{"headers":{"X-Region":{"equalTo":"west"}}}'} value={extra} onChange={e=>setExtra(e.target.value)} /></label>
    <div className="tool-row">
      <button onClick={()=>run('count')}>Count matches</button>
      <button className="tool-primary" onClick={()=>run('find')}>Find requests</button>
      {review===fingerprint && (path || method && method!=='ANY' || extra.trim()) && <button className="tool-danger" onClick={()=>run('remove')}>Delete matching requests</button>}
    </div>
    <details><summary>Clean up HTTP history</summary>
      <div className="tool-stack">
        <p>Metadata is captured at request time. Changes to the mapping do not affect earlier snapshots.</p>
        <MetadataFilter value={metadata} change={setMetadata} />
        <div className="tool-row">
          <button disabled={!metadata.trim()} className="tool-danger" onClick={()=>run('metadata')}>Delete by recorded metadata</button>
          <button className="tool-danger" onClick={()=>run('clear')}>Clear HTTP history</button>
        </div>
      </div>
    </details>
    {busy && <p role="status">Reading journal…</p>}
    {error && <p role="alert">{error}</p>}
    {result && <>
      <p role="status">{removed?'Deletion complete. ':''}{result.count!==undefined?result.count+' matches':
        result.requests && result.requests.length+' events returned'}{result.meta && ' of '+result.meta.total}</p>
      {result.requests && <button onClick={()=>download('requests.json',result)}>Download results</button>}
      {result.requests?.map(row=><details key={row.id} className="tool-card">
        <summary>{row.request?.method ?? row.method} {row.request?.url ?? row.url} {row.responseDefinition?.status} · {row.id}</summary>
        <pre>{JSON.stringify(row,null,2)}</pre>
        {!removed && <div className="tool-row">
          {!row.request && <button onClick={()=>run('lookup',row.id)}>Inspect response</button>}
          <button className="tool-danger" onClick={()=>run('delete',row.id)}>Delete this event</button>
        </div>}
      </details>)}
    </>}
  </fieldset>
}
