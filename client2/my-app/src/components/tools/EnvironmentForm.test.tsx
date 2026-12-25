import EnvironmentForm from './EnvironmentForm'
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

it('prevents duplicate services and opens all projects in the resulting profile', async () => {
  request.mockResolvedValue({data:{services:{one:{cloud_id:12},two:{cloud_id:15}}}})
  const refresh = vi.spyOn(mount(<EnvironmentForm />),'invalidateQueries')
  fill('Profile name','qa')
  fill('Service key','one')
  fill('Service name','One')
  click('Add service')
  fill('Service key',' one ',1)
  fill('Service name','Two',1)
  click('Create environment')
  expect(request).not.toHaveBeenCalled()
  fill('Service key','two',1)
  click('Create environment')
  await waitFor(() => expect(refresh).toHaveBeenCalledWith({queryKey:['projects']}))
  expect(request).toHaveBeenCalledWith({url:'/api/v1/environments',method:'POST',data:{profile:'qa',services:{one:'One',two:'Two'}}})
  expect((await screen.findByText('Open two · #15')).getAttribute('href')).toBe('/project/15')
})
it('preserves entries on conflict', async () => {
  request.mockRejectedValue({isAxiosError:true,response:{status:409,data:'Project already exists'}})
  mount(<EnvironmentForm />)
  fill('Profile name','qa')
  fill('Service key','one')
  fill('Service name','One')
  click('Create environment')
  await screen.findByText('Project already exists')
  expect(screen.getByDisplayValue('One')).toBeTruthy()
})
