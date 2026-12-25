import { Help } from './WorkspaceHelp'
import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import {
  LuArrowLeft, LuBlocks, LuBookOpen, LuChevronLeft, LuClipboardList, LuHistory,
  LuListTree, LuPanelLeft, LuPlus, LuSettings, LuSlidersHorizontal, LuTriangleAlert, LuWorkflow, LuX,
} from 'react-icons/lu'
import ProjectName from '@/components/generic/ProjectName'
import StatefulSet from './StatefulSet'

const sections = {
  list: ['Stubs', LuListTree],
  log: ['Request log', LuClipboardList],
  scenarios: ['Scenarios', LuWorkflow],
  chaos: ['Chaos', LuTriangleAlert],
  settings: ['Settings', LuSettings],
  tools: ['Tools', LuSlidersHorizontal],
  contract: ['OpenAPI', LuBookOpen],
  history: ['Version history', LuHistory],
} as const
export type SidebarView = keyof typeof sections
type Props = {
  project: string
  view: SidebarView
  select: (view: SidebarView) => void
  refresh: () => Promise<void>
  panels: Record<SidebarView, ReactNode>
  children: ReactNode
  folded: boolean
  setFolded: (state: boolean) => void
  showList: boolean
  toggleList: (open: boolean) => void
}

export function EndpointSidebar({project, view, select, refresh, panels, children, showList, toggleList, folded, setFolded}: Props) {
  const editing = view === 'list'
  const params = {projectId: project}
  return <div className="endpoint-workspace">
    <nav className="endpoint-rail" aria-label="Project sections">
      {(Object.keys(sections) as SidebarView[]).map(key => {
        const [label, Icon] = sections[key]
        return <button key={key} type="button" aria-pressed={view === key} aria-label={label}
          onClick={() => { select(key); if (key === 'list' && editing) { setFolded(false); toggleList(!showList) } }}>
          <Icon aria-hidden /><span>{label}</span>
        </button>
      })}
      <Link to="/project/$projectId" params={params}><LuBlocks aria-hidden /><span>Overview</span></Link>
      <Link to="/projects"><LuArrowLeft aria-hidden /><span>All projects</span></Link>
    </nav>
    <header className="endpoint-head">
      <ProjectName ProjectId={project} actions={
        <button className="http-toggle" type="button" onClick={() => select('tools')}>
          <LuSlidersHorizontal /> Record or import
        </button>
      } />
    </header>
    <div className="stub-editor-layout" hidden={!editing} data-folded={folded} data-browsing={showList}>
      <aside className="endpoint-sidebar" aria-label="Endpoint list">
        <div className="endpoint-scroll" onClick={event => {
          if (event.target instanceof Element && event.target.closest('a[href]')) toggleList(false)
        }}>{panels.list}</div>
        <div className="endpoint-actions">
          <Link to="/project/$projectId/rest/stubs/create" params={params} className="add-stub" aria-label="Add stub"><LuPlus /> Stub</Link>
          <StatefulSet compact project={project} refresh={refresh} />
          <button type="button" className="mobile-list-close" aria-label="Back to editor" onClick={() => toggleList(false)}><LuX /></button>
        </div>
      </aside>
      <div className="endpoint-form">
        <button className="endpoint-fold" type="button" aria-expanded={!folded}
          aria-label={folded ? 'Show stub list' : 'Hide stub list'} onClick={() => setFolded(!folded)}><LuChevronLeft /></button>
        <button className="mobile-list-open" type="button" onClick={() => toggleList(true)}><LuPanelLeft /> Browse stubs</button>
        {children}
      </div>
    </div>
    {(Object.keys(sections) as SidebarView[]).map(key => key !== 'list' && panels[key] &&
      <div key={key} className="endpoint-section" hidden={view !== key}>
        <div className="endpoint-section-title">
          <h2>{sections[key][0]} <Help topic={key} /></h2>
          <button type="button" onClick={() => select('list')}><LuArrowLeft /> Back to stub</button>
        </div>
        {panels[key]}
      </div>)}
  </div>
}
