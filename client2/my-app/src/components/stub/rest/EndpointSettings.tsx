import { useProjectSummary } from '@/components/generic/ProjectName'
import ProjectEditor from '@/components/generic/ProjectEditor'
import ServingHost from '@/components/generic/ServingHost'
import ProjectSharing from '@/components/project/ProjectSharing'
import SigningSettings from '@/components/tools/SigningSettings'
import ToolDialog from '@/components/tools/ToolDialog'
import { useAuth } from '@/context/auth'

export default function EndpointSettings({project}: {project: string}) {
  const {data} = useProjectSummary(project)
  const {user} = useAuth()
  return <div className="project-tools">
    {data?.role === 'admin' && <ProjectEditor id={project} project={data} />}
    <ProjectSharing project={project} />
    {user?.role === 'admin' && <ToolDialog title="Signing & JWT"><SigningSettings project={project} /></ToolDialog>}
    {data?.role === 'admin' && data.mockHost &&
      <ServingHost key={data.mockHost} id={project} project={data} />}
  </div>
}
