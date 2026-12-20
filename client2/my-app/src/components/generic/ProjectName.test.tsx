import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ProjectName from './ProjectName'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: 'http://localhost:8080/api/v1' }))
vi.mock('@/components/project/HttpRequester', () => ({ default: () => null }))
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks() })

const api = { id: '42', name: 'Orders', description: 'Customer orders', host: 'orders.mock.test', hostname: 'orders', role: 'admin' }
function mount(role = 'admin', overrides = {}) {
  request.mockResolvedValueOnce({ data: { mockApi: { ...api, role, ...overrides } } })
  const client = new QueryClient()
  client.setQueryData(['projects', 'self'], [])
  render(<QueryClientProvider client={client}><ProjectName ProjectId="42" /></QueryClientProvider>)
  return client
}
const edit = async () => fireEvent.click(await screen.findByText('Edit project'))
const change = (field: string, value: string) => fireEvent.change(screen.getByLabelText(field), { target: { value } })
const save = () => fireEvent.click(screen.getByText('Save changes'))

it.each(['read', 'write', ''])('shows the current description without edit controls for role %s', async role => {
  mount(role)
  await screen.findByText('Customer orders')
  expect(screen.queryByText('Edit project')).toBeNull()
})

it('saves changed fields only, refreshes the header and invalidates all project lists', async () => {
  const client = mount()
  await edit()
  const confirm = vi.spyOn(window, 'confirm')
  change('Project name', '  Store  ')
  change('Description', '')
  request.mockResolvedValueOnce({ data: { mockApi: { ...api, name: 'Store', description: undefined } } })
  save()
  await screen.findByRole('heading', {name: 'Store'})
  expect(screen.queryByText('Customer orders')).toBeNull()
  expect(confirm).not.toHaveBeenCalled()
  expect(request).toHaveBeenLastCalledWith({ method: 'PUT', url: 'http://localhost:8080/api/v1/mock-apis/42',
    data: {mockApi: {name: 'Store', description: ''}} })
  expect(client.getQueryState(['projects', 'self'])?.isInvalidated).toBe(true)
})

it('checks subdomains, keeps the draft after a conflict and confirms releasing the address', async () => {
  mount()
  await edit()
  change('Subdomain', 'bad.host')
  expect((screen.getByText('Save changes') as HTMLButtonElement).disabled).toBe(true)
  const confirm = vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValue(true)
  change('Subdomain', 'New')
  save()
  expect(request).toHaveBeenCalledTimes(1)
  expect(confirm).toHaveBeenCalledWith(expect.stringContaining('orders.mock.test'))
  request.mockRejectedValueOnce({isAxiosError: true, response: {status: 409}})
  save()
  await screen.findByRole('alert')
  expect(request.mock.calls[1][0].data.mockApi).toEqual({hostname: 'new'})
  expect(screen.getByDisplayValue('New')).toBeTruthy()
  change('Subdomain', '')
  request.mockResolvedValueOnce({data: {mockApi: {...api, host: undefined, hostname: undefined}}})
  save()
  await waitFor(() => expect(screen.queryByText('HTTP mock URL')).toBeNull())
  expect(request.mock.calls[2][0].data.mockApi).toEqual({hostname: ''})
})

it('discards edits on cancel and counts Unicode characters', async () => {
  mount()
  await edit()
  change('Description', '😀'.repeat(4097))
  expect((screen.getByText('Save changes') as HTMLButtonElement).disabled).toBe(true)
  change('Description', '😀'.repeat(4096))
  expect((screen.getByText('Save changes') as HTMLButtonElement).disabled).toBe(false)
  fireEvent.click(screen.getByText('Cancel'))
  await edit()
  expect(screen.getByDisplayValue('Customer orders')).toBeTruthy()
  expect(request).toHaveBeenCalledTimes(1)
})

it('uses the public scheme and port instead of the internal management URL', async () => {
  mount('read', { baseUrl: 'https://orders.mock.test:9443' })
  await screen.findByText('https://orders.mock.test:9443')
  expect(screen.queryByText('http://orders.mock.test:8080')).toBeNull()
})

it('shows a configured path for projects without a subdomain', async () => {
  mount('write', { host: undefined, hostname: undefined, baseUrl: 'https://api.example.org/projects/42' })
  await screen.findByText('https://api.example.org/projects/42')
})

it('derives the address from the management port for older servers', async () => {
  mount('read')
  await screen.findByText('http://orders.mock.test:8080')
})
