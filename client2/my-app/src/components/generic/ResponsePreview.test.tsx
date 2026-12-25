import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ResponsePreview from './ResponsePreview'

afterEach(() => {cleanup();vi.unstubAllGlobals()})
it('previews and copies the requested response without network calls',async()=>{
  const writeText=vi.fn().mockResolvedValue(undefined)
  const fetch=vi.fn()
  vi.stubGlobal('navigator',{clipboard:{writeText}})
  vi.stubGlobal('fetch',fetch)
  render(<ResponsePreview />)
  fireEvent.click(screen.getByRole('button',{name:'404 Not Found'}))
  expect(screen.getByText('200 OK')).toBeTruthy()
  fireEvent.click(screen.getByRole('button',{name:'Run'}))
  expect(screen.getByText('404 Not Found')).toBeTruthy()
  fireEvent.click(screen.getByLabelText('Copy response'))
  await screen.findByText('Copied')
  expect(JSON.parse(writeText.mock.calls[0][0]).error).toBe('order_not_found')
  expect(fetch).not.toHaveBeenCalled()
})
