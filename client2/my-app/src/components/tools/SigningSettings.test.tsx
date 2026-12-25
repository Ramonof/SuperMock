import SigningSettings from './SigningSettings'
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

it('accepts the first secret and clears the field after saving', async()=>{
  request.mockRejectedValueOnce({isAxiosError:true,response:{status:404}}).mockResolvedValue({data:{certificate:{hasHmacSecret:true}}})
  mount(<SigningSettings project="3" />)
  await screen.findByText(/No template signing/)
  fill('New HMAC secret','test-only')
  click('Save signing settings')
  await screen.findByText('HMAC secret configured')
  expect(request.mock.calls[1][0]).toMatchObject({url:'/api/v1/projects/3/settings/certificate',method:'PUT',data:{certificate:{hmacSecret:'test-only'}}})
  expect(screen.queryByDisplayValue('test-only')).toBeNull()
})
it('separates public key lookup from explicit secret display and removal',async()=>{
  request.mockResolvedValueOnce({data:{certificate:{hasHmacSecret:true}}}).mockResolvedValue({data:{rs256PublicKey:'example',hs256Secret:'test-only'}})
  const confirm=vi.spyOn(window,'confirm').mockReturnValue(false)
  mount(<SigningSettings project="4" />)
  await screen.findByText('HMAC secret configured')
  click('Remove signing settings')
  click('Load public key')
  await screen.findByText('example')
  click('Reveal HS256 secret')
  expect(request).toHaveBeenCalledTimes(2)
  expect(screen.queryByText('test-only')).toBeNull()
  confirm.mockReturnValue(true)
  click('Reveal HS256 secret')
  await screen.findByText('test-only')
  expect(request.mock.calls[2][0].params).toEqual({includeSecret:true})
  click('Hide secret')
  await waitFor(()=>expect(screen.queryByText('test-only')).toBeNull())
})
