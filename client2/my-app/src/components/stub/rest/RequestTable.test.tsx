import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import RequestTable from './RequestTable'

afterEach(cleanup)

it('opens one exchange with independent request and response validation results', () => {
    const entry = {request_id:'a', created_at:'2026-01-01T12:30:00Z', method:'GET', path:'/orders', status:422, matched:false,
      validation_issues:[{httpMessage:'request' as const, within:'query', rule:'Missing id'},
        {httpMessage:'response' as const, within:'body', rule:'Wrong type'}]}
    const {container} = render(<RequestTable names={new Map()} entries={[entry]} details={item => <p>{item.request_id}</p>} />)
    const dialog = container.querySelector('dialog')!
    dialog.showModal = () => { dialog.open = true }
    expect(screen.getByText('Unmatched')).toBeTruthy()
    fireEvent.click(screen.getByText('/orders'))
    expect(screen.getByText('Missing id')).toBeTruthy()
    fireEvent.click(screen.getByRole('tab',{name:'Response validations (1)'}))
    expect(screen.queryByText('Missing id')).toBeNull()
    expect(screen.getByText('Wrong type')).toBeTruthy()
})

it('opens the chosen exchange once from any column or the row padding, with one keyboard target', () => {
  const first = {request_id:'a', created_at:'2026-01-02T10:00:00Z', method:'GET', path:'/orders', status:200, matched:true}
  const second = {...first, request_id:'b', method:'POST', status:409, matched:false}
  const {container} = render(<RequestTable names={new Map()} entries={[first, second]}
    details={item => <p>Exchange {item.request_id}</p>} />)
  const dialog = container.querySelector('dialog')!
  const show = vi.fn(() => { dialog.open = true })
  dialog.showModal = show
  const rows = within(screen.getByRole('table')).getAllByRole('row')
  const action = within(rows[2]).getByRole('button', {name:'/orders'})
  for (const target of [...within(rows[2]).getAllByRole('cell'), rows[2], action]) {
    fireEvent.click(target)
    expect(show).toHaveBeenCalledTimes(1)
    expect(within(dialog).getByText('Exchange b')).toBeTruthy()
    expect(document.activeElement).toBe(action)
    dialog.open = false
    fireEvent(dialog, new Event('close'))
    show.mockClear()
  }
  fireEvent.click(within(rows[1]).getByText('GET'))
  expect(within(dialog).getByText('Exchange a')).toBeTruthy()
})
