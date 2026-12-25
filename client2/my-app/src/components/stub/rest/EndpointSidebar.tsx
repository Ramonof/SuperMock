import { Help } from './WorkspaceHelp'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link, useLocation } from '@tanstack/react-router'
import {
  LuArrowUpRight, LuArrowLeft, LuBlocks, LuCable, LuChevronLeft, LuFileText, LuHistory,
  LuPlay, LuPanelLeft, LuPlus, LuSettings, LuSlidersHorizontal, LuChartPie, LuWorkflow, LuX,
} from 'react-icons/lu'
import ProjectName from '@/components/generic/ProjectName'
import { useQuery } from '@tanstack/react-query'
import { gitQuery } from './OpenAPIGitPanel'
import { chaosQuery } from './ChaosPanel'
import { ResetState } from './ScenarioPanel'
import type { ContractTab } from './OpenAPIContractPanel'
import StatefulSet from './StatefulSet'

const sections = {
  list: ['Stubs', LuPlay],
  log: ['Request log', LuFileText],
  chaos: ['Chaos', LuChartPie],
  settings: ['Settings', LuSettings],
  contract: ['OpenAPI', LuCable],
  history: ['Version history', LuHistory],
  scenarios: ['Scenarios', LuWorkflow],
  tools: ['Tools', LuSlidersHorizontal],
} as const
export type SidebarView = keyof typeof sections
type Props = {
  project: string
  view: SidebarView
  select: (view: SidebarView, tab?: ContractTab) => void
  refresh: () => Promise<void>
  panels: Record<SidebarView, ReactNode>
  children: ReactNode
  count: number
  folded: boolean
  setFolded: (state: boolean) => void
  showList: boolean
  toggleList: (open: boolean) => void
}

function status(value: boolean | undefined, error: boolean) {
  if (error) return 'unavailable'
  return value === undefined ? 'loading' : value ? 'enabled' : 'disabled'
}

export function ProjectStatus({project, select}: Pick<Props, 'project' | 'select'>) {
  const git = useQuery({...gitQuery(project), retry:false, staleTime:30000})
  const chaos = useQuery({...chaosQuery(project), retry:false, staleTime:30000})
  return <div className="project-status">
    <button type="button" data-enabled={!!git.data?.repository} onClick={() => select('contract', 'Settings')}>
      GIT syncing {status(git.data && !!git.data.repository, git.isError)} <LuArrowUpRight />
    </button>
    <button type="button" data-enabled={chaos.data?.enabled} onClick={() => select('chaos')}>
      Chaos {status(chaos.data?.enabled, chaos.isError)} <LuArrowUpRight />
    </button>
  </div>
}

export function EndpointSidebar({project, count, view, select, refresh, panels, children, showList, toggleList, folded, setFolded}: Props) {
  const editing = view === 'list'
  const [dismissed, setDismissed] = useState(false)
  const list = useRef<HTMLDivElement>(null)
  const path = useLocation({select: location => location.pathname})
  useEffect(() => {
    const selected = list.current?.querySelector<HTMLElement>('.stub-row__link[data-status=active]')
    selected?.scrollIntoView({block:'center', inline:'nearest'})
  }, [path, count, showList])
  const params = {projectId: project}
  return <div className="endpoint-workspace">
    <nav className="endpoint-rail" aria-label="Project sections" data-dismissed={dismissed}
      onPointerLeave={() => setDismissed(false)} onFocus={() => setDismissed(false)}
      onKeyDown={event => { if (event.key === 'Escape') setDismissed(true) }}>
      {(Object.keys(sections) as SidebarView[]).map(key => {
        const [label, Icon] = sections[key]
        return <button key={key} className={key === 'scenarios' ? 'rail-secondary' : undefined} type="button" aria-pressed={view === key} aria-label={label}
          onClick={() => {
            setDismissed(true)
            select(key)
            if (key === 'list' && editing) { setFolded(false); toggleList(!showList) }
          }}>
          <Icon aria-hidden /><span>{label}</span>
        </button>
      })}
    </nav>
    <header className="endpoint-head">
      <ProjectName ProjectId={project} editDescription={() => select('settings')}
        shortcuts={<nav aria-label="Project shortcuts" className="project-shortcuts">
          <Link to="/projects"><LuArrowLeft aria-hidden /> All projects</Link>
          <Link to="/project/$projectId" params={params}><LuBlocks aria-hidden /> Overview</Link>
        </nav>} badges={<ProjectStatus project={project} select={select} />} actions={<>
        <button className="http-toggle" type="button" onClick={() => select('tools')}>
          <LuSlidersHorizontal /> Record or import
        </button>
        <ResetState project={project} compact />
      </>} />
    </header>
    <div className="stub-editor-layout" hidden={!editing} data-folded={folded} data-browsing={showList}>
      <aside className="endpoint-sidebar" aria-label="Endpoint list">
        <div ref={list} className="endpoint-scroll" onClick={event => {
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
