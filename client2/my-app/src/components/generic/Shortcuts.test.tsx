import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { ShortcutButton, ShortcutProvider, useShortcut } from './Shortcuts'

afterEach(cleanup)
const shift = (key: string, extra = {}) => fireEvent.keyDown(document.body, { key, shiftKey: true, ...extra })

it('navigates once per shortcut and leaves other modifiers and editors alone', () => {
  const projects = vi.fn(), sources = vi.fn()
  const view = render(<><ShortcutButton projects={projects} sources={sources} />
    <input /><textarea /><select /><div contentEditable suppressContentEditableWarning><span /></div><div role="textbox" /></>)
  shift('M')
  shift('в', { code: 'KeyD' })
  expect(projects).toHaveBeenCalledTimes(1)
  expect(sources).toHaveBeenCalledTimes(1)
  for (const flags of [{ shiftKey: false }, { repeat: true }, { altKey: true }, { metaKey: true }, { ctrlKey: true }, { isComposing: true }]) {
    shift('M', flags)
  }
  for (const el of view.container.querySelectorAll('input, textarea, select, span, [role=textbox]')) {
    fireEvent.keyDown(el, { key: 'M', shiftKey: true })
  }
  const modal = document.createElement('dialog')
  modal.open = true
  view.container.append(modal)
  shift('M')
  view.unmount()
  shift('M')
  expect(projects).toHaveBeenCalledTimes(1)
})

it('toggles the guide and suppresses navigation while it is open', () => {
  const projects = vi.fn()
  render(<ShortcutButton projects={projects} sources={vi.fn()} />)
  const dialog = document.querySelector('dialog')!
  dialog.showModal = () => { dialog.open = true }
  dialog.close = () => { dialog.open = false }
  shift('?')
  expect(screen.getByRole('dialog', {name: 'Keyboard shortcuts'}).textContent).toContain('Go to projects')
  shift('M')
  expect(projects).not.toHaveBeenCalled()
  shift('?')
  expect(dialog.open).toBe(false)
  fireEvent.click(screen.getByRole('button', { name: 'Keyboard shortcuts' }))
  expect(dialog.open).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: 'Close shortcuts' }))
  expect(dialog.open).toBe(false)
})

it('prefers mounted screen commands, updates the callback and restores navigation on exit', () => {
  const sources = vi.fn(), action = vi.fn()
  function Screen({ page }: { page: number }) {
    useShortcut('D', 'Local sources', () => action(page))
    return null
  }
  function App({ page }: { page: number }) {
    return <ShortcutProvider><ShortcutButton projects={vi.fn()} sources={sources} />
      {page > 0 && <Screen page={page} />}</ShortcutProvider>
  }
  const view = render(<App page={1} />)
  shift('D')
  expect(action).toHaveBeenCalledWith(1)
  view.rerender(<App page={2} />)
  shift('D')
  expect(action).toHaveBeenLastCalledWith(2)
  expect(sources).not.toHaveBeenCalled()
  view.rerender(<App page={0} />)
  shift('D')
  expect(sources).toHaveBeenCalledOnce()
  expect(action).toHaveBeenCalledTimes(2)
})

it('restores the HTTP command after closing the gRPC screen', () => {
  const http = vi.fn(), grpc = vi.fn()
  function Tester({ run }: { run: () => void }) {
    useShortcut('T', 'Toggle requester', run)
    return null
  }
  function Project({ editing }: { editing: boolean }) {
    return <ShortcutProvider>
      <ShortcutButton projects={vi.fn()} sources={vi.fn()} />
      <Tester run={http} />
      {editing && <Tester run={grpc} />}
    </ShortcutProvider>
  }
  const view = render(<Project editing={false} />)
  shift('T')
  view.rerender(<Project editing />)
  shift('T')
  expect(grpc).toHaveBeenCalledOnce()
  expect(http).toHaveBeenCalledOnce()
  view.rerender(<Project editing={false} />)
  shift('T')
  expect(http).toHaveBeenCalledTimes(2)
  expect(grpc).toHaveBeenCalledOnce()
})
