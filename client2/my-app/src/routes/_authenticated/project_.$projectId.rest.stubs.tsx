import '@/components/stub/rest/stubWorkspace.css'
import ProjectNavigation from '@/components/project/ProjectNavigation'
import ProjectName from '@/components/generic/ProjectName'
import RestStubList from '@/components/stub/rest/RestStubList'
import StubsInfo from '@/components/stub/rest/StubsInfo'
import type { RestStub } from '@/components/stub/rest/RestStubList'
import { createFileRoute, useLocation } from '@tanstack/react-router'
import { useState } from 'react'

export const Route = createFileRoute('/_authenticated/project_/$projectId/rest/stubs')({ component: RestStubs })

function RestStubs() {
  const { projectId } = Route.useParams()
  // The outgoing route may still render while the router publishes the next URL.
  // Never turn a departing management view into a redirect to the first stub.
  const panel = useLocation({ select: location =>
    location.pathname.replace(/\/$/, '') === `/project/${projectId}/rest/stubs` ? location.hash : null })
  if (panel === null) return null
  return <StubPage key={projectId + '/' + panel} projectId={projectId} panel={panel} />
}

function StubPage({projectId, panel}: {projectId: string, panel: string}) {
  const [restStubs, setRestStubs] = useState<RestStub[]>([])
  if (!['manage', 'request-log', 'graphql'].includes(panel)) {
    return <RestStubList landing ProjectId={projectId} restStubs={restStubs} setRestStubs={setRestStubs} />
  }
  return (
    <>
      <ProjectName ProjectId={projectId} />
      <ProjectNavigation projectId={projectId} />
      <section className="page-wrap" style={{ paddingTop: 8 }}>
        <StubsInfo ProjectId={projectId} />
        <div className="workspace-panel">
          <RestStubList standalone initialTarget={panel === 'request-log' ? 'log' : undefined} openGraphQL={panel === 'graphql'} ProjectId={projectId} restStubs={restStubs} setRestStubs={setRestStubs} />
        </div>
      </section>
    </>
  )
}
