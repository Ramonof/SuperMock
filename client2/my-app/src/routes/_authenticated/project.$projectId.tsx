import ProjectNavigation from '@/components/project/ProjectNavigation'
import ProjectName from '@/components/generic/ProjectName'
import ProjectInfo from '@/components/project/ProjectInfo'
import { createFileRoute } from '@tanstack/react-router'

export const Route = createFileRoute('/_authenticated/project/$projectId')({ component: Project })

function Project() {
  const { projectId } = Route.useParams()
  return (
    <>
      <ProjectName ProjectId={projectId} />
      <ProjectNavigation projectId={projectId} />
      <section className="page-wrap" style={{ paddingTop: 8 }}>
        <ProjectInfo ProjectId={projectId} />
      </section>
    </>
  )
}
