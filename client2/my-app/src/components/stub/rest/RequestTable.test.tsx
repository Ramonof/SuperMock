import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import RequestTable from './RequestTable'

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
