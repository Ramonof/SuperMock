import { useProjectLinks } from '@/components/project/useProjectLinks'
import ProjectName from '@/components/generic/ProjectName'
import { createFileRoute, Link } from '@tanstack/react-router'

export const Route = createFileRoute('/_authenticated/project_/$projectId/variables')({ component: Variables })

function Variables() {
  const { projectId } = Route.useParams()
  useProjectLinks(projectId)
  return (
    <>
      <ProjectName ProjectId={projectId} />
      <div className="stub-workspace">
        <nav className="workspace-nav" aria-label="Project sections">
          <div className="workspace-nav__label">Project setup</div>
          <Link to="/project/$projectId/rest/stubs" params={{ projectId }}><span className="workspace-nav__dot" /> REST stubs</Link>
          <Link to="/project/$projectId/variables" params={{ projectId }} activeProps={{ className: 'active' }}><span className="workspace-nav__dot" /> Variables</Link>
        </nav>
        <main className="workspace-main">
          <div className="page-intro">
            <span className="eyebrow">Project configuration</span>
            <h2 className="page-title">Shared <span className="gradient-text">variables</span></h2>
            <p className="page-lede">Keep reusable values close to the endpoints that use them.</p>
          </div>
          <section className="workspace-panel">
            <h3 className="workspace-panel__heading">Variable catalog <span>Example</span></h3>
            <div className="stub-row">
              <span className="method-pill">JSON</span>
              <span className="stub-row__name">res1</span>
              <code className="stub-row__request">{'{"test":"body"}'}</code>
            </div>
          </section>
        </main>
      </div>
    </>
  )
}
