import { useId, useMemo, useState, type ReactNode } from 'react'
import { LuWandSparkles } from 'react-icons/lu'
import { beautify, highlights } from './stubCode'
import { Help } from './WorkspaceHelp'
import './codeField.css'

export type CodeProps = {
  label: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
  hint?: string
  disabled?: boolean
  templates?: boolean
  large?: boolean
}

function colourText(value: string) {
  const nodes: ReactNode[] = []
  let start = 0
  for (const {from, to, kind} of highlights(value)) {
    if (from > start) nodes.push(value.slice(start, from))
    nodes.push(<span key={from} className={'syntax-' + kind}>{value.slice(from, to)}</span>)
    start = to
  }
  nodes.push(value.slice(start))
  return nodes
}

export function CodeField({label, value, onChange, placeholder, hint, disabled, templates, large, children}: CodeProps & {children?: ReactNode}) {
  const id = useId()
  const [notice, setNotice] = useState<{value:string; message:string; error?:boolean}>()
  const coloured = useMemo(() => children ? null : colourText(value), [value, !!children])
  function format() {
    try {
      const next = beautify(value, templates)
      if (next !== value) onChange(next)
      setNotice({value:next, message:next === value ? 'Already formatted.' : 'Formatted.'})
    } catch {
      setNotice({value, error:true, message:templates
        ? 'Only JSON and JSON templates can be formatted. Text left unchanged.'
        : 'Invalid JSON. Fix the syntax and try again.'})
    }
  }
  return <div className={'code-field' + (large ? ' code-field--large' : '')}>
    <div className="code-field__bar">
      {children ? <span>{label}</span> : <label htmlFor={id}>{label}</label>}
      <button type="button" disabled={disabled || !value.trim()} title={'Beautify ' + label} onClick={format}>
        <LuWandSparkles aria-hidden /> Beautify
      </button>
    </div>
    {hint && <p id={id + '-hint'}>{hint}</p>}
    {children ?? <div className="code-field__surface">
      <pre aria-hidden="true">{coloured}{'\u200b'}</pre>
      <textarea id={id} aria-describedby={hint ? id + '-hint' : undefined} spellCheck={false}
        autoCapitalize="off" autoComplete="off" disabled={disabled} placeholder={placeholder}
        value={value} onChange={e => {setNotice(undefined); onChange(e.target.value)}} />
    </div>}
    {notice && notice.value === value && <p role={notice.error ? 'alert' : 'status'}>{notice.message}</p>}
  </div>
}

export function RequestConditions({value, onChange}: Pick<CodeProps, 'value' | 'onChange'>) {
  let count: number | undefined
  try {
    const data = JSON.parse(value || '{}')
    if (data && typeof data === 'object' && !Array.isArray(data)) count = Object.keys(data).length
  } catch { /* Keep the draft editable while typing. */ }
  return <details className="request-conditions">
    <summary>Request conditions <span>{count === undefined ? 'Invalid JSON' : count ? count + ' configured' : 'Optional'}</span></summary>
    <dl>
      <dt>URL &amp; fields</dt><dd>pathParameters, queryParameters, formParameters</dd>
      <dt>Client</dt><dd>headers, cookies, clientIp</dd>
      <dt>Body</dt><dd>bodyPatterns, multipartPatterns, graphqlQuery</dd>
      <dt>State <Help topic="variables" /></dt><dd>scenario, stateMatchers, stateOperations (SET_VARIABLE)</dd>
    </dl>
    <CodeField label="Request conditions JSON" large value={value} onChange={onChange}
      placeholder='{"headers":{"X-Mode":{"equalTo":"preview"}}}' />
  </details>
}
