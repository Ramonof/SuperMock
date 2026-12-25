import { LuRefreshCw } from 'react-icons/lu'
import { useMemo, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { fetchOperations, operationKey, type ContractOperation } from './openapiOperations'
import { stubMethods } from '@/utils/httpMethods'
import type { RestStub } from './RestStubList'
import { readUrlMatch } from './UrlMatchMode'

type Route = { operation?: ContractOperation, stubs: RestStub[] }
type Branch = {
  count: number
  operations: number
  children: Map<string, Branch>
  methods: Map<string, Route>
}
type RenderStub = (stub: RestStub) => ReactNode
type OperationActions = (operation: ContractOperation) => ReactNode

function branch(): Branch {
  return { count: 0, operations: 0, children: new Map(), methods: new Map() }
}

function segments(path: string) {
  if (path === '*') return ['Any URL']
  if (!path.startsWith('/')) return ['Other matchers']
  // Preserve repeated slashes and encoded delimiters. Bound the nesting of
  // arbitrary imported paths without discarding the rest of a deep path.
  const parts = path.slice(1).split('/')
  if (parts.length > 8) parts.splice(7, parts.length - 7, parts.slice(7).join('/'))
  return parts.map(part => '/' + part)
}

function matches(terms: string[], ...fields: (string | undefined)[]) {
  const text = fields.join(' ').toLowerCase()
  return terms.every(term => text.includes(term))
}

function group(stubs: RestStub[], operations: ContractOperation[], terms: string[]) {
  const root = branch()
  function route(labels: string[], method: string, kind: 'count' | 'operations') {
    let current = root
    for (const label of labels) {
      let child = current.children.get(label)
      if (!child) {
        child = branch()
        current.children.set(label, child)
      }
      current = child
      current[kind]++
    }
    if (!current.methods.has(method)) current.methods.set(method, { stubs: [] })
    return current.methods.get(method)!
  }

  const byRoute = new Map<string, ContractOperation>()
  for (const op of operations) {
    byRoute.set(operationKey(op), op)
    if (matches(terms, op.method, op.path, op.operationId, op.summary)) {
      route(segments(op.path), op.method, 'operations').operation = op
    }
  }
  for (const stub of stubs) {
    const { mode, value } = readUrlMatch(stub)
    const pattern = mode === 'matches' || mode === 'pathMatches'
    const path = mode === 'equalTo' ? value.split('?', 1)[0] : value
    const op = pattern ? undefined : byRoute.get(stub.method + ' ' + path)
    if (!matches(terms, stub.method, value, stub.name, op?.operationId, op?.summary)) continue
    const labels = pattern ? ['Regular expressions'] : segments(path)
    const row = route(labels, stub.method, 'count')
    if (op && !row.operation) route(labels, stub.method, 'operations').operation = op
    row.stubs.push(stub)
  }
  return root
}

function Branches({ node, renderStub, actions }: { node: Branch, renderStub: RenderStub, actions: OperationActions }) {
  return <>
    {Array.from(node.methods.keys()).sort().map(method => {
      const { operation, stubs } = node.methods.get(method)!
      return (
        <div role="group" aria-label={method + ' stubs'} key={method} className="stub-operations">
          {operation && <div className="contract-operation">
            <span className="method-pill">{method}</span>
            <div>
              <code>{operation.path}</code>
              {operation.deprecated && <strong> · Deprecated</strong>}
              {operation.operationId && <div>{operation.operationId}</div>}
              {operation.summary && <div>{operation.summary}</div>}
              <small>OpenAPI{operation.responses.length > 0 && ' · ' + operation.responses.join(', ')}
                {!stubs.length && ' · No stub for this method and path'}</small>
            </div>
            <div className="operation-actions">{actions(operation)}</div>
          </div>}
          {stubs.map(renderStub)}
        </div>
      )
    })}
    {Array.from(node.children.keys()).sort().map(label => {
      const child = node.children.get(label)!
      return (
        <details key={label} open>
          <summary>{label} <span>{child.count}{child.operations > 0 && ' stubs · ' + child.operations + ' OpenAPI'}</span></summary>
          <div className="stub-branches"><Branches node={child} renderStub={renderStub} actions={actions} /></div>
        </details>
      )
    })}
  </>
}

type Props = { refresh?: () => void, fetching?: boolean, project: string, stubs: RestStub[], renderStub: RenderStub, empty?: ReactNode, allowCreate?: boolean, editOperation?: (op: ContractOperation, revision: string) => void }

export default function StubBrowser({ refresh, fetching, project, stubs, renderStub, empty, allowCreate, editOperation }: Props) {
  const [tree, setTree] = useState(false)
  const [search, setSearch] = useState('')
  const query = search.trim().toLowerCase()
  const index = useQuery({
    queryKey: ['openapiContract', project, 'operations'],
    enabled: tree,
    retry: false,
    queryFn: ({ signal }) => fetchOperations(project, signal),
  })
  const terms = useMemo(() => query ? query.split(/\s+/) : [], [query])
  const visible = useMemo(() => {
    if (tree || !query) return stubs
    return stubs.filter(stub => matches(terms, stub.method, readUrlMatch(stub).value, stub.name))
  }, [stubs, query, terms, tree])
  const root = useMemo(() => tree ? group(stubs, index.data?.operations ?? [], terms) : null,
    [tree, stubs, index.data, terms])
  function actions(operation: ContractOperation) {
    if (!index.data) return null
    const revision = index.data.revision
    const key = operationKey(operation)
    return <>
      {editOperation && <button type="button" aria-label={'Edit operation ' + key}
        onClick={() => editOperation(operation, revision)}>Edit operation</button>}
      {allowCreate && stubMethods.includes(operation.method) && <Link to="/project/$projectId/rest/stubs/create"
        params={{ projectId: project }} search={{ operation: key }} aria-label={'Add stub for ' + key}>Add stub</Link>}
    </>
  }
  const hasResults = root ? root.children.size > 0 : visible.length > 0

  return <>
    <div className="stub-navigation">
      <input type="search" aria-label="Search HTTP stubs" placeholder={tree ? 'Find a stub or OpenAPI operation' : refresh ? 'Filter stubs' : 'Find by name, method or path'}
        value={search} onChange={event => setSearch(event.target.value)} />
      {refresh && <button type="button" aria-label="Refresh stubs" title="Refresh stubs" disabled={fetching} onClick={refresh}><LuRefreshCw /></button>}
      <button type="button" aria-pressed={tree} onClick={() => setTree(!tree)}>Tree view</button>
      {query && <button type="button" onClick={() => setSearch('')}>Clear search</button>}
    </div>
    {tree && index.isLoading && <p role="status">Loading OpenAPI operations…</p>}
    {tree && index.isError && <p role="alert">Could not load OpenAPI operations.{' '}
      <button type="button" onClick={() => void index.refetch()}>Retry operations</button></p>}
    {hasResults
      ? root ? <div className="stub-tree" key={query}><Branches node={root} renderStub={renderStub} actions={actions} /></div> : visible.map(renderStub)
      : tree && index.isLoading ? null : query
        ? <p role="status">No HTTP stubs{tree && ' or operations'} match your search.</p> : empty}
  </>
}
