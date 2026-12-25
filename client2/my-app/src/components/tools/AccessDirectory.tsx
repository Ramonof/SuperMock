import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useAuth } from '@/context/auth'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { problem } from './ToolDialog'

type Row = {id:string|number;name:string;kind?:string;role?:string;projectId?:number;domain?:string;origin?:string}
type Member = {id:string;username:string;permissionFriendlyId:string}
type Data = {mockApis?:Row[];dataSources?:Row[];teams?:Row[];mockHosts?:Row[];meta?:{totalPages:number;total:number}}
function Members({id}:{id:string|number}) {
  const roster=useQuery<Member[]>({queryKey:['teamRoster',id],gcTime:0,retry:false,
    queryFn:async({signal})=>(await apiClient({url:BASE_URL+'/teams/'+id+'/members',signal})).data.members ?? []})
  return roster.isError?<p role="alert">{problem(roster.error,'Cannot read the team roster.')}</p>:
    <ul>{roster.data?.map(m=><li key={m.id}>{m.username} · {m.permissionFriendlyId}</li>)}
      {roster.data?.length===0 && <li>No members</li>}</ul>
}

export default function AccessDirectory({account='self'}:{account?:string}) {
  const {user}=useAuth()
  const [direct,setDirect]=useState(false)
  const [kind,setKind]=useState('apis')
  const [page,setPage]=useState(1)
  const [query,setQuery]=useState('')
  const [q,setQ]=useState('')
  const [team,setTeam]=useState<Row>()
  const [selected,setSelected]=useState<Row>()
  const organisation=kind==='directory' || kind==='hosts'
  const userID=account==='self'?user?.id:Number(account)
  const grant=team?{subjectType:'team',subjectId:team.id}:direct && userID?{subjectType:'user',subjectId:userID}:undefined
  const path=organisation?'/organisations/self/'+(kind==='hosts'?'mock-hosts':'teams'):'/users/'+account+'/'+kind
  const result=useQuery<Data>({
    queryKey:['accountResources',path,q,page,grant,user?.id],retry:false,gcTime:0,
    queryFn:async({signal})=>(await apiClient({url:BASE_URL+path,signal,
      params:kind==='hosts'?undefined:kind==='teams'?{q}:{page,limit:20,q,...grant}})).data,
  })
  const {teams,mockApis,dataSources,mockHosts,meta}=result.data ?? {}
  const rows=teams ?? mockApis ?? dataSources ?? mockHosts ?? []
  function show(value:string,subject?:Row){
    setKind(value);setDirect(false);setSelected(undefined);setTeam(subject);setPage(1);setQ('');setQuery('')
  }
  return <>
    <label>Resources<select value={kind} onChange={e=>show(e.target.value)}>
      <option value="apis">Accessible projects</option><option value="data-sources">Accessible data sources</option>
      <option value="teams">Team memberships</option>
      {account==='self' && <><option value="directory">Workspace teams</option><option value="hosts">Serving hosts</option></>}
    </select></label>
    {kind==='apis' && !team && userID!=null && <label className="tool-row">
      <input type="checkbox" checked={direct} onChange={e=>{setDirect(e.target.checked);setPage(1)}} />
      Only projects assigned directly to this user
    </label>}
    {team && <button onClick={()=>show('apis')}>Clear team filter · {team.name}</button>}
    {kind!=='hosts' && <form onSubmit={e=>{e.preventDefault();setPage(1);setQ(query.trim());setSelected(undefined)}}>
      <div className="tool-row">
        <label>Filter by name<input value={query} onChange={e=>setQuery(e.target.value)} /></label>
        <button>Search resources</button>
      </div>
    </form>}
    {result.isLoading && <p role="status">Loading resources…</p>}
    {result.isError && <p role="alert">{problem(result.error,'Could not load resources.')}</p>}
    {result.isSuccess && !rows.length && <p>No resources found.</p>}
    {rows.map(row=><div className="tool-card tool-stack" key={row.id}>
      <h3>{row.name || row.domain} · #{row.id}</h3>
      {row.domain && <p>{row.origin || row.domain}</p>}
      {row.role && <p>{row.kind} {row.role}</p>}
      {teams && <><div className="tool-row">
        <button onClick={()=>show('apis',row)}>Projects assigned to {row.name}</button>
        <button aria-expanded={selected?.id===row.id} onClick={()=>setSelected(selected?.id===row.id?undefined:row)}>Members of {row.name}</button>
      </div>{selected?.id===row.id && <Members id={row.id} />}</>}
      {mockApis && <a href={'/project/'+row.id}>Open project</a>}
      {dataSources && <p>Source project #{row.projectId}</p>}
    </div>)}
    {meta && meta.totalPages>1 && <div className="tool-row">
      <button disabled={page===1} onClick={()=>setPage(page-1)}>Previous</button>
      <span>{page} / {meta.totalPages} · {meta.total} entries</span>
      <button disabled={page>=meta.totalPages} onClick={()=>setPage(page+1)}>Next</button>
    </div>}
  </>
}
