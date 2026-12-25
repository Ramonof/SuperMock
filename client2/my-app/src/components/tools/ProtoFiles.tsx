import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import apiClient from '@/utils/request'
import { BASE_URL } from '@/main'
import { download,problem } from './ToolDialog'

export default function ProtoFiles({project}:{project:string}){
  const client=useQueryClient()
  const root=BASE_URL+'/projects/'+project+'/grpc/'
  const [file,setFile]=useState<File>()
  const [busy,setBusy]=useState(false)
  const [error,setError]=useState('')
  const [message,setMessage]=useState('')
  async function run(upload:boolean){
    setBusy(true);setMessage('');setError('')
    try{
      if(upload && file){
        if(file.size>10*1024*1024) throw new Error('Choose a .proto file up to 10 MiB.')
        const data=new FormData()
        data.append('proto',file)
        await apiClient({url:root+'upload-proto',method:'POST',data})
        setMessage('Protobuf package added.')
        await client.invalidateQueries({queryKey:['grpcMethods',project]})
      } else if (!upload){
        const result=await apiClient({url:root+'descriptor-set',responseType:'blob'})
        if(result.status===204) setMessage('No schemas have been uploaded.')
        else download('project-'+project+'.dsc',result.data)
      }
    } catch(err){setError(problem(err,'Could not process project schemas. Check imported dependencies.'))}
    finally{setBusy(false)}
  }
  return <fieldset className="tool-stack" disabled={busy}>
    <label>Protobuf source file<input type="file" accept=".proto" onChange={e=>setFile(e.target.files?.[0])} /></label>
    <small>Use a new package name. Upload a descriptor set instead for a file with external imports.</small>
    <div className="tool-row">
      <button className="tool-primary" disabled={!file} onClick={()=>run(true)}>Add .proto package</button>
      <button onClick={()=>run(false)}>Download project descriptor set</button>
    </div>
    {message && <p role="status">{message}</p>}
    {error && <p role="alert">{error}</p>}
  </fieldset>
}
