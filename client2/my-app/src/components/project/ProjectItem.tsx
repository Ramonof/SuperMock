import { Link } from '@tanstack/react-router'
import type { Project } from './ProjectList'
import { LuArrowUpRight } from 'react-icons/lu'

const ProjectItem = ({ Project: project }: { Project: Project }) => (
	<Link className="project-row" to="/project/$projectId" params={{ projectId: String(project.id) }}>
		<span className="project-row__icon">{project.name.trim().charAt(0).toUpperCase() || 'P'}</span>
		<span className="project-row__name">{project.name}</span>
		<span className="project-row__meta">Created {new Date(project.created_at).toLocaleDateString()}</span>
		<LuArrowUpRight aria-hidden="true" />
	</Link>
)

export default ProjectItem
