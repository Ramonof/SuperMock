import { useMemo, useState, type ReactNode } from 'react'
import type { RestStub } from './RestStubList'
import { readUrlMatch } from './UrlMatchMode'

type Branch = {
  count: number
  children: Map<string, Branch>
  methods: Map<string, RestStub[]>
}
type RenderStub = (stub: RestStub) => ReactNode

function branch(): Branch {
  return { count: 0, children: new Map(), methods: new Map() }
}

function segments(stub: RestStub) {
  const { mode, value } = readUrlMatch(stub)
  if (mode === 'matches' || mode === 'pathMatches') return ['Regular expressions']
  if (value === '*') return ['Any URL']
  const path = mode === 'equalTo' ? value.split('?', 1)[0] : value
  if (!path.startsWith('/')) return ['Other matchers']
  // Preserve repeated slashes and encoded delimiters. Bound the nesting of
  // arbitrary imported paths without discarding the rest of a deep path.
  const parts = path.slice(1).split('/')
  if (parts.length > 8) parts.splice(7, parts.length - 7, parts.slice(7).join('/'))
  return parts.map(part => '/' + part)
}

function group(stubs: RestStub[]) {
  const root = branch()
  for (const stub of stubs) {
    let current = root
    for (const label of segments(stub)) {
      let child = current.children.get(label)
      if (!child) {
        child = branch()
        current.children.set(label, child)
      }
      current = child
      current.count++
    }
    const rows = current.methods.get(stub.method) ?? []
    rows.push(stub)
    current.methods.set(stub.method, rows)
  }
  return root
}

function Branches({ node, renderStub }: { node: Branch, renderStub: RenderStub }) {
  return <>
    {Array.from(node.methods.keys()).sort().map(method => (
      <div role="group" aria-label={method + ' stubs'} key={method} className="stub-operations">
        {node.methods.get(method)?.map(renderStub)}
      </div>
    ))}
    {Array.from(node.children.keys()).sort().map(label => {
      const child = node.children.get(label)!
      return (
        <details key={label} open>
          <summary>{label} <span>{child.count}</span></summary>
          <div className="stub-branches"><Branches node={child} renderStub={renderStub} /></div>
        </details>
      )
    })}
  </>
}

export default function StubBrowser({ stubs, renderStub }: { stubs: RestStub[], renderStub: RenderStub }) {
  const [tree, setTree] = useState(false)
  const [search, setSearch] = useState('')
  const query = search.trim().toLowerCase()
  const visible = useMemo(() => {
    if (!query) return stubs
    const terms = query.split(/\s+/)
    return stubs.filter(stub => {
      const text = [stub.method, readUrlMatch(stub).value, stub.name].join(' ').toLowerCase()
      return terms.every(term => text.includes(term))
    })
  }, [stubs, query])
  const root = useMemo(() => tree ? group(visible) : null, [tree, visible])

  return <>
    <div className="stub-navigation">
      <input type="search" aria-label="Search HTTP stubs" placeholder="Find by name, method or path"
        value={search} onChange={event => setSearch(event.target.value)} />
      <button type="button" aria-pressed={tree} onClick={() => setTree(!tree)}>Tree view</button>
      {query && <button type="button" onClick={() => setSearch('')}>Clear search</button>}
    </div>
    {!visible.length ? <p role="status">No HTTP stubs match your search.</p>
      : root ? <div className="stub-tree" key={query}><Branches node={root} renderStub={renderStub} /></div>
      : visible.map(renderStub)}
  </>
}
