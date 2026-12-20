import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ClearHttpStubs from './ClearHttpStubs'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
vi.mock('@chakra-ui/react', () => ({ Button: 'button' }))
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks() })

function setup(count = 4) {
  const client = new QueryClient({ defaultOptions: { mutations: { retry: 2 } } })
  const invalidate = vi.spyOn(client, 'invalidateQueries')
  render(<QueryClientProvider client={client}><ClearHttpStubs project="32" count={count} /></QueryClientProvider>)
  return { invalidate, button: screen.getByRole('button', { name: 'Delete all HTTP stubs' }) as HTMLButtonElement }
}

it('requires confirmation naming the project, count, and saved defaults', () => {
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
  fireEvent.click(setup().button)
  expect(confirm).toHaveBeenCalledWith(expect.stringMatching(/#32 .*4 currently listed.*saved mapping defaults/))
  expect(request).not.toHaveBeenCalled()
})

it('does not offer deletion for an empty list', () => {
  expect(setup(0).button.disabled).toBe(true)
})

it('sends one project-scoped deletion and invalidates the registry and journal', async () => {
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  let finish!: () => void
  request.mockReturnValue(new Promise<void>(resolve => { finish = resolve }))
  const { button, invalidate } = setup()
  fireEvent.click(button)
  await waitFor(() => expect(button.disabled).toBe(true))
  fireEvent.click(button)
  expect(request).toHaveBeenCalledTimes(1)
  expect(request).toHaveBeenCalledWith({ url: '/api/v1/mock-apis/32/mappings', method: 'DELETE' })
  finish()
  await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ['getRestStubs', '32'] }))
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ['restRequestLogs', '32'] })
})

it('keeps current results and does not retry when access is denied', async () => {
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  request.mockRejectedValue({ isAxiosError: true, response: { status: 403 } })
  const { button, invalidate } = setup()
  fireEvent.click(button)
  expect((await screen.findByRole('alert')).textContent).toContain('Write access')
  expect(request).toHaveBeenCalledTimes(1)
  expect(invalidate).not.toHaveBeenCalled()
})
