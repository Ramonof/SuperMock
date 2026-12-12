import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ProjectVersions from './ProjectVersions'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
vi.mock('@/context/auth', () => ({ useAuth: () => ({ user: { user: 'alice' } }) }))
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks() })

it.each([
    ['chaos', 'Chaos settings', 'Reset chaos settings to project defaults?'],
    ['delay', 'Response delay', 'Reset response delay to project defaults?'],
    ['journal_settings', 'Journal settings', 'Reset journal settings to project defaults?'],
    ['graphql', 'GraphQL schema', 'Remove the GraphQL schema from this project?'],
    ['openapi', 'OpenAPI contract', 'Remove the OpenAPI contract from this project?'],
    ['rate_limit', 'Rate limit', 'Delete Rate limit “daily” to match the displayed before state?'],
])('explains the effect of restoring an empty %s state', async (asset, label, prompt) => {
        const name = asset === 'rate_limit' ? 'daily' : ''
        const change = { asset, key: name || 'project', name, action: 'created', after: { value: true } }
        const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
        request.mockResolvedValueOnce({data: { versions: [{ id: '7', created_at: '2026-01-03', change_count: 1 }] }})
            .mockResolvedValue({data: {head: '9', changes: [change]}})
        const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
        render(<QueryClientProvider client={client}><ProjectVersions project="2" /></QueryClientProvider>)
        fireEvent.click(screen.getByText('API versions'))
        fireEvent.change(await screen.findByLabelText('Version'), {target: {value: '7'}})
        fireEvent.click(await screen.findByRole('button', {name: [label, name, 'created'].filter(Boolean).join(' · ')}))
        fireEvent.click(await screen.findByRole('button', {name: 'Restore before state'}))
        expect(confirm).toHaveBeenCalledWith(prompt)
        expect(request).toHaveBeenCalledTimes(3)
    })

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

it('asks before deleting a stub and reports a stale restore without hiding the comparison', async () => {
    const change = { asset: 'rest_stub', key: '7', name: 'Greeting', action: 'created', current_side: 'after', after: { body: 'new' } }
    const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    request.mockResolvedValueOnce({ data: { versions: [{ id: '13', created_at: '2026-01-01', change_count: 1 }] } })
        .mockResolvedValueOnce({ data: { head: '15', changes: [change] } })
        .mockResolvedValueOnce({ data: { head: '15', changes: [change] } })
        .mockRejectedValueOnce({ isAxiosError: true, response: { status: 409 } })
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: 0 } } })
    render(<QueryClientProvider client={client}><ProjectVersions project="2" /></QueryClientProvider>)
    fireEvent.click(screen.getByText('API versions'))
    fireEvent.change(await screen.findByLabelText('Version'), { target: { value: '13' } })
    fireEvent.click(await screen.findByRole('button', { name: 'REST stub · Greeting · created' }))
    const restore = await screen.findByRole('button', { name: 'Restore before state' })
    expect(screen.queryByRole('button', { name: 'Restore after state' })).toBeNull()
    fireEvent.click(restore)
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining('Delete REST stub “Greeting”'))
    expect(request).toHaveBeenCalledTimes(3)
    fireEvent.click(restore)
    expect((await screen.findByRole('alert')).textContent).toContain('Refresh versions')
    expect(request.mock.calls[3][0]).toMatchObject({ method: 'POST', url: '/api/v1/projects/2/versions/13/restore',
        data: { head: '15', side: 'before', key: '7', asset: 'rest_stub' } })
    expect(screen.getByRole('table')).toBeDefined()
})

it('restores the whole project only after confirming a comparison with latest', async () => {
    const confirm = vi.spyOn(window,'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
    const changes = [{asset:'graphql',key:'project',name:'',action:'deleted'}, {asset:'rest_stub',key:'1',name:'Stock',action:'updated'}]
    request.mockImplementation(async config => {
        if (config.method === 'POST') throw {isAxiosError:true,response:{status:409}}
        if (config.url.endsWith('/versions')) return {data:{versions:[{id:'13',created_at:'2026-01-01',change_count:2}]}}
        return {data:{head:'19',changes}}
    })
    const client = new QueryClient({defaultOptions:{queries:{retry:false,gcTime:0}}})
    render(<QueryClientProvider client={client}><ProjectVersions project="2" /></QueryClientProvider>)
    fireEvent.click(screen.getByText('API versions'))
    fireEvent.change(await screen.findByLabelText('Version'),{target:{value:'13'}})
    await screen.findByRole('list',{name:'Version changes'})
    expect(screen.queryByRole('button',{name:'Restore all changes'})).toBeNull()
    fireEvent.click(screen.getByLabelText('Compare with latest'))
    const all = await screen.findByRole('button',{name:'Restore all changes'})
    fireEvent.click(all)
    expect(confirm).toHaveBeenCalledWith('Restore all 2 changed assets to version #13?')
    expect(request.mock.calls.some(([config])=>config.method==='POST')).toBe(false)
    fireEvent.click(all)
    expect((await screen.findByRole('alert')).textContent).toContain('Refresh versions')
    expect(request.mock.calls.at(-1)?.[0]).toMatchObject({method:'POST',url:'/api/v1/projects/2/versions/13/restore',data:{scope:'project',head:'19'}})
})
