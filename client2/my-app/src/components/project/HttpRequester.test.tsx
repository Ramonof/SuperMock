import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import { ShortcutButton, ShortcutProvider } from '@/components/generic/Shortcuts'
import HttpRequester from './HttpRequester'

const request = vi.hoisted(() => vi.fn())
vi.mock('@/utils/request', () => ({ default: request }))
vi.mock('@/main', () => ({ BASE_URL: '/api/v1' }))
afterEach(() => { cleanup(); request.mockReset() })

function panel() {
  const cache = new QueryClient()
  const refresh = vi.spyOn(cache, 'invalidateQueries')
  const view = render(<QueryClientProvider client={cache}><ShortcutProvider>
    <ShortcutButton projects={vi.fn()} sources={vi.fn()} />
    <HttpRequester project="7" />
  </ShortcutProvider></QueryClientProvider>)
  const element = document.getElementById('http-test-panel')!
  element.scrollIntoView = vi.fn()
  fireEvent.keyDown(document.body, { shiftKey: true, key: 'T' })
  expect(document.activeElement).toBe(element)
  return { view, refresh }
}

function change(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

it('sends method, path, repeated headers and body, then shows errors from the mock as data', async () => {
  request.mockResolvedValue({ data: {status: 422, headers: {'X-Tag': ['one','two']}, body: '<b>unsafe</b>', elapsedMs: 18} })
  const { refresh } = panel()
  change('Test method', 'PATCH')
  change('Test path', '/items?tag=one&tag=two')
  change('Test headers (JSON)', '{"X-Test":["a","b"]}')
  change('Test body', '{"qty":2}')
  fireEvent.click(screen.getByText('Send request'))
  expect(await screen.findByText('HTTP 422')).toBeTruthy()
  expect(screen.getByText('<b>unsafe</b>').tagName).toBe('PRE')
  expect(screen.getByText(/X-Tag: one X-Tag: two/)).toBeTruthy()
  const [input] = request.mock.calls[0]
  expect(input.url).toBe('/api/v1/mock-apis/7/request')
  expect(JSON.parse(input.data)).toEqual({ method:'PATCH', path:'/items?tag=one&tag=two', headers:{'X-Test':['a','b']}, body:'{"qty":2}' })
  expect(refresh).toHaveBeenCalledWith({queryKey:['restRequestLogs','7']})
  fireEvent.keyDown(document.body, { shiftKey: true, key: 'T' })
  expect(screen.queryByRole('form')).toBeNull()
  fireEvent.click(screen.getByText('Test request'))
  expect(screen.getByDisplayValue('{"qty":2}')).toBeTruthy()
})

it('handles Base64, incomplete responses and invalid requests', async () => {
  panel()
  const submit = screen.getByText('Send request')
  for (const path of ['https://other.test', '//other', '/items#foo']) {
    change('Test path', path)
    fireEvent.click(submit)
    expect(screen.getByRole('alert').textContent).toContain('project path')
  }
  change('Test path', '/')
  change('Test headers (JSON)', '[]')
  fireEvent.click(submit)
  expect(screen.getByRole('alert').textContent).toContain('JSON object')
  expect(request).not.toHaveBeenCalled()
  change('Test headers (JSON)', '')
  fireEvent.click(screen.getByLabelText('Body is Base64'))
  change('Test body', '/w==')
  request.mockResolvedValue({data:{status:0,headers:{},elapsedMs:1,base64Body:'/w==',aborted:true,truncated:true}})
  fireEvent.click(submit)
  expect(await screen.findByText('No HTTP status')).toBeTruthy()
  expect(screen.getByText('Binary response · Base64')).toBeTruthy()
  expect(screen.getAllByRole('alert')).toHaveLength(2)
  expect(JSON.parse(request.mock.calls[0][0].data)).toEqual({method:'GET',path:'/',base64Body:'/w==',headers:{}})
})

it('aborts pending requests on cancel and when leaving a project', async () => {
  const { view } = panel()
  request.mockImplementation(({signal}) => new Promise((_, reject) => signal.addEventListener('abort', () => reject(new Error()))))
  fireEvent.click(screen.getByText('Send request'))
  fireEvent.click(screen.getByText('Cancel request'))
  expect(await screen.findByText('Request cancelled.')).toBeTruthy()
  fireEvent.click(screen.getByText('Send request'))
  view.unmount()
  await waitFor(() => expect(request.mock.calls[1][0].signal.aborted).toBe(true))
})

it.each(['TRACE', 'QUERY'])('dispatches %s through the project requester, excluding wildcard methods', async method => {
  request.mockResolvedValueOnce({ data: { status: 200, headers: {}, body: 'received', elapsedMs: 2 } })
  panel()
  const select = screen.getByLabelText('Test method') as HTMLSelectElement
  expect(Array.from(select.options, option => option.value)).not.toContain('ANY')
  change('Test method', method)
  change('Test path', '/lookup')
  if (method === 'QUERY') change('Test body', 'region=west')
  fireEvent.click(screen.getByText('Send request'))
  await screen.findByText('received')
  const [input] = request.mock.calls[0]
  expect(input.method).toBe('POST')
  expect(JSON.parse(input.data)).toMatchObject({ method, path: '/lookup', body: method === 'QUERY' ? 'region=west' : '' })
})
