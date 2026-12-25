import { useState } from 'react'
import { LuCheck, LuCopy, LuPlay } from 'react-icons/lu'
import './responsePreview.css'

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
    try { await navigator.clipboard.writeText(json); setCopied('Скопировано') }
    catch { setCopied('Выделите ответ и скопируйте его вручную.') }
  }

  function run() {
    setActive(selected)
    setRuns(n => n + 1)
    setCopied('')
  }

  return <section className="response-preview" aria-label="Пример ответа API">
    <div className="preview-path">
      <b>GET</b><code>/orders/ord_1042</code>
      <button type="button" onClick={run}><LuPlay /> Запустить</button>
    </div>
    <div className="preview-options" role="group" aria-label="Код ответа">
      Код ответа
      {examples.map(({status}, i) =>
        <button type="button" key={status} aria-label={status} aria-pressed={selected === i}
          onClick={() => { select(i); setCopied('') }}>{status.slice(0, 3)}</button>)}
    </div>
    <div className="preview-output" aria-live="polite">
      <div>
        <b className={active === 0 ? '' : 'preview-error'}>{example.status}</b>
        <span>JSON</span>
        <button type="button" onClick={copy} aria-label="Копировать ответ">
          {copied === 'Скопировано' ? <LuCheck /> : <LuCopy />}
        </button>
      </div>
      <pre key={runs}>{json.split('\n').map((line, i) => {
        const parts = line.match(/^(\s*"[^"]+")(: )(.+?)(,?)$/)
        return <span key={i}>{parts ? <><em>{parts[1]}</em>{parts[2]}<strong>{parts[3]}</strong>{parts[4]}</> : line}{'\n'}</span>
      })}</pre>
      <small>{copied || (selected !== active ? 'Нажмите «Запустить», чтобы увидеть новый ответ.'
        : runs ? 'Локальный пример · Запуск ' + runs : 'Выберите код ответа и нажмите «Запустить».')}</small>
    </div>
  </section>
}
