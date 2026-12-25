import ProjectNavigation from '@/components/project/ProjectNavigation'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useProjectLinks } from '@/components/project/useProjectLinks'
import ProjectName from '@/components/generic/ProjectName'
import ScenarioPanel from '@/components/stub/rest/ScenarioPanel'

export const Route = createFileRoute('/_authenticated/project_/$projectId/variables')({ component: Variables })

function Variables() {
  const { projectId } = Route.useParams()
  useProjectLinks(projectId)
  return <>
    <ProjectName ProjectId={projectId} />
    <ProjectNavigation projectId={projectId} />
    <section className="page-wrap page-wrap--narrow state-page">
      <div className="page-intro">
        <h2 className="page-title">State &amp; scenarios</h2>
        <p className="page-lede">Set a default context for related requests and inspect the current state of named scenarios.</p>
      </div>
      <ScenarioPanel key={projectId} project={projectId} />
      <div className="surface-card state-help">
        <h3>Use variables in a stub</h3>
        <p>Set a value with <code>SET_VARIABLE</code> in request conditions. Use the same context on the next request to read it. A session header keeps each client's state separate.</p>
        <Link className="secondary-link" to="/project/$projectId/rest/stubs/create" params={{projectId}}>Create a stub</Link>
      </div>
    </section>
  </>
}
