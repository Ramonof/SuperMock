import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { RestStub } from './RestStubList'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import StubBrowser from './StubBrowser'
import type { ContractOperation } from './openapiOperations'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
vi.mock('@/utils/request', () => ({ default: request }))

vi.mock('@chakra-ui/react', () => ({ Select: 'select' }))
afterEach(() => { cleanup(); request.mockReset() })

function stub(id: number, path: string, method = 'GET', url?: unknown) {
  return { id, name: 'Stub ' + id, path, method, request_conditions: url ? { url } : {} } as RestStub
}

function setup(stubs: RestStub[], operations: ContractOperation[] | null = []) {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } })
  if (operations) client.setQueryData(['openapiContract', '7', 'operations'], { revision: '1', operations })
  const view = render(<QueryClientProvider client={client}><StubBrowser project="7" stubs={stubs} renderStub={entry =>
    <a key={entry.id} href={'/stub/' + entry.id}>{entry.name}</a>} /></QueryClientProvider>)
  const toggle = screen.getByRole('button', { name: 'Tree view' })
  const search = (value: string) => fireEvent.change(screen.getByRole('searchbox'), { target: { value } })
  return { ...view, toggle, search }
}

it('groups by segment and method, preserving each variant and the original flat list order', () => {
  const { toggle, container } = setup([stub(1, '/users', 'POST'), stub(2, '/users'), stub(3, '/users'),
    stub(4, '*', 'GET', { pathTemplate: { template: '/users/{id}' } })])
  fireEvent.click(toggle)
  expect(Array.from(container.querySelectorAll('summary'), el => el.textContent)).toEqual(['/users 4', '/{id} 1'])
  const get = screen.getAllByRole('group', { name: 'GET stubs' })[0]
  expect(within(get).getAllByRole('link').map(row => row.textContent)).toEqual(['Stub 2', 'Stub 3'])
  fireEvent.click(toggle)
  expect(screen.getAllByRole('link').map(row => row.textContent)).toEqual(['Stub 1', 'Stub 2', 'Stub 3', 'Stub 4'])
})

it('keeps query values, encoded slashes and regular expressions out of the segment hierarchy', () => {
  const { toggle, container, search } = setup([stub(1, '*', 'GET', { equalTo: '/one%2Ftwo/?next=/other' }),
    stub(2, '*', 'POST', { pathMatches: '^/ab/.+$' }), stub(3, '*'), stub(4, '/')])
  fireEvent.click(toggle)
  const paths = Array.from(container.querySelectorAll('summary'), el => el.textContent)
  expect(paths).toEqual(['/ 1', '/one%2Ftwo 1', '/ 1', 'Any URL 1', 'Regular expressions 1'])
  search('POST /AB')
  expect(screen.getByRole('link').textContent).toBe('Stub 2')
  search('/other')
  expect(screen.getByRole('link').textContent).toBe('Stub 1')
})

it('opens matches under previously closed branches and clears an empty search', () => {
  const { toggle, container, search } = setup([stub(1, '/foo', 'POST'), stub(2, '/foo/bar')])
  fireEvent.click(toggle)
  fireEvent.click(container.querySelector('summary')!)
  expect(container.querySelector('details')?.open).toBe(false)
  search('  gEt  /FOO   stub 2 ')
  expect(container.querySelector('details')?.open).toBe(true)
  expect(screen.getByRole('link').getAttribute('href')).toBe('/stub/2')
  search('missing')
  expect(screen.getByRole('status').textContent).toContain('No HTTP stubs')
  fireEvent.click(screen.getByText('Clear search'))
  expect(screen.getAllByRole('link')).toHaveLength(2)
})

it('bounds deep imported paths without losing their final segments', () => {
  const { toggle, container } = setup([stub(1, '/a'.repeat(1000) + '/last')])
  fireEvent.click(toggle)
  expect(container.querySelectorAll('details')).toHaveLength(8)
  expect(container.querySelectorAll('summary')[7].textContent).toContain('/last')
  expect(screen.getByRole('link')).toBeTruthy()
})

const operation = { method: 'GET', path: '/items/{id}', operationId: 'getItem', summary: 'Find an item', responses: ['200','404'] }

it('shows uncovered operations even for a project without any stubs and loads only in tree view', async () => {
  request.mockResolvedValue({ data: { revision: '4', operations: [{ ...operation, deprecated: true }] } })
  const { toggle } = setup([], null)
  expect(request).not.toHaveBeenCalled()
  fireEvent.click(toggle)
  await screen.findByText('getItem')
  expect(request.mock.calls[0][0]).toMatchObject({ url: '/api/v1/projects/7/openapi-contract', params: { view: 'operations' } })
  expect(screen.getByText(/No stub for this method and path/).textContent).toContain('200, 404')
  expect(screen.getByText(/Deprecated/)).toBeTruthy()
})

it('joins by method and path, retains variants, and searches operation identifiers and summaries', () => {
  const { toggle, search } = setup([stub(1, operation.path), stub(2, '*', 'GET', { equalTo: operation.path + '?currency=usd' }),
    stub(3, '*', 'GET', { matches: operation.path })], [operation, { ...operation, operationId: 'postItem', method: 'POST' }])
  fireEvent.click(toggle)
  expect(screen.getAllByText(/No stub for this method and path/)).toHaveLength(1)
  search('GETitem find')
  expect(screen.getAllByRole('link').map(item => item.textContent)).toEqual(['Stub 1', 'Stub 2'])
  expect(screen.queryByText('postItem')).toBeNull()
  search('stub 2')
  expect(screen.getByText('getItem')).toBeTruthy()
  expect(screen.getByRole('link').textContent).toBe('Stub 2')
})

it('keeps stubs accessible if the contract cannot be read and retries without changing the search', async () => {
  request.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ data: { revision: '6', operations: [operation] } })
  const { toggle, search } = setup([stub(1, '/items')], null)
  fireEvent.click(toggle)
  await screen.findByRole('alert')
  search('items')
  expect(screen.getByRole('link').textContent).toBe('Stub 1')
  fireEvent.click(screen.getByText('Retry operations'))
  await screen.findByText('getItem')
  expect(screen.queryByRole('alert')).toBeNull()
})
