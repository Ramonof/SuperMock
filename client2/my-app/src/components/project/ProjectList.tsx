import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useAuth } from '@/context/auth'
import ProjectItem from './ProjectItem'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

export type Project = {
  id: number
  name: string
  createdDate: string
  role: 'read' | 'write' | 'admin'
  protocols: ('http' | 'grpc' | 'graphql')[]
}

type ProjectPage = {
  mockApis: Project[]
  meta: { start: number, end: number, total: number, totalPages: number }
}

const initial = { q: '', role: '', protocol: '', sort: '-createdDate', page: 1 }

export default function ProjectList() {
  const { user } = useAuth()
  const [search, setSearch] = useState('')
  const [params, setParams] = useState(initial)
  useEffect(() => {
    if (search.trim() === params.q) return
    const timer = setTimeout(() => {
      setParams(current => ({ ...current, page: 1, q: search.trim() }))
    }, 250)
    return () => clearTimeout(timer)
  }, [search, params.q])

  const { data, isError, isFetching, refetch } = useQuery<ProjectPage>({
    queryKey: ['projects', user?.id, user?.user, params],
    gcTime: 0,
    queryFn: async ({ signal }) => {
      const response = await apiClient({ url: BASE_URL + '/users/self/apis', method: 'get', params, signal })
      return response.data
    },
  })
  const filtered = !!(params.q || params.role || params.protocol)
  const change = (field: 'role' | 'protocol' | 'sort', value: string) =>
    setParams({ ...params, [field]: value, page: 1 })

  return (
    <section className="project-directory" aria-label="Project directory">
      <div className="project-filters">
        <input type="search" aria-label="Search projects" placeholder="Search projects by name"
          value={search} maxLength={128} onChange={event => setSearch(event.target.value)} />
        <select aria-label="Project protocol" value={params.protocol} onChange={event => change('protocol', event.target.value)}>
          <option value="">All protocols</option>
          <option value="http">HTTP</option>
          <option value="grpc">gRPC</option>
          <option value="graphql">GraphQL</option>
        </select>
        <select aria-label="My project role" value={params.role} onChange={event => change('role', event.target.value)}>
          <option value="">All roles</option>
          <option value="admin">Admin</option>
          <option value="write">Write</option>
          <option value="read">Read</option>
        </select>
        <select aria-label="Sort projects" value={params.sort} onChange={event => change('sort', event.target.value)}>
          <option value="-createdDate">Newest first</option>
          <option value="createdDate">Oldest first</option>
          <option value="name">Name A–Z</option>
          <option value="-name">Name Z–A</option>
        </select>
        <button type="button" disabled={!filtered && !search && params.sort === initial.sort && params.page === 1}
          onClick={() => { setSearch(''); setParams(initial) }}>Reset filters</button>
      </div>
      {isError ? (
        <p role="alert">Could not load projects. <button type="button" onClick={() => void refetch()}>Retry</button></p>
      ) : !data ? <p role="status">Loading projects…</p> : (
        <div aria-busy={isFetching}>
          {data.mockApis.length > 0 ? (
            <div className="project-list">
              {data.mockApis.map(project => <ProjectItem key={project.id} project={project} />)}
            </div>
          ) : params.page > 1 ? <p>No projects left on this page.</p> : filtered ? (
            <p role="status">No projects match these filters.</p>
          ) : (
            <div className="empty-state">
              <div className="empty-state__mark">+</div>
              <p className="section-title">Your first project starts here</p>
              <p className="section-copy">Give it a name above, then add endpoints and responses.</p>
            </div>
          )}
          {(data.meta.total > 0 || params.page > 1) && (
            <div className="project-pages">
              <span role="status">{data.meta.start}–{data.meta.end} of {data.meta.total} projects</span>
              {(data.meta.totalPages > 1 || params.page > 1) && <>
                <button type="button" disabled={params.page <= 1}
                  onClick={() => setParams({ ...params, page: params.page - 1 })}>Previous projects</button>
                <button type="button" disabled={params.page >= data.meta.totalPages}
                  onClick={() => setParams({ ...params, page: params.page + 1 })}>Next projects</button>
              </>}
            </div>
          )}
        </div>
      )}
    </section>
  )
}
