import WireProject from './WireProject'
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

const file = new File(['{}'],'export.json',{type:'application/json'})
function upload() { fireEvent.change(screen.getByLabelText('WireMock export or ZIP'),{target:{files:[file]}}) }
it('creates a project and its mappings in one request',async()=>{
  request.mockResolvedValue({data:{id:42, imported:5}})
  mount(<WireProject />)
  upload()
  fill('New project name','Shop')
  click('Create from file')
  expect((await screen.findByText(/Open Shop/)).getAttribute('href')).toBe('/project/42')
  expect(request).toHaveBeenCalledWith(expect.objectContaining({url:'/api/v1/projects/from-wiremock',params:{name:'Shop'},data:file}))
})
it('pins the reviewed export version and requires a new review after a conflict',async()=>{
  request.mockResolvedValueOnce({headers:{etag:'"old"'},data:new Blob()}).mockRejectedValueOnce({isAxiosError:true,response:{status:412}})
  vi.spyOn(window,'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
  mount(<WireProject project="4" />)
  upload()
  click('Read current version')
  await screen.findByText('Download current mappings')
  click('Replace all mappings')
  expect(request).toHaveBeenCalledTimes(1)
  click('Replace all mappings')
  await waitFor(()=>expect(screen.getByRole('alert').textContent).toContain('project changed'))
  expect(request.mock.calls[1][0].headers['If-Match']).toBe('"old"')
  expect(screen.queryByText('Download current mappings')).toBeNull()
})
