import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import WorkspaceUsage from './WorkspaceUsage'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
afterEach(() => { cleanup(); request.mockReset() })

function openReport() {
  render(<QueryClientProvider client={new QueryClient()}><WorkspaceUsage userId={9} /></QueryClientProvider>)
  expect(request).not.toHaveBeenCalled()
  fireEvent.click(screen.getByRole('button', {name: 'View usage'}))
}

const usage = {
  currentPeriodStart: '2026-01-01T00:00:00Z', stubCalledCount: 1024, exportCalledCount: 3,
  totalMockApiCount: 7, totalDataSourceCount: 2, totalTeamCount: 0, organisationMemberCount: 1, invitationCount: 4,
}

it('shows the UTC month, monthly activity and current inventory on demand', async () => {
  request.mockResolvedValueOnce({data: {usage}})
  openReport()
  await screen.findByText(/January 2026 \(UTC\)/)
  expect(request).toHaveBeenCalledWith(expect.objectContaining({url: '/api/v1/subscriptions/self/usage'}))
  expect(screen.getByText('Matched requests').nextSibling?.textContent).toBe('1,024')
  expect(screen.getByText('Teams').nextSibling?.textContent).toBe('0')
})

it('hides previous totals if access is revoked on refresh', async () => {
  request.mockResolvedValueOnce({data: {usage}}).mockRejectedValueOnce({isAxiosError: true, response: {status: 403}})
  openReport()
  fireEvent.click(await screen.findByRole('button', {name: 'Refresh usage'}))
  expect((await screen.findByRole('alert')).textContent).toContain('personal workspace owners')
  expect(screen.queryByText('1,024')).toBeNull()
})

it('can retry a temporary service error', async () => {
  request.mockRejectedValueOnce(new Error()).mockResolvedValueOnce({data: {usage}})
  openReport()
  await screen.findByRole('alert')
  fireEvent.click(screen.getByRole('button', {name: 'View usage'}))
  await screen.findByText('1,024')
  expect(screen.queryByRole('alert')).toBeNull()
})
