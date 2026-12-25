import HttpHistory from './HttpHistory'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({default:request}))
vi.mock('@/main', () => ({BASE_URL:'/api/v1'}))
afterEach(() => {cleanup(); request.mockReset(); vi.restoreAllMocks()})
function mount(view: ReactNode) {
  const client = new QueryClient({defaultOptions:{queries:{retry:false}}})
  render(<QueryClientProvider client={client}>{view}</QueryClientProvider>)
  return client
}
function fill(label: string, value: string, index=0) {
  fireEvent.change(screen.getAllByLabelText(label)[index], {target:{value}})
}
function click(name: string) { fireEvent.click(screen.getByRole('button',{name})) }

it('deletes only reviewed matches and refreshes the native journal',async()=>{
  const confirm=vi.spyOn(window,'confirm').mockReturnValue(true)
  request.mockResolvedValue({data:{requests:[{id:'a',url:'/old',method:'GET'}]}})
  const refresh=vi.spyOn(mount(<HttpHistory project="4" />),'invalidateQueries')
  fill('Exact URL path','/old')
  click('Find requests')
  await screen.findByText('Delete matching requests')
  fill('Exact URL path','/new')
  expect(screen.queryByText('Delete matching requests')).toBeNull()
  fill('Exact URL path','/old')
  click('Delete matching requests')
  await waitFor(()=>expect(refresh).toHaveBeenCalledWith({queryKey:['restRequestLogs','4']}))
  expect(confirm).toHaveBeenCalledOnce()
  expect(request.mock.calls[1][0]).toMatchObject({url:'/api/v1/mock-apis/4/requests/remove',data:'{"urlPath":"/old"}'})
})
it('counts with extra filters and does not clear when cancelled',async()=>{
  request.mockResolvedValue({data:{count:5}})
  vi.spyOn(window,'confirm').mockReturnValue(false)
  mount(<HttpHistory project="9" />)
  fill('HTTP method','get')
  fill('Additional conditions (JSON)','{"urlPattern":"/v1/.*"}')
  click('Count matches')
  await screen.findByText('5 matches')
  expect(JSON.parse(request.mock.calls[0][0].data)).toEqual({method:'GET',urlPattern:'/v1/.*'})
  fireEvent.click(screen.getByText('Clean up HTTP history'))
  click('Clear HTTP history')
  expect(request).toHaveBeenCalledTimes(1)
})
it('checks event IDs locally before lookup',async()=>{
  mount(<HttpHistory project="1" />)
  fill('Request UUID','../other')
  click('Open event')
  await screen.findByRole('alert')
  expect(request).not.toHaveBeenCalled()
})
