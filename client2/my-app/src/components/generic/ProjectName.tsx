import ServingHost from './ServingHost'
import HttpRequester from '@/components/project/HttpRequester'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { isAxiosError } from 'axios'
import { useQuery } from '@tanstack/react-query'
import ProjectEditor, { type ProjectSummary } from './ProjectEditor'

export function useProjectSummary(ProjectId: string) {
	return useQuery<ProjectSummary | null>({
		queryKey: ['projectName', ProjectId],
		gcTime: 0,
		queryFn: async ({ signal }) => {
			try {
				const response = await apiClient({ url: BASE_URL + `/mock-apis/${ProjectId}`, method: 'get', signal })
				return response.data.mockApi || null
			} catch (error) {
				if (isAxiosError(error) && error.response?.status === 404) {
					const legacy = await apiClient({ url: BASE_URL + '/projects/' + ProjectId, method: 'get', signal })
					return legacy.data || null
				}
				return null
			}
		},
	})
}

export default function ProjectName({ ProjectId, actions }: { ProjectId: string; actions?: React.ReactNode }) {
	const { data: project } = useProjectSummary(ProjectId)
	let base = project?.baseUrl
	if (!base && project?.host) {
		const url = new URL(BASE_URL)
		url.hostname = project.host
		base = url.origin
	}

	return <div className="project-name">
		<div className="project-title-row">
			<h1>{project?.name || 'Project workspace'}</h1>
			{!actions && project?.role === 'admin' && <ProjectEditor key={ProjectId} id={ProjectId} project={project} />}
		</div>
		{project?.description && <p className="project-description">{project.description}</p>}
		{base && <div className="project-host-url">
			<span>HTTP mock URL</span>
			<code>{base}</code>
		</div>}
		{!actions && project?.role === 'admin' && project.mockHost && <ServingHost key={ProjectId + ':' + project.mockHost} id={ProjectId} project={project} />}
        <HttpRequester key={ProjectId} project={ProjectId}>{actions}</HttpRequester>
	</div>
}
