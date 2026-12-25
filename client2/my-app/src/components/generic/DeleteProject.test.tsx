import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import DeleteProject from './DeleteProject'

const api = vi.hoisted(() => vi.fn())
vi.mock('@/main', () => ({BASE_URL:'/api/v1'}))
vi.mock('@/utils/request', () => ({default:api}))
afterEach(() => {cleanup();api.mockReset()})

it('requires an exact name and keeps the project open if deletion is refused',async()=>{
  const done=vi.fn()
  render(<DeleteProject id="7" name="Orders" onDeleted={done} close={vi.fn()} />)
  const type=(value:string)=>fireEvent.change(screen.getByLabelText('Type Orders to confirm'),{target:{value}})
  const submit=()=>fireEvent.click(screen.getByText('Permanently delete project'))
  type('orders')
  submit()
  expect(api).not.toHaveBeenCalled()
  type('Orders')
  api.mockRejectedValueOnce(new Error('403')).mockResolvedValueOnce({status:204})
  submit()
  await screen.findByRole('alert')
  expect(done).not.toHaveBeenCalled()
  submit()
  await waitFor(()=>expect(done).toHaveBeenCalledOnce())
  expect(api).toHaveBeenLastCalledWith({method:'DELETE', url:'/api/v1/mock-apis/7'})
})
