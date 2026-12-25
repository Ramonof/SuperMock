import ImportJobs from './ImportJobs'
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

const id='56192c69-12de-4f4e-9bc7-bcaab55d5fee'
function open(){
  const refresh=vi.fn().mockResolvedValue(undefined)
  mount(<ImportJobs project="8" refresh={refresh} />)
  fireEvent.change(screen.getByLabelText('Source file'),{target:{files:[new File(['{}'],'source.json')]}})
  return refresh
}
it('uploads once, polls the same project and refreshes results',async()=>{
  request.mockResolvedValueOnce({data:{job:{id}}}).mockResolvedValueOnce({data:{job:{id,status:'COMPLETE',outcome:{mappings:[{}]}}}})
  const refresh=open()
  fill('Duplicate requests','ignore')
  click('Start import')
  await screen.findByText('1 mappings imported.')
  expect(JSON.parse(request.mock.calls[0][0].data.get('config'))).toEqual({import:{syncTimeout:'PT0S',duplicatePolicy:'ignore'}})
  expect(request.mock.calls[1][0].url).toBe('/api/v1/mock-apis/8/jobs/'+id)
  expect(refresh).toHaveBeenCalledOnce()
})
it('looks up job errors without submitting a file',async()=>{
  request.mockResolvedValueOnce({data:{job:{id,status:'ERROR',outcome:{errors:[{detail:'Route conflict'}]}}}})
  open()
  fill('Import job ID',id)
  click('Check status')
  await screen.findByText('Route conflict')
  expect(request).toHaveBeenCalledTimes(1)
})
it('can merge recorded mappings into a specific scenario session',async()=>{
  request.mockResolvedValueOnce({data:{changed:2}})
  open()
  fill('Import mode','recording')
  fill('Duplicate requests','create_scenarios')
  fill('Recording session ID',id)
  click('Apply recording')
  await waitFor(()=>expect(screen.getByRole('status').textContent).toContain('2 mappings'))
  expect(request.mock.calls[0][0]).toMatchObject({url:'/api/v1/projects/8/wiremock/recordings',params:{duplicatePolicy:'create_scenarios',session:id}})
})
