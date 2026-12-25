import ProjectNavigation from '@/components/project/ProjectNavigation'
import ProjectName from '@/components/generic/ProjectName'
import RestStubFullForm from '@/components/stub/rest/RestStubFullForm'
import RestStubList, { type RestStub } from '@/components/stub/rest/RestStubList'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useState } from 'react'
import { LuPlus } from 'react-icons/lu'
import '@/components/stub/rest/stubWorkspace.css'

export const Route = createFileRoute('/_authenticated/project_/$projectId/rest/stubs_/$stubId')({ component: RestStubs })

function RestStubs() {
  const { projectId, stubId } = Route.useParams()
  const [restStubs, setRestStubs] = useState<RestStub[]>([])

  return (
    <div className="endpoint-workspace">
      <div className="endpoint-nav">
        <ProjectNavigation projectId={projectId} />
        <Link className="primary-link" to="/project/$projectId/rest/stubs/create" params={{ projectId }}>
          <LuPlus /> Add stub
        </Link>
      </div>
      <div className="stub-editor-layout">
        <aside className="workspace-panel endpoint-sidebar" aria-label="Endpoint sidebar">
          <RestStubList sidebar key={projectId} ProjectId={projectId} restStubs={restStubs} setRestStubs={setRestStubs} />
        </aside>
        <section className="workspace-panel endpoint-editor" aria-label="Edit response" tabIndex={0} key={projectId + '/' + stubId}>
          <ProjectName ProjectId={projectId} />
          <h2 className="workspace-panel__heading">Edit response <span>#{stubId}</span></h2>
          <RestStubFullForm ProjectId={projectId} StubId={stubId} restStubs={restStubs} setRestStubs={setRestStubs} />
        </section>
      </div>
    </div>
  )
}
