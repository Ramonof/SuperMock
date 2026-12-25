import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { download, problem } from './ToolDialog'

type Certificate = {hasHmacSecret:boolean; rsa256PublicKey?:string; x509Certificate?:string}
type JWT = {rs256PublicKeyId:string; rs256PublicKey:string; hs256Secret?:string}

export default function SigningSettings({project}:{project:string}) {
  const root = BASE_URL+'/projects/'+project
  const url = root+'/settings/certificate'
  const certificate = useQuery<Certificate|null>({queryKey:['certificate',project],retry:false,gcTime:0,
    queryFn:async ({signal})=>{
      try { return (await apiClient({url,signal})).data.certificate ?? null }
      catch(err) { if (isAxiosError(err) && err.response?.status===404) return null; throw err }
    }})
  const [keys,setKeys] = useState<JWT>()
  const [busy,setBusy] = useState(false)
  const [message,setMessage] = useState('')
  const [error,setError] = useState('')
  const [secret,setSecret] = useState('')
  const [pem,setPem] = useState<File>()
  const [privateKey,setPrivate] = useState<File>()
  const [publicKey,setPublic] = useState<File>()
  const [reset,setReset] = useState(0)
  const hasRSA = !!(pem || privateKey || publicKey)
  const valid = hasRSA ? pem && privateKey : !!secret
  async function change(remove:boolean) {
    if (busy || (!remove && !valid)) return
    if ((remove || certificate.data) && !window.confirm((remove?'Remove':'Replace')+' all template signing material for this project?')) return
    setBusy(true); setError(''); setMessage('')
    try {
      const body = remove ? undefined : {certificate:{
        hmacSecret:secret || undefined, rsa256PrivateKey:await privateKey?.text(),
        rsa256PublicKey:await publicKey?.text(),x509Certificate:await pem?.text(),
      }}
      await apiClient({url,method:remove?'DELETE':'PUT',data:body})
      setSecret(''); setPrivate(undefined); setPublic(undefined); setPem(undefined); setReset(v=>v+1)
      setMessage(remove?'Signing settings removed.':'Signing settings saved.')
      await certificate.refetch()
    } catch(err) {setError(problem(err,'Could not change signing settings.'))}
    finally {setBusy(false)}
  }
  async function jwt(reveal:boolean) {
    if (reveal && !window.confirm('Show the test HS256 shared secret on this screen?')) return
    setBusy(true); setError(''); setMessage('')
    try {
      const {data} = await apiClient<JWT>({url:root+'/jwt-settings',params:{includeSecret:reveal}})
      setKeys({...data,hs256Secret:reveal?data.hs256Secret:undefined})
    } catch(err) {setError(problem(err,'Could not read mock JWT settings.'))}
    finally {setBusy(false)}
  }
  return <>
    <h3>Response template signing</h3>
    <p>Use test credentials only. Saving replaces every field, including any omitted key. Signing and mock JWTs use separate keys.</p>
    {certificate.isError && <p role="alert">{problem(certificate.error,'Could not load signing settings.')}</p>}
    {certificate.data===null && <p>No template signing material configured.</p>}
    {certificate.data && <div className="tool-card tool-stack">
      <p>HMAC secret {certificate.data.hasHmacSecret?'configured':'not configured'}</p>
      {certificate.data.x509Certificate && <details><summary>Public certificate and key</summary>
        <pre>{certificate.data.x509Certificate}{certificate.data.rsa256PublicKey}</pre></details>}
      <button className="tool-danger" disabled={busy} onClick={()=>change(true)}>Remove signing settings</button>
    </div>}
    <form onSubmit={e=>{e.preventDefault();void change(false)}}>
      <fieldset key={reset} disabled={busy || !certificate.isSuccess || certificate.isFetching}>
        <label>New HMAC secret<input type="password" autoComplete="new-password" value={secret} onChange={e=>setSecret(e.target.value)} /></label>
        <div className="tool-row">
          <label>X.509 certificate (PEM)<input type="file" onChange={e=>setPem(e.target.files?.[0])} /></label>
          <label>RSA private key (PEM)<input type="file" onChange={e=>setPrivate(e.target.files?.[0])} /></label>
          <label>RSA public key (optional)<input type="file" onChange={e=>setPublic(e.target.files?.[0])} /></label>
        </div>
        {hasRSA && !valid && <p>Select both the certificate and its private key.</p>}
        <button className="tool-primary" disabled={!valid}>Save signing settings</button>
      </fieldset>
    </form>
    <h3>Mock JWT verification</h3>
    <p>Loading keys initializes the project's test keys if needed.</p>
    <div className="tool-row">
      <button disabled={busy} onClick={()=>jwt(false)}>Load public key</button>
      {keys && <button onClick={()=>download('mock-public.pem',new Blob([keys.rs256PublicKey]))}>Download PEM</button>}
      {keys && <button disabled={busy} onClick={()=>keys.hs256Secret ? setKeys({...keys,hs256Secret:undefined}):jwt(true)}>{keys.hs256Secret?'Hide secret':'Reveal HS256 secret'}</button>}
    </div>
    {keys && <><p>RS256 key ID · {keys.rs256PublicKeyId}</p><pre>{keys.rs256PublicKey}</pre></>}
    {keys?.hs256Secret && <pre>{keys.hs256Secret}</pre>}
    {message && <p role="status">{message}</p>}
    {error && <p role="alert">{error}</p>}
  </>
}
