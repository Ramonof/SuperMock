import { useState } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { EndpointSidebar, type SidebarView } from './EndpointSidebar'

vi.mock('@tanstack/react-router', () => ({Link: 'a', useLocation: () => '/project/9/rest/stubs/2'}))
vi.mock('@/main', () => ({BASE_URL: '/api/v1'}))
vi.mock('@/utils/request', () => ({default: vi.fn()}))
vi.mock('./ScenarioPanel', () => ({ResetState: () => <button>Reset state</button>}))
vi.mock('./StatefulSet', () => ({default: () => <button>Create stateful set</button>}))
vi.mock('@/components/generic/ProjectName', () => ({default: ({actions, shortcuts}: {actions: React.ReactNode, shortcuts:React.ReactNode}) => <div>{shortcuts}{actions}</div>}))

function Workspace() {
  const [view, select] = useState<SidebarView>('list')
  const [folded, setFolded] = useState(false)
  const [showList, toggleList] = useState(false)
  return <EndpointSidebar project="9" count={1} view={view} select={select} refresh={async () => {}}
    showList={showList} toggleList={toggleList} folded={folded} setFolded={setFolded}
    panels={{list:<input aria-label="Filter" />, tools:<button>Record traffic</button>,
      scenarios:<button>Refresh states</button>, log:'Activity', chaos:'Faults', settings:'Access', history:'Versions', contract:'Specification'}}>
    <input aria-label="Draft" />
  </EndpointSidebar>
}
afterEach(cleanup)

it('keeps the filter, scroll position and draft across project sections', () => {
  render(<Workspace />)
  const filter = screen.getByLabelText('Filter') as HTMLInputElement
  const draft = screen.getByLabelText('Draft') as HTMLInputElement
  fireEvent.change(filter, {target:{value:'checkout'}})
  fireEvent.change(draft, {target:{value:'unsaved'}})
  filter.parentElement!.scrollTop = 80
  for (const [label, content] of [['Tools','Record traffic'],['Scenarios','Refresh states'],['Request log','Activity'],
    ['Chaos','Faults'],['Settings','Access'],['OpenAPI','Specification'],['Version history','Versions']]) {
    fireEvent.click(screen.getByRole('button',{name:label}))
    expect(screen.getByText(content).closest('[hidden]')).toBeNull()
    expect(screen.queryByRole('textbox')).toBeNull()
  }
  fireEvent.click(screen.getByRole('button',{name:'Stubs'}))
  expect(screen.getByRole('textbox',{name:'Filter'})).toBe(filter)
  expect(screen.getByRole('textbox',{name:'Draft'})).toBe(draft)
  expect(filter.value).toBe('checkout')
  expect(draft.value).toBe('unsaved')
  expect(filter.parentElement!.scrollTop).toBe(80)
})

it('can fold the list while keeping the editor and project actions available', () => {
  render(<Workspace />)
  fireEvent.click(screen.getByLabelText('Hide stub list'))
  expect(screen.getByLabelText('Show stub list').getAttribute('aria-expanded')).toBe('false')
  fireEvent.click(screen.getByText('Record or import'))
  expect(screen.getByRole('button',{name:'Record traffic'})).toBeTruthy()
  fireEvent.click(screen.getByRole('button',{name:'Back to stub'}))
  expect(screen.getByRole('textbox',{name:'Draft'})).toBeTruthy()
})

it('separates the project rail from workspace shortcuts and the stub browser', () => {
  render(<Workspace />)
  const rail = screen.getByRole('navigation', {name:'Project sections'})
  expect([...rail.querySelectorAll('button')].map(b => b.getAttribute('aria-label'))).toEqual([
    'Stubs', 'Request log', 'Chaos', 'Settings', 'OpenAPI', 'Version history', 'Scenarios', 'Tools',
  ])
  expect(rail.contains(screen.getByLabelText('Filter'))).toBe(false)
  const shortcuts = screen.getByRole('navigation', {name:'Project shortcuts'})
  expect(shortcuts.contains(screen.getByText('Overview'))).toBe(true)
  expect(shortcuts.contains(screen.getByText('All projects'))).toBe(true)
})
