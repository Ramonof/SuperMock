import { act } from '@testing-library/react'
import MappingManager from './MappingManager'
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

const open=()=>mount(<MappingManager project="2" refresh={async()=>{}} />)
const result={data:{mappings:[{id:'16',name:'Shop'}],meta:{total:1}}}
it('scopes metadata search and deletion to the reviewed criteria',async()=>{
  request.mockResolvedValue(result)
  const confirm=vi.spyOn(window,'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
  open()
  fill('Mapping identifiers','projects')
  fireEvent.click(screen.getByText('Search by metadata'))
  fill('Metadata path','$.suite')
  fill('Value equals','shop')
  click('Find mappings')
  await screen.findByText('Edit Shop')
  click('Delete by metadata')
  expect(request).toHaveBeenCalledOnce()
  click('Delete by metadata')
  await screen.findByText('Mappings updated.')
  expect(confirm).toHaveBeenCalledTimes(2)
  expect(request.mock.calls[1][0]).toMatchObject({url:'/api/v1/projects/2/mappings/remove-by-metadata',data:request.mock.calls[0][0].data})
  expect(JSON.parse(request.mock.calls[0][0].data)).toEqual({matchesJsonPath:{expression:'$.suite',equalTo:'shop'}})
})
it('removes only selected IDs and clears the stale list',async()=>{
  vi.spyOn(window,'confirm').mockReturnValue(true)
  request.mockResolvedValue(result)
  open()
  click('List mappings')
  fireEvent.click(await screen.findByRole('checkbox',{name:/Shop/}))
  click('Delete selected (1)')
  await waitFor(()=>expect(screen.queryByText('Edit Shop')).toBeNull())
  expect(request.mock.calls[1][0]).toMatchObject({url:'/api/v1/mock-apis/2/mappings/remove',data:{mappings:[{id:'16'}]}})
})
it('validates new mappings and preserves literal numbers when saving',async()=>{
  open()
  click('New mapping')
  fill('WireMock mapping (JSON)','{}')
  click('Save mapping')
  await screen.findByRole('alert')
  expect(request).not.toHaveBeenCalled()
  const rule='{"request":{"method":"GET"},"response":{"jsonBody":{"n":999999999999999999}}}'
  fill('WireMock mapping (JSON)',rule)
  fireEvent.click(screen.getByRole('checkbox',{name:'Temporary mapping'}))
  click('Save mapping')
  await screen.findByText('Mappings updated.')
  expect(request.mock.calls[0][0]).toMatchObject({method:'POST',data:rule.replace('{','{"persistent":false,')})
})
it('requires confirmation for reset and persistence',async()=>{
  vi.spyOn(window,'confirm').mockReturnValue(false)
  open()
  await act(async()=>click('Reset temporary mappings'))
  await act(async()=>click('Keep temporary mappings'))
  expect(request).not.toHaveBeenCalled()
})
