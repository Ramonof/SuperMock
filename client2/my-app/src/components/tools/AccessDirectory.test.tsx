import AccessDirectory from './AccessDirectory'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({default:request}))
vi.mock('@/context/auth', () => ({useAuth:()=>({user:{id:11}})}))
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

it('keeps the selected account when opening projects assigned to one of their teams',async()=>{
  request.mockResolvedValueOnce({data:{mockApis:[]}}).mockResolvedValueOnce({data:{teams:[{id:2,name:'Mobile'}]}}).mockResolvedValueOnce({data:{mockApis:[{id:17,name:'Shop',role:'write'}]}})
  mount(<AccessDirectory account="7" />)
  await screen.findByText('No resources found.')
  fill('Resources','teams')
  await screen.findByText('Projects assigned to Mobile')
  expect(request.mock.calls[1][0]).toMatchObject({url:'/api/v1/users/7/teams',params:{q:''}})
  click('Projects assigned to Mobile')
  expect((await screen.findByText('Open project')).getAttribute('href')).toBe('/project/17')
  expect(request.mock.calls[2][0]).toMatchObject({url:'/api/v1/users/7/apis',params:{subjectType:'team',subjectId:2}})
})
it.each([['self',11],['7',7]] as const)('filters direct grants for %s and clears the filter outside projects',async(account,id)=>{
  request.mockResolvedValueOnce({data:{mockApis:[]}})
    .mockResolvedValueOnce({data:{mockApis:[{id:3,name:'Direct project'}]}})
    .mockResolvedValueOnce({data:{dataSources:[]}})
  mount(<AccessDirectory account={account} />)
  await screen.findByText('No resources found.')
  fireEvent.click(screen.getByLabelText('Only projects assigned directly to this user'))
  await screen.findByText('Open project')
  expect(request.mock.calls[1][0]).toMatchObject({url:'/api/v1/users/'+account+'/apis',params:{subjectType:'user',subjectId:id,page:1}})
  fill('Resources','data-sources')
  await screen.findByText('No resources found.')
  expect(request.mock.calls[2][0].params).toEqual({page:1,limit:20,q:''})
})

it('reads the current host catalogue and clears previous results on an access error',async()=>{
  request.mockResolvedValueOnce({data:{mockApis:[]}}).mockResolvedValueOnce({data:{mockHosts:[{id:'edge',domain:'edge.test'}]}})
    .mockRejectedValueOnce({isAxiosError:true,response:{status:403}})
  mount(<AccessDirectory />)
  await screen.findByText('No resources found.')
  fill('Resources','hosts')
  await screen.findByText('edge.test')
  fill('Resources','data-sources')
  await waitFor(()=>expect(screen.getByRole('alert').textContent).toContain('permission'))
  expect(screen.queryByText('edge.test')).toBeNull()
})
