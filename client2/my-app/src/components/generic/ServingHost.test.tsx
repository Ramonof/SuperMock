import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor, cleanup } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ServingHost from './ServingHost'

const api = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({default: api}))
vi.mock('@/main', () => ({BASE_URL: '/api/v1'}))
afterEach(() => { cleanup(); api.mockReset() })

it('moves only on confirmation and refreshes the published URL', async () => {
    const query = new QueryClient()
    const refresh = vi.spyOn(query, 'invalidateQueries')
    render(<QueryClientProvider client={query}><ServingHost id="42" project={{
        name:'example',mockHost:'default',availableMockHosts:[{id:'default',domain:'mock.localhost'},{id:'edge',domain:'edge.localhost'}]
    }}/></QueryClientProvider>)
    fireEvent.change(screen.getByRole('combobox'),{target:{value:'edge'}})
    expect(api).not.toHaveBeenCalled()
    fireEvent.click(screen.getByText('Move API'))
    await waitFor(() => expect(refresh).toHaveBeenCalledWith({queryKey:['projectName','42']}))
    expect(api).toHaveBeenCalledWith({method:'PUT',url:'/api/v1/mock-apis/42/host',data:{mockHost:'edge'}})
})
