import type { ReactNode } from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import MatchedStub from './MatchedStub'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ params, children }: { params: { projectId: string, stubId: string }, children: ReactNode }) =>
    <a href={'/project/' + params.projectId + '/rest/stubs/' + params.stubId}>{children}</a>,
}))
afterEach(cleanup)

const names = new Map([[7, 'Order lookup']])

it('opens the recorded HTTP stub in the current project by ID', () => {
  render(<MatchedStub project="2" entry={{ matched: true, stub_id: 7 }} names={names} />)
  expect(screen.getByText('Order lookup')).toBeTruthy()
  expect(screen.getByRole('link', { name: 'Open stub #7' }).getAttribute('href')).toBe('/project/2/rest/stubs/7')
})

it('does not confuse a successful gRPC call with an HTTP stub of the same ID', () => {
  render(<MatchedStub project="2" entry={{ matched: true, grpc_code: 0, grpc_stub_id: 7 }} names={names} />)
  expect(screen.getByText('Matched gRPC stub #7')).toBeTruthy()
  expect(screen.queryByRole('link')).toBeNull()
})

it('omits unmatched requests and avoids dangling links for deleted or unavailable stubs', () => {
  const { container, rerender } = render(<MatchedStub project="2" entry={{ matched: false }} names={names} />)
  expect(container.textContent).toBe('')
  rerender(<MatchedStub project="2" entry={{ matched: true, stub_id: null }} names={names} />)
  expect(screen.getByText('Matched stub unavailable')).toBeTruthy()
  rerender(<MatchedStub project="2" entry={{ matched: true, stub_id: 9 }} names={names} />)
  expect(screen.getByText('Matched HTTP stub #9')).toBeTruthy()
  expect(screen.queryByRole('link')).toBeNull()
})
