import { useQuery } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import apiClient from '@/utils/request'
import { BASE_URL } from '@/main'

const counts = {
  stubCalledCount: 'Matched requests',
  exportCalledCount: 'Mapping exports',
  totalMockApiCount: 'Projects',
  totalDataSourceCount: 'Data sources',
  totalTeamCount: 'Teams',
  organisationMemberCount: 'Members',
  invitationCount: 'Open invitations',
} as const

type Usage = Record<keyof typeof counts, number> & { currentPeriodStart: string }

export default function WorkspaceUsage({ userId }: { userId: number }) {
  // Personal workspace owners have the same login role as shared workspace members.
  const { data, error, isFetching, refetch } = useQuery<Usage>({
    queryKey: ['workspace-usage', userId], gcTime: 0, retry: false, enabled: false,
    queryFn: async ({signal}) => (await apiClient({url: BASE_URL + '/subscriptions/self/usage', signal})).data.usage,
  })
  const forbidden = isAxiosError(error) && error.response?.status === 403
  return <section className="surface-card usage-report" aria-labelledby="usage-title">
    <div>
      <h2 id="usage-title" className="section-title">Workspace usage</h2>
      <button type="button" className="secondary-link" disabled={isFetching} onClick={() => void refetch()}>
        {isFetching ? 'Loading usage…' : data ? 'Refresh usage' : 'View usage'}
      </button>
    </div>
    {error ? <p role="alert">{forbidden
      ? 'Only workspace administrators and personal workspace owners can view usage.'
      : 'Could not load workspace usage. Try again.'}</p> : data && <>
      <p className="section-copy">Requests and exports for {new Date(data.currentPeriodStart).toLocaleDateString('en', {
        year: 'numeric', month: 'long', timeZone: 'UTC',
      })} (UTC). Other counts show current totals.</p>
      <dl>{(Object.keys(counts) as Array<keyof typeof counts>).map(key =>
        <div key={key}><dt>{counts[key]}</dt><dd>{data[key].toLocaleString('en')}</dd></div>)}</dl>
    </>}
  </section>
}
