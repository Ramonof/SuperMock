import TemplateLibrary from './TemplateLibrary'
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

const item={slug:'shop',name:'Shop'}
async function preview(){
  request.mockResolvedValueOnce({data:{templates:[item]}}).mockResolvedValueOnce({data:{revision:'first',actions:[{...item,action:'create'}]}})
  mount(<TemplateLibrary />)
  await screen.findByText('Shop · shop')
  fireEvent.change(screen.getByLabelText('Template file'),{target:{files:[{text:async()=>JSON.stringify(item)}]}})
  click('Preview changes')
  await screen.findByText('Publish changes')
  expect(request.mock.calls[1][0].data).toEqual({templates:[item],dryRun:true,prune:false})
}
it('publishes only a confirmed plan with its revision',async()=>{
  await preview()
  vi.spyOn(window,'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
  request.mockResolvedValue({data:{templates:[item]}})
  click('Publish changes')
  expect(request).toHaveBeenCalledTimes(2)
  click('Publish changes')
  await screen.findByText('Catalogue updated.')
  expect(request.mock.calls[2][0].data).toEqual({templates:[item],revision:'first',dryRun:false,prune:false})
})
it('invalidates the plan when deletion is enabled and exports a selected template',async()=>{
  await preview()
  fireEvent.click(screen.getByRole('checkbox'))
  expect(screen.queryByText('Publish changes')).toBeNull()
  fill('Catalogue entry','shop')
  request.mockRejectedValueOnce(new Error('Export unavailable'))
  click('Download JSON')
  await waitFor(()=>expect(screen.getByRole('alert').textContent).toBe('Export unavailable'))
  expect(request.mock.calls[2][0].url).toBe('/api/v1/api-templates/shop')
})
