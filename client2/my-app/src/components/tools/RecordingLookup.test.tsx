import RecordingLookup from './RecordingLookup'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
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

it('checks the project file without downloading and resets on edits',async()=>{
  request.mockResolvedValue({headers:{'content-length':'47'}})
  mount(<RecordingLookup project="8" />)
  fireEvent.click(screen.getByText(/Retrieve a recorded/))
  fill('Recorded filename','../other')
  click('Check file size')
  expect(request).not.toHaveBeenCalled()
  const name='recorded-a60919b9-6103-4b90-b7ef-37397e8bfe84.txt'
  fill('Recorded filename',name)
  click('Check file size')
  await screen.findByText('47 bytes')
  expect(request).toHaveBeenCalledWith({url:'/api/v1/mock-apis/8/files/'+name,method:'HEAD'})
  fill('Recorded filename','')
  expect(screen.queryByText('Download response file')).toBeNull()
})
