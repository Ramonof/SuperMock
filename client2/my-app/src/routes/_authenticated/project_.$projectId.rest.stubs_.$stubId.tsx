import ProjectName from '@/components/generic/ProjectName'
import RestStubFullForm from '@/components/stub/rest/RestStubFullForm'
import type { RestStub } from '@/components/stub/rest/RestStubList'
import RestStubList from '@/components/stub/rest/RestStubList'
import StubsInfo from '@/components/stub/rest/StubsInfo'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useState } from 'react'

export const Route = createFileRoute('/_authenticated/project_/$projectId/rest/stubs_/$stubId')({ component: RestStubs })

function RestStubs() {
  const { projectId, stubId } = Route.useParams()
  const [restStubs, setRestStubs] = useState<RestStub[]>([])

  return (
    <>
      <ProjectName ProjectId={projectId} />
      <div className="stub-workspace">
        <nav className="workspace-nav" aria-label="Project sections">
          <div className="workspace-nav__label">Project setup</div>
          <Link to="/project/$projectId/rest/stubs" params={{ projectId }} activeProps={{ className: 'active' }}>
            <span className="workspace-nav__dot" /> REST stubs
          </Link>
          <Link to="/project/$projectId/variables" params={{ projectId }} activeProps={{ className: 'active' }}>
            <span className="workspace-nav__dot" /> Variables
          </Link>
        </nav>

        <main className="workspace-main">
          <StubsInfo ProjectId={projectId} />
          <div className="stub-editor-layout">
            <section className="workspace-panel">
              <h3 className="workspace-panel__heading">Endpoint list <span>{restStubs.length} configured</span></h3>
              <RestStubList ProjectId={projectId} restStubs={restStubs} setRestStubs={setRestStubs} />
            </section>
            <section className="workspace-panel">
              <h3 className="workspace-panel__heading">Edit response <span>#{stubId}</span></h3>
              <RestStubFullForm ProjectId={projectId} StubId={stubId} restStubs={restStubs} setRestStubs={setRestStubs} />
            </section>
          </div>
        </main>
      </div>
    </>
  )
}
