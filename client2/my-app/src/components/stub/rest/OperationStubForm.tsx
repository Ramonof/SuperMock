import { useQuery } from '@tanstack/react-query'
import { fetchOperations, operationDraft, operationKey } from './openapiOperations'
import { stubMethods } from '@/utils/httpMethods'
import RestStubForm from './RestStubForm'

// Resolve deep links against this project's current contract once, before
// creating the editable draft. A later refetch must not replace the user's work.
export default function OperationStubForm({ project, operation }: { project: string, operation: string }) {
  const lookup = useQuery({
    queryKey: ['newOperationStub', project, operation],
    retry: false,
    gcTime: 0,
    staleTime: Infinity,
    queryFn: async ({ signal }) => {
      const index = await fetchOperations(project, signal)
      const selected = index.operations.find(op => operationKey(op) === operation && stubMethods.includes(op.method))
      return selected ? operationDraft(selected) : null
    },
  })
  if (lookup.isError) return <p role="alert">Could not load the OpenAPI operation.{' '}
    <button type="button" onClick={() => void lookup.refetch()}>Retry</button></p>
  if (lookup.isPending) return <p role="status">Loading OpenAPI operation…</p>
  if (!lookup.data) return <p role="alert">This operation is unavailable. Return to the route tree and select a current operation.</p>
  return <RestStubForm key={operation} ProjectId={project} initial={lookup.data} />
}
