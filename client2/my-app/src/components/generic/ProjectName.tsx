import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'
import type { Project } from '../project/ProjectList'
import { useQuery } from '@tanstack/react-query'

export default function ProjectName({ ProjectId }: { ProjectId: string }) {
	const { data: project } = useQuery<Project>({
		queryKey: ['projectName', ProjectId],
		queryFn: async () => {
			try {
				const response = await apiClient({ url: BASE_URL + `/projects/${ProjectId}`, method: 'get' })
				return response.data || null
			} catch (error) {
				console.error(error)
				return null
			}
		},
	})

	return <h1 className="project-name">{project?.name || 'Project workspace'}</h1>
}
