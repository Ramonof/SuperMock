import { Flex, Spinner, Stack, Text } from '@chakra-ui/react'
import { useQuery } from '@tanstack/react-query'
import ProjectItem from './ProjectItem'
import { BASE_URL } from '@/main'
import apiClient from '@/utils/request'

export type Project = {
	id: number
	name: string
	created_at: string
}

const ProjectList = () => {
	const { data: projects, isLoading } = useQuery<Project[]>({
		queryKey: ['projects'],
		queryFn: async () => {
			try {
				const response = await apiClient({ url: BASE_URL + '/projects', method: 'get' })
				return response.data || []
			} catch (error) {
				console.error(error)
				return []
			}
		},
	})

	if (isLoading) {
		return <Flex justifyContent="center" py={12} aria-label="Loading projects"><Spinner size="lg" color="purple.400" /></Flex>
	}

	return (
		<>
			{projects?.length === 0 ? (
				<div className="empty-state" style={{ marginTop: 18 }}>
					<div className="empty-state__mark">+</div>
					<Text className="section-title">Your first project starts here</Text>
					<Text className="section-copy">Give it a name above, then add endpoints and responses.</Text>
				</div>
			) : (
				<Stack className="project-list" gap={3}>
					{projects?.map((project) => <ProjectItem key={project.id} Project={project} />)}
				</Stack>
			)}
		</>
	)
}

export default ProjectList
