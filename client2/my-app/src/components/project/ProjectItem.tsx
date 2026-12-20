import { Link } from '@tanstack/react-router'
import { LuArrowUpRight } from 'react-icons/lu'
import { BASE_URL } from '@/main'
import type { Project } from './ProjectList'

const labels = { http: 'HTTP', grpc: 'gRPC', graphql: 'GraphQL' }
const roles = { read: 'Read', write: 'Write', admin: 'Admin' }

export function mockBaseURL(api: string, id: number) {
  try {
    const url = new URL(api)
    if (!['http:', 'https:'].includes(url.protocol) || !/\/api\/v1\/?$/.test(url.pathname)) return
    return url.origin + url.pathname.replace(/\/api\/v1\/?$/, '/projects/' + id)
  } catch {
    return
  }
}

export default function ProjectItem({ project }: { project: Project }) {
  const url = mockBaseURL(BASE_URL, project.id)
  return (
    <Link className="project-row" to="/project/$projectId" params={{ projectId: String(project.id) }}>
      <span aria-hidden="true" className="project-row__icon">{project.name.trim().charAt(0).toUpperCase() || 'P'}</span>
      <span className="project-row__details">
        <span className="project-row__name">{project.name}</span>
        {url && <code className="project-row__url" title="HTTP mock base URL">{url}</code>}
        <span className="project-row__meta">
          {project.protocols.map(protocol => <span key={protocol}>{labels[protocol]}</span>)}
          {roles[project.role]} · Created {new Date(project.createdDate).toLocaleDateString()}
        </span>
      </span>
      <LuArrowUpRight aria-hidden="true" />
    </Link>
  )
}
