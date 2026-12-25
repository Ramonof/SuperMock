import { useProjectSummary } from '@/components/generic/ProjectName'
import ProjectEditor from '@/components/generic/ProjectEditor'
import ServingHost from '@/components/generic/ServingHost'
import ProjectSharing from '@/components/project/ProjectSharing'
import { MockSecurity } from '@/components/project/MockAuthentication'
import SigningSettings from '@/components/tools/SigningSettings'
import ToolDialog from '@/components/tools/ToolDialog'
import { useAuth } from '@/context/auth'
import { Help } from './WorkspaceHelp'
import StateSettings from './StateSettings'
import RateLimitsPanel from './RateLimitsPanel'

export default function EndpointSettings({project}: {project: string}) {
  const {data, isLoading} = useProjectSummary(project)
  const {user} = useAuth()
  if (!data) return <p>{isLoading ? 'Loading project…' : 'Project details unavailable.'}</p>
  const admin = data.role === 'admin'
  return <div className="workspace-settings">
    <section>
      <h3>Details</h3>
      {data.baseUrl && <p>Base URL <code>{data.baseUrl}</code></p>}
      {admin ? <ProjectEditor inline id={project} project={data} /> :
        <p>{data.name} · {data.description || 'Only project administrators can edit these details.'}</p>}
      {admin && data.mockHost && <ServingHost key={data.mockHost} id={project} project={data} />}
    </section>
    <section>
      <h3>Admin access <Help topic="settings" /></h3>
      <div className="project-tools">
        <ProjectSharing hideAuth project={project} />
        {user?.role === 'admin' && <ToolDialog title="Signing & JWT" topic="security"><SigningSettings project={project} /></ToolDialog>}
      </div>
    </section>
    {admin && <section>
      <h3>Mock API security <Help topic="settings" /></h3>
      <div className="request-log"><MockSecurity project={project} /></div>
    </section>}
    <section>
      <h3>State <Help topic="variables" /></h3>
      <div className="request-log"><StateSettings project={project} /></div>
    </section>
    <section>
      <h3>Rate limits <Help topic="limits" /></h3>
      <RateLimitsPanel project={project} />
    </section>
    {data.baseUrl && <section>
      <h3>Usage example</h3>
      <p>Replace the path with a configured endpoint.</p>
      <code>curl -i "{data.baseUrl.replace(/\/$/, '')}/orders/42"</code>
    </section>}
  </div>
}
