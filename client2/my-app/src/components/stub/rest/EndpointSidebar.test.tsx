import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import { EndpointSidebar, type SidebarView } from './EndpointSidebar'

function Workspace() {
  const [view, setView] = useState<SidebarView>('list')
  const [collapsed, setCollapsed] = useState(false)
  return <EndpointSidebar count={9} view={view} select={v => {setView(v); setCollapsed(false)}}
    collapsed={collapsed} collapse={() => setCollapsed(!collapsed)}
    list={<input aria-label="Filter" />} tools={<button>Record traffic</button>} scenarios={<button>Refresh states</button>} />
}
afterEach(cleanup)

it('keeps list edits and scroll position when switching to tools and scenarios', () => {
  render(<Workspace />)
  const search = screen.getByLabelText('Filter') as HTMLInputElement
  fireEvent.change(search, {target:{value:'checkout'}})
  search.parentElement!.scrollTop = 80
  fireEvent.click(screen.getByRole('button',{name:'Tools'}))
  expect(screen.queryByRole('textbox')).toBeNull()
  expect(screen.getByRole('button',{name:'Record traffic'})).toBeTruthy()
  fireEvent.click(screen.getByRole('button',{name:'Scenarios'}))
  expect(screen.getByRole('button',{name:'Refresh states'})).toBeTruthy()
  expect(screen.queryByRole('button',{name:'Record traffic'})).toBeNull()
  fireEvent.click(screen.getByRole('button',{name:'Collapse sidebar'}))
  expect(screen.getByLabelText('Expand sidebar').getAttribute('aria-expanded')).toBe('false')
  fireEvent.click(screen.getByRole('button',{name:'List 9'}))
  expect(screen.getByRole('textbox')).toBe(search)
  expect(search.value).toBe('checkout')
  expect(search.parentElement!.scrollTop).toBe(80)
})
