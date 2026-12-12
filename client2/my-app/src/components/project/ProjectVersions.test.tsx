import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ProjectVersions from './ProjectVersions'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
vi.mock('@/context/auth', () => ({ useAuth: () => ({ user: { user: 'alice' } }) }))
afterEach(() => { cleanup(); request.mockReset() })

it('loads on expansion, fetches only selected payloads and changes the comparison', async () => {
    const id = '9007199254740993'
    const change = { asset: 'rest_stub', key: '7', name: 'Greeting', action: 'updated' }
    request.mockResolvedValueOnce({ data: { versions: [{ id, created_at: '2026-01-01', change_count: 1 }] } })
        .mockResolvedValueOnce({ data: { head: id, changes: [change] } })
        .mockResolvedValueOnce({ data: { head: id, changes: [{ ...change, before: { path: '/same', body: 'old' }, after: { path: '/same', body: 'new' } }] } })
        .mockResolvedValueOnce({ data: { head: id, changes: [] } })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
    render(<QueryClientProvider client={client}><ProjectVersions project="2" /></QueryClientProvider>)
    expect(request).not.toHaveBeenCalled()
    fireEvent.click(screen.getByText('API versions'))
    fireEvent.change(await screen.findByLabelText('Version'), { target: { value: id } })
    fireEvent.click(await screen.findByRole('button', { name: 'REST stub · Greeting · updated' }))
    const table = await screen.findByRole('table', { name: 'Changed version fields' })
    expect(within(table).getByText('old')).toBeDefined()
    expect(within(table).queryByText('/same')).toBeNull()
    expect(request.mock.calls[2][0]).toMatchObject({ url: '/api/v1/projects/2/versions/' + id, params: { asset: 'rest_stub', key: '7' } })
    fireEvent.click(screen.getByLabelText('Compare with latest'))
    await screen.findByText('No differences.')
    expect(screen.queryByRole('table')).toBeNull()
    expect(request.mock.calls[3][0].params.compare).toBe('latest')
})
