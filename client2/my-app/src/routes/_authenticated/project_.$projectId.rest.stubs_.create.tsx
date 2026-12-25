import { useState } from 'react'
import RestStubList, { type RestStub } from '@/components/stub/rest/RestStubList'
import '@/components/stub/rest/stubWorkspace.css'
import OperationStubForm from '@/components/stub/rest/OperationStubForm'
import RestStubForm from '@/components/stub/rest/RestStubForm'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/_authenticated/project_/$projectId/rest/stubs_/create')({
  validateSearch: (search): { operation?: string } =>
    typeof search.operation === 'string' && search.operation ? { operation: search.operation } : {},
  component: RestStubs,
})

function RestStubs() {
  const { projectId } = Route.useParams()
  const { operation } = Route.useSearch()
  const [stubs, setStubs] = useState<RestStub[]>([])
  return (
    <RestStubList key={projectId} ProjectId={projectId} restStubs={stubs} setRestStubs={setStubs}>
      {operation
        ? <OperationStubForm key={projectId + operation} project={projectId} operation={operation} />
        : <RestStubForm key={projectId} ProjectId={projectId} />}
    </RestStubList>
  )
}
