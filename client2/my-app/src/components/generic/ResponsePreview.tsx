import { useState } from 'react'
import { LuCheck, LuCopy, LuPlay } from 'react-icons/lu'

const examples = [
  { status: '200 OK', data: { id: 'ord_1042', status: 'shipped', items: 3, total: 84.5 } },
  { status: '404 Not Found', data: { error: 'order_not_found', id: 'ord_1042', retryable: false } },
  { status: '503 Unavailable', data: { error: 'service_unavailable', retryable: true, retryAfter: 30 } },
]

export default function ResponsePreview() {
  const [selected, select] = useState(0)
  const [active, setActive] = useState(0)
  const [copied, setCopied] = useState('')
  const [runs, setRuns] = useState(0)
  const example = examples[active]
  const json = JSON.stringify(example.data, null, 2)
  async function copy() {
    try { await navigator.clipboard.writeText(json); setCopied('Copied') }
    catch { setCopied('Select the response to copy it manually.') }
  }
  return <section className="preview" aria-label="Interactive response example">
    <div className="preview-bar"><i /><i /><i /><span>orders.http</span><small>Example</small></div>
    <div className="preview-path"><b>GET</b><code>/orders/ord_1042</code>
      <button onClick={() => {setActive(selected);setRuns(n => n + 1);setCopied('')}}><LuPlay /> Run</button>
    </div>
    <div className="preview-options">Status
      {examples.map(({status},i) => <button key={status} aria-label={status} aria-pressed={selected === i} onClick={() => select(i)}>{status.slice(0,3)}</button>)}
    </div>
    <div className="preview-output" aria-live="polite">
      <div><b className={active === 0 ? '' : 'preview-error'}>{example.status}</b><span>JSON</span>
        <button onClick={copy} aria-label="Copy response">{copied === 'Copied' ? <LuCheck /> : <LuCopy />}</button></div>
      <pre key={runs}>{json.split('\n').map((line,i) => {
        const parts = line.match(/^(\s*"[^"]+")(: )(.+?)(,?)$/)
        return <span key={i}>{parts ? <><em>{parts[1]}</em>{parts[2]}<strong>{parts[3]}</strong>{parts[4]}</> : line}{'\n'}</span>
      })}</pre>
      <small>{copied || (selected !== active ? 'Run to preview the selected status.' : runs ? 'Local example · Run ' + runs : 'Change the status and run the example.')}</small>
    </div>
  </section>
}
