import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { mockBaseURL } from './ProjectItem'
import ProjectList from './ProjectList'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: 'https://demo.example:8443/team/api/v1' }))
vi.mock('@/context/auth', () => ({ useAuth: () => ({ user: { id: 7, user: 'sam' } }) }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, params }: { children: ReactNode, params: { projectId: string } }) =>
    <a href={'/project/' + params.projectId}>{children}</a>,
}))
afterEach(() => { cleanup(); request.mockReset() })

const project = { id: 41, name: 'Inventory', role: 'write', createdDate: '2026-01-01', protocols: ['http', 'grpc'] }
const empty = { data: { mockApis: [], meta: { start: 0, end: 0, total: 0, totalPages: 0 } } }
const first = { data: { mockApis: [project], meta: { start: 1, end: 20, total: 21, totalPages: 2 } } }

function setup() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><ProjectList /></QueryClientProvider>)
}
function change(name: string, value: string) {
  fireEvent.change(screen.getByLabelText(name), { target: { value } })
}

it('shows the public HTTP address, mixed protocols and effective role, keeping deployment prefixes', async () => {
  request.mockResolvedValue(first)
  setup()
  const link = await screen.findByRole('link')
  expect(link.getAttribute('href')).toBe('/project/41')
  expect(link.textContent).toContain('https://demo.example:8443/team/projects/41')
  expect(link.textContent).toMatch(/HTTP.*gRPC.*Write/)
  expect(mockBaseURL('http://user:password@demo/api/v1/?token=hidden', 3)).toBe('http://demo/projects/3')
  expect(mockBaseURL('https://example.org/control', 3)).toBeUndefined()
  expect(mockBaseURL('bad url', 3)).toBeUndefined()
})

it('pages on the server, combines filters and returns to the first page when the search changes', async () => {
  request.mockResolvedValueOnce(first).mockResolvedValueOnce({ data: {
    mockApis: [{ ...project, id: 42, name: 'Orders' }], meta: { start: 21, end: 21, total: 21, totalPages: 2 },
  } }).mockResolvedValue(empty)
  setup()
  fireEvent.click(await screen.findByText('Next projects'))
  await screen.findByText('Orders')
  expect(request.mock.calls[1][0].params.page).toBe(2)
  expect((screen.getByText('Next projects') as HTMLButtonElement).disabled).toBe(true)
  change('Project protocol', 'grpc')
  await screen.findByText('No projects match these filters.')
  change('My project role', 'read')
  change('Sort projects', 'name')
  change('Search projects', 'de')
  change('Search projects', ' demo ')
  await waitFor(() => expect(request.mock.calls.at(-1)?.[0]).toMatchObject({
    url: 'https://demo.example:8443/team/api/v1/users/self/apis',
    params: { page: 1, role: 'read', protocol: 'grpc', sort: 'name', q: 'demo' },
  }))
  expect(request.mock.calls.some(([config]) => config.params.q === 'de')).toBe(false)
  request.mockResolvedValue(first)
  fireEvent.click(screen.getByText('Reset filters'))
  await screen.findByText('Inventory')
  expect(request.mock.calls.at(-1)?.[0].params).toEqual({ page: 1, role: '', protocol: '', sort: '-createdDate', q: '' })
})

it('distinguishes a failed list request from a workspace without projects and retries', async () => {
  request.mockRejectedValueOnce(new Error('offline')).mockResolvedValue(empty)
  setup()
  await screen.findByRole('alert')
  expect(screen.queryByText('Your first project starts here')).toBeNull()
  fireEvent.click(screen.getByText('Retry'))
  await screen.findByText('Your first project starts here')
})

it('cancels stale listing requests when selecting a different protocol', async () => {
  request.mockReturnValueOnce(new Promise(() => {})).mockResolvedValue(first)
  setup()
  change('Project protocol', 'http')
  await screen.findByText('Inventory')
  expect(request.mock.calls[0][0].signal.aborted).toBe(true)
})
