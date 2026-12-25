import { useRef } from 'react'
import { LuPlus, LuX } from 'react-icons/lu'
import { NameField, readObject, replaceKey } from './MatcherFields'
import { NetworkFault } from './ResponseDelayFields'
import { Help } from './WorkspaceHelp'

type HeaderProps = {value: string; onChange: (value:string) => void}

export function ResponseHeaderRows({value, onChange}: HeaderProps) {
  const headers = readObject(value)
  if (!headers) return <p>Complete the response headers JSON to edit individual headers.</p>
  const save = (data: typeof headers) => onChange(JSON.stringify(data,null,2))
  const entries = Object.entries(headers)
  return <div className="rule-builder">
    {entries.map(([key, raw], index) => {
      const values = Array.isArray(raw) ? raw : [raw]
      const label = 'Response header ' + (index + 1)
      if (!values.length || !values.every(item => typeof item === 'string')) {
        return <p key={index}>Check {key} in response headers JSON.</p>
      }
      return <div className="rule-row" key={index}>
        <NameField label={label + ' name'} name={key} names={Object.keys(headers)} header
          change={next => save(replaceKey(headers,key,next))} />
        <div className="header-values">
          {values.map((item, i) => <div key={i}>
            <input aria-label={label + ' value ' + (i+1)} placeholder="Value" value={item} onChange={e => {
              const items = values.map((v,j) => j === i ? e.target.value : v)
              save({...headers,[key]:Array.isArray(raw) ? items : items[0]})
            }} />
            <button type="button" aria-label={'Remove ' + label + ' value ' + (i+1)} onClick={() => {
              const items = values.filter((_,j) => j !== i)
              save({...headers,[key]:items.length ? items : undefined})
            }}><LuX /></button>
          </div>)}
        </div>
        {!['content-type','content-length','transfer-encoding'].includes(key.toLowerCase()) &&
          <button type="button" aria-label={'Add another value to ' + label} title="Add another value"
            onClick={() => save({...headers,[key]:[...values,'']})}><LuPlus /></button>}
      </div>
    })}
    <div className="rule-buttons">
      <button type="button" disabled={Object.hasOwn(headers,'')} onClick={() => save({...headers,'':''})}><LuPlus />Response header</button>
    </div>
  </div>
}

type Options = {
  type: string; setType: (type:string) => void
  fault: string; setFault: (fault:string) => void
  headers: string; setHeaders: (headers:string) => void
  busy?: boolean
}

export default function ResponseOptions({type,setType,fault,setFault,headers,setHeaders,busy}: Options) {
  const direct = useRef('json')
  const mode = type === 'proxy' ? 'Proxy' : fault ? 'Fault' : 'Direct'
  const fields = readObject(headers)
  const name = Object.keys(fields ?? {}).find(k => k.toLowerCase() === 'content-type') ?? 'Content-Type'
  const mime = String(fields?.[name] ?? '').split(';')[0].trim().toLowerCase()
  const types = {'application/json':'JSON', 'application/xml':'XML', 'text/html':'HTML', 'text/plain':'Text', 'application/octet-stream':'Base64'}
  function select(next:string) {
    if (mode === next) return
    if (type !== 'proxy') direct.current = type
    setFault(next === 'Fault' ? 'EMPTY_RESPONSE' : '')
    setType(next === 'Proxy' ? 'proxy' : direct.current)
  }
  return <>
    <div className="workspace-tabs" role="group" aria-label="Response mode">
      {['Direct','Fault','Proxy'].map(next => <button key={next} type="button" aria-pressed={mode === next}
        disabled={busy} onClick={() => select(next)}>{next}</button>)}
    </div>
    {mode === 'Direct' && ['json','text','template','base64'].includes(type) &&
      <div className="response-options">
        <label>Content type
          <select value={mime} disabled={!fields} onChange={e => {
            const content = e.target.value
            setHeaders(JSON.stringify({...fields,[name]:content || undefined},null,2))
            if (content === 'application/octet-stream') setType('base64')
            else if (content && type !== 'template') setType(content === 'application/json' ? 'json' : 'text')
          }}>
            <option value="">Automatic</option>
            {mime && !Object.hasOwn(types,mime) && <option value={mime}>{mime}</option>}
            {Object.entries(types).map(([key,text]) => <option key={key} value={key}>{text}</option>)}
          </select>
        </label>
        {type !== 'base64' && <div>
          <label><input type="checkbox" checked={type === 'template'} onChange={e => {
            if (e.target.checked) direct.current = type
            setType(e.target.checked ? 'template' : mime === 'application/json' ? 'json' :
              mime || direct.current !== 'json' ? 'text' : 'json')
          }} /> Enable dynamic response templating</label> <Help topic="response" />
        </div>}
      </div>}
    {mode === 'Fault' && <NetworkFault fault={fault} setFault={setFault} />}
  </>
}
