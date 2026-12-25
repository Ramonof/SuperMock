import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import ResponsePreview from './ResponsePreview'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it('previews and copies the requested response without network calls', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  const fetch = vi.fn()
  vi.stubGlobal('navigator', {clipboard: {writeText}})
  vi.stubGlobal('fetch', fetch)
  render(<ResponsePreview />)
  fireEvent.click(screen.getByRole('button', {name: '404 Not Found'}))
  expect(screen.getByText('200 OK')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', {name: 'Запустить'}))
  expect(screen.getByText('404 Not Found')).toBeTruthy()
  fireEvent.click(screen.getByLabelText('Копировать ответ'))
  await screen.findByText('Скопировано')
  expect(JSON.parse(writeText.mock.calls[0][0]).error).toBe('order_not_found')
  fireEvent.click(screen.getByRole('button', {name: '503 Unavailable'}))
  expect(screen.queryByText('Скопировано')).toBeNull()
  fireEvent.click(screen.getByRole('button', {name: 'Запустить'}))
  expect(screen.getByText('503 Unavailable')).toBeTruthy()
  expect(screen.getByText('"service_unavailable"')).toBeTruthy()
  expect(fetch).not.toHaveBeenCalled()
})

it('keeps the response visible when the browser blocks the clipboard', async () => {
  vi.stubGlobal('navigator', {clipboard: {writeText: vi.fn().mockRejectedValue(new Error('blocked'))}})
  render(<ResponsePreview />)
  fireEvent.click(screen.getByLabelText('Копировать ответ'))
  await screen.findByText('Выделите ответ и скопируйте его вручную.')
  expect(screen.getByText('"ord_1042"')).toBeTruthy()
})
