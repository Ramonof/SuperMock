import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import StubAuditHistory from './StubAuditHistory'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
vi.mock('@/context/auth', () => ({ useAuth: () => ({ user: { user: 'alice' } }) }))

afterEach(() => { cleanup(); request.mockReset() })

function show() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
    render(<QueryClientProvider client={client}><StubAuditHistory project="7" /></QueryClientProvider>)
    expect(request).not.toHaveBeenCalled()
    fireEvent.click(screen.getByText('Project change history'))
}

it('loads on expansion and appends older changes using the exact cursor', async () => {
    const row = { id: '9007199254740993', occurred_at: '2026-01-02T00:00:00Z', stub_name: 'Greeting',
        protocol: 'REST', stub_id: 12, action: 'updated', changed_fields: ['response_body'], actor: 'alice' }
    request.mockResolvedValueOnce({ data: { events: [row], next_before: row.id } })
        .mockResolvedValueOnce({ data: { events: [{ ...row, id: '4', resource_type: 'data_source', resource_name: 'Earlier', action: 'created', changed_fields: [] }] } })
    show()
    await screen.findByText('Greeting')
    expect(screen.getByLabelText('Project changes').textContent).toContain('updated by alice')
    expect(screen.getByText(/Changed fields/).textContent).toContain('response_body')
    fireEvent.click(screen.getByRole('button', { name: 'Load older changes' }))
    await screen.findByText('Earlier')
    expect(screen.getAllByRole('listitem')[1].textContent).toContain('CSV data source')
    expect(request.mock.calls[1][0]).toMatchObject({ url: '/api/v1/projects/7/audit-events', params: { scope: 'project', before: row.id } })
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
    expect(screen.queryByRole('button', { name: 'Load older changes' })).toBeNull()
})

it('can refresh after a failed request and distinguishes an empty history', async () => {
    request.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ data: { events: [] } })
    show()
    await screen.findByRole('alert')
    fireEvent.click(screen.getByRole('button', { name: 'Refresh history' }))
    await screen.findByText('No changes recorded.')
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
})

it('requests the whole export, allows retry, and cancels when the history closes', async () => {
    request.mockResolvedValueOnce({ data: { events: [] } })
        .mockRejectedValueOnce(new Error('offline'))
        .mockImplementationOnce(() => new Promise(() => {}))
    show()
    await screen.findByText('No changes recorded.')
    fireEvent.click(screen.getByRole('button', { name: 'Download history (NDJSON)' }))
    expect((await screen.findByRole('alert')).textContent).toContain('Could not download')
    fireEvent.click(screen.getByRole('button', { name: 'Download history (NDJSON)' }))
    expect((screen.getByRole('button', { name: 'Downloading history…' }) as HTMLButtonElement).disabled).toBe(true)
    const config = request.mock.calls[2][0]
    expect(config.params).toEqual({ scope: 'project', format: 'ndjson' })
    expect(config.url).toBe('/api/v1/projects/7/audit-events')
    expect(config.responseType).toBe('blob')
    fireEvent.click(screen.getByText('Project change history'))
    await waitFor(() => expect(config.signal.aborted).toBe(true))
})
