import RestStubFullForm from '@/components/stub/rest/RestStubFullForm'
import RestStubList, { type RestStub } from '@/components/stub/rest/RestStubList'
import { createFileRoute } from '@tanstack/react-router'
import { useState } from 'react'
import '@/components/stub/rest/stubWorkspace.css'

export const Route = createFileRoute('/_authenticated/project_/$projectId/rest/stubs_/$stubId')({ component: RestStubs })

function RestStubs() {
  const navigate = Route.useNavigate()
  const { projectId, stubId } = Route.useParams()
  const [restStubs, setRestStubs] = useState<RestStub[]>([])
  const [revision, setRevision] = useState(0)

  return (
    <RestStubList key={projectId} ProjectId={projectId} restStubs={restStubs} setRestStubs={setRestStubs}>
      <RestStubFullForm key={stubId + '/' + revision} ProjectId={projectId} StubId={stubId}
        restStubs={restStubs} setRestStubs={setRestStubs} onCancel={() => setRevision(r => r + 1)}
        onSelect={id => id
          ? navigate({to:'/project/$projectId/rest/stubs/$stubId', params:{projectId,stubId:String(id)}})
          : navigate({to:'/project/$projectId/rest/stubs', params:{projectId}})} />
    </RestStubList>
  )
}
