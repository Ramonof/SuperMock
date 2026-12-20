import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import OperationStubForm from './OperationStubForm'
import { operationDraft } from './openapiOperations'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('./RestStubForm', () => ({
  default: ({ initial }: { initial: ReturnType<typeof operationDraft> }) => <output>{JSON.stringify(initial)}</output>,
}))
afterEach(() => { cleanup(); request.mockReset() })

const op = { method: 'POST', path: '/orders/{id}', operationId: 'placeOrder', responses: ['404', '201', 'default'] }
function setup(operation: string) {
  const client = new QueryClient()
  render(<QueryClientProvider client={client}><OperationStubForm project="73" operation={operation} /></QueryClientProvider>)
}

it('loads the current project and initializes a draft without sending a write request', async () => {
  request.mockResolvedValue({ data: { operations: [op] } })
  setup('POST /orders/{id}')
  const draft = JSON.parse((await screen.findByText(/placeOrder/)).textContent!)
  expect(draft).toEqual({ method: 'POST', path: op.path, name: 'placeOrder', status: 201 })
  expect(request).toHaveBeenCalledTimes(1)
  expect(request.mock.calls[0][0]).toEqual({
    url: '/api/v1/projects/73/openapi-contract', params: { view: 'operations' }, signal: expect.anything(),
  })
})

it('prefers explicit success codes, then ranges, and falls back to the method and path for unnamed operations', () => {
  expect(operationDraft({ ...op, operationId: '', responses: ['default', '422'] })).toMatchObject({
    name: 'POST /orders/{id}', status: 422,
  })
  expect(operationDraft({ ...op, responses: ['2XX', '400'] }).status).toBe(200)
  expect(operationDraft({ ...op, responses: ['204', '202', 'default'] }).status).toBe(202)
  expect(operationDraft({ ...op, responses: ['default'] }).status).toBe(200)
})

it.each(['POST /removed', 'GET /orders/{id}', 'CONNECT /orders/{id}'])('rejects an unavailable operation %s', async key => {
  request.mockResolvedValue({ data: { operations: [op, { ...op, method: 'CONNECT' }] } })
  setup(key)
  expect((await screen.findByRole('alert')).textContent).toContain('operation is unavailable')
  expect(screen.queryByText(/placeOrder/)).toBeNull()
})

it('retries a failed read before showing the form', async () => {
  request.mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ data: { operations: [op] } })
  setup('POST /orders/{id}')
  fireEvent.click(await screen.findByText('Retry'))
  await screen.findByText(/placeOrder/)
})

it('opens a TRACE operation as an editable draft', async () => {
  request.mockResolvedValue({ data: { operations: [{ ...op, method: 'TRACE', operationId: 'diagnose' }] } })
  setup('TRACE /orders/{id}')
  expect(JSON.parse((await screen.findByText(/diagnose/)).textContent!)).toMatchObject({ method: 'TRACE', path: op.path })
})
