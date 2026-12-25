import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import apiClient from '@/utils/request'
import { BASE_URL } from '@/main'
import { download } from './ToolDialog'

export default function RecordingLookup({project}:{project:string}){
  const [name,setName]=useState('')
  const filename=name.trim()
  const valid=/^recorded-[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}\.(txt|bin)$/.test(filename)
  const file=useMutation({mutationFn:async(save:boolean)=>{
    const url=BASE_URL+'/mock-apis/'+project+'/files/'+filename
    if(save){
      const {data}=await apiClient({url,responseType:'blob'})
      download(filename,data)
      return data.size as number
    }
    return Number((await apiClient({url,method:'HEAD'})).headers['content-length'])
  }})
  return <details className="recording-options">
    <summary>Retrieve a recorded response file</summary>
    <p>Copy the bodyFileName from a saved WireMock mapping. Files are available while the mapping exists.</p>
    <label>Recorded filename<input value={name} disabled={file.isPending} onChange={e=>{setName(e.target.value);file.reset()}} placeholder="recorded-….txt" /></label>
    <button type="button" disabled={!valid || file.isPending} onClick={()=>file.mutate(false)}>Check file size</button>
    {file.isSuccess && <><p role="status">{file.data} bytes</p>
      <button type="button" onClick={()=>file.mutate(true)}>Download response file</button></>}
    {file.isError && <p role="alert">File not found or access denied.</p>}
  </details>
}
