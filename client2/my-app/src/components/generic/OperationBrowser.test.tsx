import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { OperationList, operationURL } from './OperationBrowser'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/main', () => ({BASE_URL: '/api/v1'}))
vi.mock('@/utils/request', () => ({default: request}))
afterEach(() => {cleanup();vi.restoreAllMocks();request.mockReset()})

it('encodes parameters and never allows navigation outside management routes', () => {
  expect(operationURL('/projects/{id}',{id:'a ?#'},'q=a b&q=c')).toBe('/api/v1/projects/a%20%3F%23?q=a+b&q=c')
  for(const id of ['..','.','../x','x/y','']) expect(()=>operationURL('/projects/{id}',{id},'')).toThrow()
  expect(()=>operationURL('//example.com',{},'')).toThrow()
})

function mount() {
  request.mockResolvedValueOnce({data:[{path:'/projects/{project_id}/requests',method:'GET'},{path:'/projects/{project_id}',method:'DELETE'}]})
  render(<QueryClientProvider client={new QueryClient()}><OperationList project="42" /></QueryClientProvider>)
}

it('filters live operations and sends only the selected project request',async()=>{
  mount()
  await screen.findByText('2 operations')
  fireEvent.change(screen.getByLabelText('Search operations'),{target:{value:'requests'}})
  expect(screen.queryByRole('button',{name:/DELETE/})).toBeNull()
  fireEvent.click(screen.getByRole('button',{name:/GET/}))
  expect(request).toHaveBeenCalledTimes(1)
  request.mockResolvedValueOnce({status:403,data:{size:6,type:'text/plain',slice:()=>({text:async()=>'Denied'})}})
  fireEvent.click(screen.getByText('Send request'))
  expect(await screen.findByText('HTTP 403')).toBeTruthy()
  expect(request).toHaveBeenLastCalledWith(expect.objectContaining({url:'/api/v1/projects/42/requests',method:'GET'}))
})

it('does not submit invalid JSON or an unconfirmed mutation',async()=>{
  mount()
  fireEvent.click(await screen.findByRole('button',{name:/DELETE/}))
  const confirm=vi.spyOn(window,'confirm').mockReturnValue(false)
  fireEvent.change(screen.getByLabelText('Request body'),{target:{value:'{'}})
  fireEvent.click(screen.getByText('Send request'))
  expect(confirm).not.toHaveBeenCalled()
  fireEvent.change(screen.getByLabelText('Request body'),{target:{value:''}})
  fireEvent.click(screen.getByText('Send request'))
  expect(confirm).toHaveBeenCalledOnce()
  expect(request).toHaveBeenCalledTimes(1)
})
