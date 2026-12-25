import { useRef, useState, type ReactNode } from 'react'
import type { RequestLog } from './RestStubList'
import { LuX } from 'react-icons/lu'
import './requestTable.css'

type Props = {
  entries: RequestLog[]
  names: ReadonlyMap<number, string>
  details: (entry: RequestLog) => ReactNode
}

function status(entry: RequestLog) {
  return entry.grpc_code === undefined ? entry.status || 'No response' : 'gRPC ' + entry.grpc_code
}

function validations(entry: RequestLog, kind: 'request' | 'response') {
  return entry.validation_issues?.filter(issue => issue.httpMessage === kind) ?? []
}

function Validation({entry}: {entry: RequestLog}) {
  const [side, setSide] = useState<'request' | 'response'>(validations(entry,'request').length ? 'request' : 'response')
  if (!entry.validation_issues?.length) return <p>No validation issues recorded.</p>
  const issues = validations(entry, side)
  return <>
    <div className="workspace-tabs" role="tablist" aria-label="Validation results">
      {(['request','response'] as const).map(kind =>
        <button key={kind} role="tab" aria-selected={kind === side} type="button" onClick={() => setSide(kind)}>
          {kind === 'request' ? 'Request' : 'Response'} validations ({validations(entry,kind).length})
        </button>)}
    </div>
    <div role="tabpanel">{issues.length ? issues.map((issue, index) =>
      <details key={index} open><summary>{issue.within} {issue.field}</summary><p>{issue.rule}</p></details>) :
      <p>No {side} issues recorded.</p>}</div>
  </>
}

export default function RequestTable({entries, names, details}: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [id, setId] = useState<string>()
  const current = entries.find(entry => entry.request_id === id)
  return <>
    <p role="status">{entries.length === 500 ? 'Showing the latest 500 requests' :
      entries.length + (entries.length === 1 ? ' request found' : ' requests found')}</p>
    <div className="traffic-table">
      <table aria-label="Recorded traffic">
        <thead><tr>{['Time', 'Method', 'URL', 'Status', 'Matched stub', 'Validation'].map(name => <th key={name}>{name}</th>)}</tr></thead>
        <tbody>{entries.map(entry => {
          const count = entry.validation_issues?.length ?? 0
          const stub = entry.grpc_code !== undefined ? entry.grpc_stub_id : entry.stub_id
          return <tr key={entry.request_id} data-request-id={entry.request_id} onClick={event => {
            // Keep one native keyboard target and return focus to it when the dialog closes.
            event.currentTarget.querySelector('button')?.focus({preventScroll:true})
            setId(entry.request_id)
            dialog.current?.showModal()
          }}>
            <td><time dateTime={entry.created_at} title={new Date(entry.created_at).toLocaleString()}>{new Date(entry.created_at).toLocaleTimeString()}</time></td>
            <td><span className="method-pill">{entry.method}</span></td>
            <td><button type="button" aria-haspopup="dialog">{entry.path}</button></td>
            <td data-error={entry.status >= 400}>{status(entry)}</td>
            <td>{!entry.matched ? 'Unmatched' : !stub ? 'Unavailable' :
              entry.grpc_code !== undefined ? 'gRPC #' + stub : names.get(stub) || '#' + stub}</td>
            <td data-error={!!count}>{count ? count + (count === 1 ? ' issue' : ' issues') : '—'}</td>
          </tr>
        })}</tbody>
      </table>
    </div>
    <dialog className="traffic-detail" ref={dialog} aria-labelledby="traffic-title" onClose={() => setId(undefined)}>
      <header><h2 id="traffic-title">Request {current && '@ ' + new Date(current.created_at).toLocaleString()}</h2>
        <button type="button" aria-label="Close request" onClick={() => dialog.current?.close()}><LuX /></button>
      </header>
      {current ? <>
        <h3>Request</h3>
        <code>{current.method} {current.path}</code>
        {details(current)}
        <h3>Validation</h3>
        <Validation key={current.request_id} entry={current} />
      </> : <p>This request is no longer in the log.</p>}
    </dialog>
  </>
}
