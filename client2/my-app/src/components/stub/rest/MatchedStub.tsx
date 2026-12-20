import { Link } from '@tanstack/react-router'

export type StubMatch = {
  matched: boolean
  stub_id?: number | null
  grpc_code?: number
  grpc_stub_id?: number
}

type Props = {
  project: string
  entry: StubMatch
  names: ReadonlyMap<number, string>
}

export default function MatchedStub({ project, entry, names }: Props) {
  if (!entry.matched) return null
  if (entry.grpc_code !== undefined) {
    return entry.grpc_stub_id ? <p>Matched gRPC stub #{entry.grpc_stub_id}</p> : null
  }

  // The journal keeps matched=true but clears the HTTP foreign key on deletion.
  const id = entry.stub_id
  if (!id) return <p>Matched stub unavailable</p>
  if (!names.has(id)) return <p>Matched HTTP stub #{id}</p>

  return (
    <p>Matched HTTP stub · <strong>{names.get(id)}</strong>{' '}
      <Link to="/project/$projectId/rest/stubs/$stubId" params={{ projectId: project, stubId: String(id) }}>
        Open stub #{id}
      </Link>
    </p>
  )
}
