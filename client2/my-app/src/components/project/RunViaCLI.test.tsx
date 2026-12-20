import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import RunViaCLI, { projectCommands } from './RunViaCLI'

vi.mock('@/main', () => ({ BASE_URL: 'https://example.test:8443/prefix/api/v1' }))
afterEach(() => { cleanup(); vi.unstubAllGlobals() })

it('keeps the server prefix, scopes the directory by ID and stops on pull errors', () => {
  const commands = projectCommands('https://example.test:8443/prefix/api/v1/', '37')
  expect(commands?.login).toBe("supermock login --api 'https://example.test:8443/prefix'")
  expect(commands?.start).toBe("supermock mock-apis pull 37 --api 'https://example.test:8443/prefix' --wiremock-dir .wiremock-37 && supermock run --wiremock-dir .wiremock-37")
  expect(projectCommands('http://[::1]:8080/api/v1', '1')?.start).toContain("'http://[::1]:8080'")
})

it('does not offer commands for malformed IDs or unsafe endpoint values', () => {
  for (const id of ['0', '01', '2147483648', '3 && exit', '3\n4']) {
    expect(projectCommands('https://mock.test/api/v1', id)).toBeUndefined()
  }
  for (const url of ['https://user:pass@app.test/api/v1', 'https://app.test/api/v1?token=secret',
    'https://app.test/api/v1#secret', "https://app.test/x'one/api/v1", 'file:///api/v1', 'https://app.test/other']) {
    expect(projectCommands(url, '1')).toBeUndefined()
  }
})

it('copies only the displayed command and keeps manual copy available', async () => {
  const writeText = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('denied'))
  vi.stubGlobal('navigator', {clipboard: {writeText}})
  render(<RunViaCLI project="37" />)
  fireEvent.click(screen.getByText('Run via CLI'))
  fireEvent.click(screen.getByText('Copy run command'))
  await screen.findByText('Run command copied.')
  expect(writeText).toHaveBeenCalledWith(screen.getByLabelText('CLI run command').textContent)
  fireEvent.click(screen.getByText('Copy login command'))
  await screen.findByText(/Clipboard unavailable/)
  expect(writeText).toHaveBeenLastCalledWith(screen.getByLabelText('CLI login command').textContent)
})
