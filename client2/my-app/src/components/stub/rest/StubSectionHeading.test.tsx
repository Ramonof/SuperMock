import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { ShortcutButton, ShortcutProvider } from '@/components/generic/Shortcuts'
import StubSectionHeading from './StubSectionHeading'

afterEach(cleanup)
it('moves between request and response without submitting or stealing keystrokes from a draft', () => {
  const submit = vi.fn()
  render(<ShortcutProvider><ShortcutButton projects={vi.fn()} sources={vi.fn()} />
    <form onSubmit={submit}>
      <StubSectionHeading section="Request" />
      <textarea defaultValue="draft" />
      <StubSectionHeading section="Response" />
    </form>
  </ShortcutProvider>)
  const input = screen.getByRole('textbox')
  input.focus()
  fireEvent.keyDown(input, {key: 'P', shiftKey: true})
  expect(document.activeElement).toBe(input)
  for (const [key, name] of [['P', 'Response'], ['O', 'Request']]) {
    const section = screen.getByRole('heading', {name})
    section.scrollIntoView = vi.fn()
    fireEvent.keyDown(document.body, {key, shiftKey: true})
    expect(document.activeElement).toBe(section)
    expect(section.scrollIntoView).toHaveBeenCalledOnce()
  }
  expect(screen.getByDisplayValue('draft')).toBe(input)
  expect(submit).not.toHaveBeenCalled()
})
