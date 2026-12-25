import type { ReactNode } from 'react'
import { LuListTree, LuPanelTopClose, LuSlidersHorizontal, LuWorkflow } from 'react-icons/lu'

export type SidebarView = 'list' | 'tools' | 'scenarios'

type Props = {
  view: SidebarView
  select: (view: SidebarView) => void
  count: number
  collapsed: boolean
  collapse: () => void
  list: ReactNode
  tools: ReactNode
  scenarios: ReactNode
}

export function EndpointSidebar({view, select, count, collapsed, collapse, list, tools, scenarios}: Props) {
  return <>
    <div className="endpoint-switch" role="group" aria-label="Sidebar views">
      <button type="button" aria-pressed={view === 'list'} onClick={() => select('list')}>
        <LuListTree /> List <span>{count}</span>
      </button>
      <button type="button" aria-pressed={view === 'tools'} onClick={() => select('tools')}>
        <LuSlidersHorizontal /> Tools
      </button>
      <button type="button" aria-pressed={view === 'scenarios'} onClick={() => select('scenarios')}>
        <LuWorkflow /> Scenarios
      </button>
      <button className="endpoint-fold" type="button" aria-expanded={!collapsed}
        aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'} onClick={collapse}><LuPanelTopClose /></button>
    </div>
    <div className="endpoint-views" data-collapsed={collapsed}>
      <div className="endpoint-scroll" hidden={view !== 'list'}>{list}</div>
      <div className="endpoint-scroll" hidden={view !== 'tools'}>{tools}</div>
      <div className="endpoint-scroll" hidden={view !== 'scenarios'}>{scenarios}</div>
    </div>
  </>
}
