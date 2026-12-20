import { Button } from '@chakra-ui/react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

export default function ClearHttpStubs({ project, count }: {
  project: string
  count: number
}) {
  const client = useQueryClient()
  const remove = useMutation({
    mutationFn: (id: string) => apiClient({ url: BASE_URL + '/mock-apis/' + id + '/mappings', method: 'DELETE' }),
    retry: false,
    onSuccess: async (_, id) => {
      await client.cancelQueries({ queryKey: ['getRestStubs', id] })
      client.removeQueries({ queryKey: ['getStubById', id], type: 'inactive' })
      await Promise.all([
        ['getRestStubs', id], ['restRequestLogs', id], ['restScenarios', id], ['projects'],
      ].map(queryKey => client.invalidateQueries({ queryKey })))
    },
  })

  function confirmClear() {
    if (!window.confirm(`Delete all HTTP stubs in project #${project} (${count} currently listed), including saved mapping defaults? This also removes stubs added since the last refresh. The request log and gRPC stubs will be kept.`)) return
    remove.mutate(project)
  }

  return <>
    <Button type="button" disabled={!count || remove.isPending} onClick={confirmClear}>
      Delete all HTTP stubs
    </Button>
    {remove.isError && <span role="alert">{isAxiosError(remove.error) && remove.error.response?.status === 403
      ? 'Write access is required to delete stubs.' : 'Could not delete HTTP stubs. Reload the list before trying again.'}</span>}
  </>
}
