import HttpRequester from '@/components/project/HttpRequester'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import { isAxiosError } from 'axios'
import { useQuery } from '@tanstack/react-query'

type ProjectSummary = { name: string; host?: string }

export default function ProjectName({ ProjectId }: { ProjectId: string }) {
	const { data: project } = useQuery<ProjectSummary | null>({
		queryKey: ['projectName', ProjectId],
		queryFn: async () => {
			try {
				const response = await apiClient({ url: BASE_URL + `/mock-apis/${ProjectId}`, method: 'get' })
				return response.data.mockApi || null
			} catch (error) {
				if (isAxiosError(error) && error.response?.status === 404) {
					const legacy = await apiClient({ url: BASE_URL + '/projects/' + ProjectId, method: 'get' })
					return legacy.data || null
				}
				return null
			}
		},
	})

	let base: string | undefined
	if (project?.host) {
		const url = new URL(BASE_URL)
		url.hostname = project.host
		base = url.origin
	}

	return <div className="project-name">
		<h1>{project?.name || 'Project workspace'}</h1>
		{base && <div className="project-host-url">
			<span>HTTP mock URL</span>
			<code>{base}</code>
		</div>}
		<HttpRequester key={ProjectId} project={ProjectId} />
	</div>
}
