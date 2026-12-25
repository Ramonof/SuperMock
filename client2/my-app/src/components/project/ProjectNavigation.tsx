import { Link } from '@tanstack/react-router'
import { LuArrowLeft, LuBlocks, LuListTree, LuWorkflow, LuSlidersHorizontal } from 'react-icons/lu'

export default function ProjectNavigation({projectId}: {projectId:string}) {
  return <nav aria-label="Project sections" className="project-tabs">
    <Link to="/projects"><LuArrowLeft />All projects</Link>
    <Link to="/project/$projectId" params={{projectId}} activeOptions={{exact:true}}><LuBlocks />Overview</Link>
    <Link to="/project/$projectId/rest/stubs" params={{projectId}}><LuListTree />Endpoints</Link>
    <Link to="/project/$projectId/rest/stubs" hash="manage" params={{projectId}}><LuSlidersHorizontal />Manage endpoints</Link>
    <Link to="/project/$projectId/variables" params={{projectId}}><LuWorkflow />State &amp; scenarios</Link>
  </nav>
}
