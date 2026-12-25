import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { download, problem } from './ToolDialog'

type Profile = {services: Record<string, {cloud_id: number}>}
export default function EnvironmentForm() {
  const client = useQueryClient()
  const [profile,setProfile] = useState('')
  const [rows,setRows] = useState([{key:'', name:''}])
  const valid = /^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$/.test(profile)
  const duplicate = (field: 'key'|'name') => {
    const values = rows.map(row => row[field].trim()).filter(Boolean)
    return new Set(values).size !== values.length
  }
  const collision = duplicate('key') || duplicate('name')
  const create = useMutation({
    mutationFn: async () => (await apiClient<Profile>({url: BASE_URL+'/environments', method:'POST',
      data: {profile, services:Object.fromEntries(rows.map(r => [r.key.trim(),r.name.trim()]))}})).data,
    onSuccess: () => client.invalidateQueries({queryKey:['projects']}),
  })
  if (create.data) return <>
    <p role="status">Environment {profile} created.</p>
    {Object.entries(create.data.services).map(([key,service]) =>
      <a key={key} href={'/project/'+service.cloud_id}>Open {key} · #{service.cloud_id}</a>)}
    <button type="button" onClick={() => download(profile+'.json',create.data)}>Download service IDs</button>
  </>
  return <form onSubmit={e => { e.preventDefault(); if (valid && !collision && !create.isPending && rows.every(r => r.key.trim() && r.name.trim())) create.mutate() }}>
    <p>Create one project per service in a single operation. The profile is added to each project name.</p>
    <fieldset disabled={create.isPending}>
      <label>Profile name<input placeholder="staging" maxLength={100} required value={profile} onChange={e => setProfile(e.target.value)} /></label>
      {profile && !valid && <p role="alert">Start with a letter or number. Use letters, numbers, underscores and hyphens.</p>}
      {rows.map((row,i) => <div key={i} className="tool-card tool-stack">
        <div className="tool-row">
          <label>Service key<input required placeholder="orders" value={row.key} onChange={e => setRows(rows.map(r => r===row ? {...r,key:e.target.value} : r))} /></label>
          <label>Service name<input required placeholder="Orders API" value={row.name} onChange={e => setRows(rows.map(r => r===row ? {...r,name:e.target.value} : r))} /></label>
          {rows.length>1 && <button type="button" aria-label={'Remove service '+(i+1)} onClick={() => setRows(rows.filter(r => r!==row))}>Remove</button>}
        </div>
        {row.name && <small>{row.name.trim()} [{profile || 'profile'}]</small>}
      </div>)}
      {collision && <p role="alert">Each service needs a unique key and name.</p>}
      <div className="tool-row">
        <button type="button" disabled={rows.length>=100} onClick={() => setRows([...rows,{key:'',name:''}])}>Add service</button>
        <button className="tool-primary" disabled={!valid || collision || rows.some(r => !r.key.trim() || !r.name.trim())}>Create environment</button>
      </div>
    </fieldset>
    {create.isError && <p role="alert">{problem(create.error,'Check the projects list before trying again.')}</p>}
  </form>
}
