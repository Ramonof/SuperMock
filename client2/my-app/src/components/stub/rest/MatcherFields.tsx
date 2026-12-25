import { useState } from 'react'
import { LuPlus, LuX } from 'react-icons/lu'
import { CodeField } from './CodeField'
import ExpressionMatcherField from './ExpressionMatcherField'
import { Help } from './WorkspaceHelp'
import './matcherFields.css'

type Rules = Record<string, unknown>
type Props = {value: string; onChange: (value: string) => void}
const groups = {
  queryParameters: 'Query param', headers: 'Header', cookies: 'Cookie',
  bodyPatterns: 'Body', formParameters: 'Form parameter', pathParameters: 'Path parameter',
}
type Group = keyof typeof groups
const textOperators = {
  equalTo: 'equals', contains: 'contains', matches: 'matches regex',
  doesNotMatch: 'does not match regex', doesNotContain: 'does not contain', absent: 'is absent',
}
const bodyOperators = {
  ...textOperators, equalToJson: 'equals JSON', matchesJsonPath: 'matches JSONPath',
  equalToXml: 'equals XML', matchesXPath: 'matches XPath', binaryEqualTo: 'equals Base64',
}

function object(value: unknown): value is Rules {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}

export function readObject(value: string): Rules | undefined {
  try {
    const parsed: unknown = JSON.parse(value.trim() || '{}')
    if (object(parsed)) return parsed
  } catch { /* Partial input belongs to the JSON editor. */ }
}

// Keep the row's position and preserve unrelated advanced matchers verbatim.
export function replaceKey(data: Rules, key: string, name: string) {
  return Object.fromEntries(Object.entries(data).map(([k, value]) => [k === key ? name : k, value]))
}

export function NameField({name, names, label, change, header}: {
  name: string; names: string[]; label: string; change: (name: string) => void; header?: boolean
}) {
  const [conflict, setConflict] = useState<string>()
  return <input aria-label={label} placeholder="Name" required value={conflict ?? name}
    onChange={e => {
      const next = e.target.value
      const duplicate = names.some(key => key !== name && (header ? key.toLowerCase() === next.toLowerCase() : key === next))
      e.target.setCustomValidity(duplicate ? 'This name already exists.' : '')
      setConflict(duplicate ? next : undefined)
      if (!duplicate) change(next)
    }} />
}

function Predicate({rule, body, label, change}: {rule: unknown; body: boolean; label: string; change: (rule: Rules) => void}) {
  const negated = object(rule) && Object.keys(rule).length === 1 && object(rule.not)
  const matcher = negated && object(rule) ? rule.not : rule
  const options = body ? bodyOperators : textOperators
  const entries = object(matcher) ? Object.entries(matcher) : []
  const [op, value] = entries[0] ?? []
  if (entries.length !== 1 || !Object.hasOwn(options, op) ||
      !(op === 'absent' ? value === true : op === 'equalToJson' || typeof value === 'string')) {
    return <small>Advanced matcher · edit in Request conditions JSON</small>
  }
  const text = typeof value === 'string' ? value : op === 'absent' ? '' : JSON.stringify(value)
  const update = (next: Rules) => change(negated ? {not: next} : next)
  return <>
    <label className="rule-not"><input type="checkbox" aria-label={'Negate ' + label} checked={negated}
      onChange={() => change(negated ? matcher as Rules : {not: matcher})} /> NOT</label>
    <select aria-label={label + ' operator'} value={op} onChange={e => {
      const next = e.target.value
      update({[next]: next === 'absent' ? true : text})
    }}>
      {Object.entries(options).map(([key, title]) => <option key={key} value={key}>{title}</option>)}
    </select>
    {op !== 'absent' && (op === 'equalToJson' ?
      <CodeField label={label + ' value'} value={text} onChange={next => update({[op]:next})} /> :
      <input aria-label={label + ' value'} placeholder="Value" value={text} onChange={e => update({[op]:e.target.value})} />)}
  </>
}

export default function MatcherFields({value, onChange, template}: Props & {template: boolean}) {
  const [expression, setExpression] = useState(false)
  const rules = readObject(value)
  if (!rules) return <p>Complete the request conditions JSON to edit individual matchers.</p>
  function set(key: Group, data: Rules | unknown[]) {
    const next = {...rules}
    if (!Object.keys(data).length) delete next[key]
    else next[key] = data
    onChange(JSON.stringify(next, null, 2))
  }
  const keys = Object.keys(groups) as Group[]
  return <div className="rule-builder">
    {keys.map(key => {
      const data = rules[key]
      const body = key === 'bodyPatterns'
      if (!data) return null
      if (body ? !Array.isArray(data) : !object(data)) return <p key={key}>Edit {key} in Request conditions JSON.</p>
      return <fieldset key={key}>
        <legend>{groups[key]}</legend>
        {Object.entries(data).map(([name, rule], index) => {
          const label = groups[key] + ' ' + (index + 1)
          return <div className="rule-row" key={index}>
            {object(data) && <NameField label={label + ' name'} name={name} names={Object.keys(data)} header={key === 'headers'}
              change={next => set(key, replaceKey(data, name, next))} />}
            <Predicate label={label} rule={rule} body={body} change={next =>
              set(key, Array.isArray(data) ? data.map((old,i) => i === index ? next : old) : {...data as Rules, [name]:next})} />
            <button type="button" aria-label={'Remove ' + label} onClick={() => {
              if (Array.isArray(data)) set(key, data.filter((_,i) => i !== index))
              else { const next = {...data as Rules}; delete next[name]; set(key, next) }
            }}><LuX /></button>
          </div>
        })}
      </fieldset>
    })}
    <div className="rule-buttons">
      {keys.map(key => {
        const data = rules[key]
        const body = key === 'bodyPatterns'
        const needsTemplate = key === 'pathParameters' && !template
        return <button key={key} type="button" title={needsTemplate ? 'Choose Path template with parameter matchers first' : undefined}
          disabled={needsTemplate || (data !== undefined && (body ? !Array.isArray(data) : !object(data) || Object.hasOwn(data,'')))}
          onClick={() => set(key, body ? [...Array.isArray(data) ? data : [], {contains:''}] : {...data as Rules, '': {equalTo:''}})}>
          <LuPlus />{groups[key]}
        </button>
      })}
      <button type="button" disabled={expression || !!rules.expression} onClick={() => setExpression(true)}><LuPlus />Expression matcher</button>
    </div>
    {(expression || !!rules.expression) && <div>
      <ExpressionMatcherField conditions={value} onChange={onChange} />
      <button type="button" onClick={() => {
        const next = {...rules}
        delete next.expression
        onChange(JSON.stringify(next,null,2))
        setExpression(false)
      }}>Remove expression</button>
    </div>}
    <ScenarioFields value={value} onChange={onChange} />
  </div>
}

function ScenarioFields({value, onChange}: Props) {
  const rules = readObject(value)!
  const state = rules.scenario
  const [editing, setEditing] = useState(false)
  if (state && !object(state)) return null
  const scenario = object(state) ? state : {}
  return <details open={editing || !!state} onToggle={e => setEditing(e.currentTarget.open)}>
    <summary>State <Help topic="scenarios" /></summary>
    <p>Use a named scenario to share state across requests. Configure keyed state in the JSON editor.</p>
    {(['name','requiredState','newState'] as const).map((field,i) =>
      <label key={field}>{['Scenario name','Required state','Next state'][i]}
        <input value={String(scenario[field] ?? '')} placeholder={i === 1 ? 'Started' : undefined}
          required={field === 'name' && !!state}
          onChange={e => {
            const data = {...scenario}
            if (e.target.value) data[field] = e.target.value
            else delete data[field]
            onChange(JSON.stringify({...rules,scenario:Object.keys(data).length ? data : undefined},null,2))
          }} />
      </label>)}
    {!!state && <button type="button" onClick={() => onChange(JSON.stringify({...rules,scenario:undefined},null,2))}>Remove scenario</button>}
  </details>
}

export function StubDescription({value, onChange}: Props) {
  const rules = readObject(value)
  const [expanded, setExpanded] = useState(false)
  if (!rules || (rules.metadata !== undefined && !object(rules.metadata))) return null
  const metadata = object(rules.metadata) ? rules.metadata : {}
  if (metadata.description !== undefined && typeof metadata.description !== 'string') return null
  const text = metadata.description ?? ''
  if (!expanded && !text) return <div className="rule-buttons">
    <button type="button" onClick={() => setExpanded(true)}><LuPlus />Add description</button>
  </div>
  function update(description:string) {
    const next = {...metadata}
    if (description) next.description = description
    else delete next.description
    onChange(JSON.stringify({...rules,metadata:Object.keys(next).length ? next : undefined},null,2))
  }
  return <div className="stub-description">
    <label>Stub description<textarea rows={2} value={text}
      onChange={e => {setExpanded(true); update(e.target.value)}} /></label>
    <button type="button" aria-label="Remove description" onClick={() => {setExpanded(false); update('')}}><LuX /></button>
  </div>
}
