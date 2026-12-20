import DraftStubBrowser from '@/components/stub/rest/DraftStubBrowser'
import ProjectName from '@/components/generic/ProjectName'
import OperationStubForm from '@/components/stub/rest/OperationStubForm'
import RestStubForm from '@/components/stub/rest/RestStubForm'
import { createFileRoute, Link } from '@tanstack/react-router'

export const Route = createFileRoute('/_authenticated/project_/$projectId/rest/stubs_/create')({
  validateSearch: (search): { operation?: string } =>
    typeof search.operation === 'string' && search.operation ? { operation: search.operation } : {},
  component: RestStubs,
})

function RestStubs() {
  const { projectId } = Route.useParams()
  const { operation } = Route.useSearch()
  return (
    <>
      <ProjectName ProjectId={projectId} />
      <section className="page-wrap page-wrap--narrow" style={{ paddingTop: 8 }}>
        <Link className="secondary-link" to="/project/$projectId/rest/stubs" params={{ projectId }}>← Back to REST stubs</Link>
        <div className="page-intro" style={{ marginTop: 28 }}>
          <span className="eyebrow">New endpoint</span>
          <h2 className="page-title">Create a response <span className="gradient-text">stub.</span></h2>
          <p className="page-lede">Choose the request matcher and configure the response your client should receive.</p>
        </div>
        <section className="workspace-panel">
          {operation
            ? <OperationStubForm key={projectId} project={projectId} operation={operation} />
            : <RestStubForm ProjectId={projectId} />}
        </section>
        <DraftStubBrowser key={projectId} project={projectId} />
      </section>
    </>
  )
}
