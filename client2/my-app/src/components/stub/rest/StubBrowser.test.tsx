import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { RestStub } from './RestStubList'
import StubBrowser from './StubBrowser'

vi.mock('@chakra-ui/react', () => ({ Select: 'select' }))
afterEach(cleanup)

function stub(id: number, path: string, method = 'GET', url?: unknown) {
  return { id, name: 'Stub ' + id, path, method, request_conditions: url ? { url } : {} } as RestStub
}

function setup(stubs: RestStub[]) {
  const view = render(<StubBrowser stubs={stubs} renderStub={entry =>
    <a key={entry.id} href={'/stub/' + entry.id}>{entry.name}</a>} />)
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
