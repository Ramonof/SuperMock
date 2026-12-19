import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import APIToken from './APIToken'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks() })

const status = { id: '9007199254740993', createdAt: '2026-12-19T19:00:00Z', linked: true }
const token = 'only-shown-once'
const setup = (initial: object) => {
  const client = new QueryClient()
  request.mockResolvedValueOnce({ data: initial })
  render(<QueryClientProvider client={client}><APIToken userId={7} /></QueryClientProvider>)
  return client
}

it('keeps the issued token out of query data and forgets it when dismissed', async () => {
  const client = setup({})
  request.mockResolvedValueOnce({ data: { ...status, apiToken: token } })
  fireEvent.click(await screen.findByText('Create API token'))
  await screen.findByDisplayValue(token)
  expect(request).toHaveBeenLastCalledWith({ url: '/api/v1/users/7/regenerate-api-token', method: 'POST', data: {} })
  expect(client.getQueryData(['api-token-status', 7])).toEqual(status)
  expect(screen.getByText(/Revoked when SSO is unlinked/)).toBeTruthy()
  fireEvent.click(screen.getByText('Hide token'))
  expect(screen.queryByDisplayValue(token)).toBeNull()
  expect(screen.getByText('Replace API token')).toBeTruthy()
})

it('confirms destructive actions and sends the exact token ID on revocation', async () => {
  setup(status)
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
  fireEvent.click(await screen.findByText('Replace API token'))
  fireEvent.click(screen.getByText('Revoke token'))
  expect(request).toHaveBeenCalledTimes(1)
  confirm.mockReturnValue(true)
  request.mockResolvedValueOnce({ status: 204 })
  fireEvent.click(screen.getByText('Revoke token'))
  await screen.findByText('API token revoked.')
  expect(request).toHaveBeenLastCalledWith({ url: '/api/v1/users/7/api-token', method: 'DELETE', params: { id: status.id } })
  await screen.findByText('Create API token')
})

it('recovers current status if a different tab replaced the token', async () => {
  setup(status)
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  request.mockRejectedValueOnce(new Error('private')).mockResolvedValueOnce({ data: { ...status, id: '99' } })
  fireEvent.click(await screen.findByText('Revoke token'))
  expect((await screen.findByRole('alert')).textContent).not.toContain('private')
  await waitFor(() => expect((screen.getByText('Revoke token') as HTMLButtonElement).disabled).toBe(false))
  request.mockResolvedValueOnce({ status: 204 })
  fireEvent.click(screen.getByText('Revoke token'))
  await screen.findByText('API token revoked.')
  expect(request.mock.calls[3][0].params.id).toBe('99')
})
