import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import MockAssistant from './MockAssistant'
import type { RestStub } from './RestStubList'

const api = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({default: api}))
vi.mock('@/main', () => ({BASE_URL: '/api/v1'}))
afterEach(() => {cleanup(); api.mockReset()})

const root = '/api/v1/projects/7'
const draft = {name: 'Products', method: 'GET', path: '/products', status: 200, body: '{"ok":true}'}
const stub = {id: 4, type: 'json', name: 'A', project_id: '7', path: '/a', method: 'GET', response_status: 201,
    response_body: '{}', response_headers: '{"X-Private":"secret"}', request_conditions: {metadata: {tag: 'keep'}}} as unknown as RestStub

function open() {
    const refresh = vi.fn().mockResolvedValue(undefined)
    render(<QueryClientProvider client={new QueryClient()}>
        <MockAssistant project="7" stubs={[stub]} refresh={refresh} />
    </QueryClientProvider>)
    fireEvent.click(screen.getByText('AI assistant'))
    return refresh
}
async function generate(data: unknown) {
    api.mockResolvedValueOnce({ data })
    fireEvent.click(screen.getByText('Generate draft'))
    await screen.findByText(/Review /)
    expect(api).toHaveBeenCalledTimes(1)
}
it('sends only instructions and waits for review before creating', async () => {
    const refresh = open()
    fireEvent.change(screen.getByLabelText('Instructions'), {target:{value:'Make products'}})
    await generate(draft)
    expect(api).toHaveBeenCalledWith({method:'POST', url:root+'/assistant', data:{task:'stub', prompt:'Make products'}})
    fireEvent.click(screen.getByText('Save draft'))
    await waitFor(() => expect(refresh).toHaveBeenCalled())
    expect(api).toHaveBeenLastCalledWith(expect.objectContaining({method:'POST', url:root+'/stub',
        data:expect.objectContaining({type:'json', path:'/products', response_body:draft.body})}))
})
it('preserves headers and matchers locally when editing a selected JSON stub', async () => {
    const refresh = open()
    fireEvent.change(screen.getByLabelText('Target'), {target:{value:'4'}})
    await generate(draft)
    expect(JSON.stringify(api.mock.calls[0])).not.toContain('secret')
    api.mockResolvedValueOnce({data:stub})
    fireEvent.click(screen.getByText('Update stub'))
    await waitFor(() => expect(refresh).toHaveBeenCalled())
    expect(api).toHaveBeenLastCalledWith(expect.objectContaining({method:'PUT',url:root+'/stub/4',
        data:expect.objectContaining({request_conditions:stub.request_conditions,response_headers:stub.response_headers})}))
})
it('allows refining and cancelling without saving generated data', async () => {
    open()
    fireEvent.change(screen.getByLabelText('Instructions'), {target:{value:'Make products'}})
    await generate(draft)
    fireEvent.click(screen.getByText('Refine draft'))
    expect(screen.queryByText('Save draft')).toBeNull()
    fireEvent.click(screen.getByText('Cancel'))
    expect(api).toHaveBeenCalledTimes(1)
})
it.each(['csv','collection'])('saves approved %s drafts through the project API', async task => {
    open()
    fireEvent.change(screen.getByLabelText('Draft type'),{target:{value:task}})
    fireEvent.change(screen.getByLabelText('Instructions'),{target:{value:'Sample orders'}})
    await generate(task==='csv' ? {name:'orders', body:'id\n1\n'} :
        {name:'orders',path:'/orders',request:'{}',body:'{"id":1}',identifier:'id'})
    fireEvent.click(screen.getByText('Save draft'))
    await screen.findByText('Saved orders.')
    const save = api.mock.calls[1][0]
    if (task==='csv') expect(save).toMatchObject({url:root+'/csv-sources/orders',method:'POST',data:'id\n1\n'})
    else {
        expect(save.url).toBe(root+'/wiremock')
        expect(save.data.mappings).toHaveLength(7)
        expect(save.data.mappings[0].metadata.supermockStateOperations[0].operation).toBe('SET')
    }
})
