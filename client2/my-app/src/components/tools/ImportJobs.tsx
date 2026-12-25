import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import apiClient from '@/utils/request'
import { BASE_URL } from '@/main'
import { download, problem } from './ToolDialog'

type Job = {id:string;status:'RUNNING'|'COMPLETE'|'ERROR';outcome?:{mappings?:{id:string}[];errors?:{detail:string}[]}}
type Props = {project:string;refresh:()=>Promise<void>}
export default function ImportJobs({project,refresh}:Props) {
  const root=BASE_URL+'/mock-apis/'+project
  const [file,setFile]=useState<File>()
  const [recording,setRecording]=useState(false)
  const [policy,setPolicy]=useState('')
  const [session,setSession]=useState('')
  const [rules,setRules]=useState('')
  const [busy,setBusy]=useState(false)
  const [job,setJob]=useState('')
  const [lookup,setLookup]=useState('')
  const [message,setMessage]=useState('')
  const [error,setError]=useState('')
  const status=useQuery<Job>({
    queryKey:['importJob',project,job],enabled:!!job,retry:false,refetchOnWindowFocus:false,
    queryFn:async({signal})=>{
      const {data}=await apiClient({url:root+'/jobs/'+encodeURIComponent(job),signal})
      if(data.job.status==='COMPLETE' && !signal.aborted) await refresh().catch(()=>setError('Import complete. Reload the endpoint list.'))
      return data.job
    },
    refetchInterval:q=>q.state.data?.status==='RUNNING' && !q.state.error ? 1600 : false,
  })
  const active=busy || !!job && !status.isError && (!status.data || status.data.status==='RUNNING')
  async function start(){
    if (!file || active) return
    setError(''); setMessage(''); setJob('')
    setBusy(true)
    try {
      if (file.size>20*1024*1024) throw new Error('Choose a file smaller than 20 MiB.')
      if (policy==='overwrite' && !window.confirm('Overwrite responses that match the imported requests?')) return
      if (recording) {
        const {data}=await apiClient({url:BASE_URL+'/projects/'+project+'/wiremock/recordings',method:'POST',
          params:{duplicatePolicy:policy,session:policy==='create_scenarios'?session.trim() || crypto.randomUUID():undefined},
          data:file,headers:{'Content-Type':'application/json'}})
        setMessage(data.changed+' mappings changed.')
        await refresh().catch(()=>setError('Recording saved. Reload the endpoint list.'))
      } else {
        const list=rules.trim()?JSON.parse(rules):undefined
        if (rules.trim() && !Array.isArray(list)) throw new Error('Enter a JSON array of transformation rules.')
        const data=new FormData()
        data.append('file',file)
        data.append('config',JSON.stringify({import:{duplicatePolicy:policy || undefined,syncTimeout:'PT0S',stubTemplateTransformationRules:list}}))
        const response=await apiClient({url:root+'/imports',method:'POST',data})
        setLookup(response.data.job.id)
        setJob(response.data.job.id)
      }
    } catch(err) {setError(problem(err,'Could not start import.'))}
    finally {setBusy(false)}
  }
  return <>
    <p>Import WireMock JSON or ZIP, OpenAPI, Swagger, Postman, HAR or a Mountebank HTTP service. Jobs continue after this window closes.</p>
    <fieldset disabled={active}>
      <label>Import mode<select value={recording?'recording':'job'} onChange={e=>{
        const recorded=e.target.value==='recording'; setRecording(recorded);setPolicy(recorded?'ignore':'');setError('');setMessage('')
      }}><option value="job">Background import</option><option value="recording">Apply recorded mappings</option></select></label>
      <label>Source file<input type="file" accept={recording?'.json':'.json,.zip,.har,.yaml,.yml'} onChange={e=>setFile(e.target.files?.[0])} /></label>
      <label>Duplicate requests<select value={policy} onChange={e=>setPolicy(e.target.value)}>
        {!recording && <option value="">Use original mapping IDs</option>}
        <option value="ignore">Skip duplicates</option><option value="overwrite">Replace matching responses</option>
        <option value="create_new">Create higher priority stubs</option><option value="create_scenarios">Group into scenarios</option>
      </select></label>
      {recording && policy==='create_scenarios' && <label>Recording session ID<input value={session} placeholder="Leave empty to start a new session" onChange={e=>setSession(e.target.value)} /></label>}
      {!recording && <details><summary>Transform requests before import</summary>
        <label>Transformation rules (JSON array)<textarea rows={4} value={rules} onChange={e=>setRules(e.target.value)}
          placeholder={'[{"filter":{"request":{"urlPath":"/old"}},"template":{"request":{"urlPath":"/new"}}}]'} /></label>
      </details>}
      <button className="tool-primary" disabled={!file} onClick={start}>{recording?'Apply recording':'Start import'}</button>
    </fieldset>
    <div className="tool-row">
      <label>Import job ID<input value={lookup} onChange={e=>setLookup(e.target.value)} /></label>
      <button disabled={active || !/^[0-9a-f-]{36}$/i.test(lookup.trim())} onClick={()=>{
        setError('');setMessage('')
        if(job===lookup.trim()) void status.refetch()
        else setJob(lookup.trim())
      }}>Check status</button>
    </div>
    {job && <small>Job {job} · keep this ID to check later. Results expire within one hour.</small>}
    {active && <p role="status">Import in progress…</p>}
    {status.data?.status==='COMPLETE' && <><p role="status">{status.data.outcome?.mappings?.length ?? 0} mappings imported.</p>
      <button onClick={()=>download('import-'+job+'.json',status.data)}>Download result</button></>}
    {status.data?.outcome?.errors?.map((e,i)=><p key={i} role="alert">{e.detail}</p>)}
    {status.isError && <p role="alert">{problem(status.error,'Check the job ID and project.')}</p>}
    {message && <p role="status">{message}</p>}
    {error && <p role="alert">{error}</p>}
  </>
}
