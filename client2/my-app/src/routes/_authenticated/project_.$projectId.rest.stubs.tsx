import ProjectName from '@/components/generic/ProjectName'
import RestStubList from '@/components/stub/rest/RestStubList'
import StubsInfo from '@/components/stub/rest/StubsInfo'
import type { RestStub } from '@/components/stub/rest/RestStubList'
import { createFileRoute, useLocation } from '@tanstack/react-router'
import { useState } from 'react'

export const Route = createFileRoute('/_authenticated/project_/$projectId/rest/stubs')({ component: RestStubs })

function RestStubs() {
  const { projectId } = Route.useParams()
  const openLog = useLocation({ select: location => location.hash === 'request-log' })
  const [restStubs, setRestStubs] = useState<RestStub[]>([])
  return (
    <>
      <ProjectName ProjectId={projectId} />
      <section className="page-wrap" style={{ paddingTop: 8 }}>
        <StubsInfo ProjectId={projectId} />
        <div className="workspace-panel">
          <RestStubList allowClear initialTarget={openLog ? 'log' : undefined} ProjectId={projectId} restStubs={restStubs} setRestStubs={setRestStubs} />
        </div>
      </section>
    </>
  )
}
