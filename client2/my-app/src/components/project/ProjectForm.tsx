import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { Flex, Input, Button, Spinner } from "@chakra-ui/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { IoMdAdd } from "react-icons/io";

const ProjectForm = () => {
	const [newProject, setNewProject] = useState("");

	const queryClient = useQueryClient();

	const { mutate: createProject, isPending: isCreating } = useMutation({
		mutationKey: ["createProject"],
		mutationFn: (name: string) => apiClient({
			url: BASE_URL + "/projects",
			method: "POST",
			data: JSON.stringify({ name }),
		}),
		onSuccess: async () => {
			setNewProject("");
			// The initial list request may still contain the pre-creation snapshot.
			await queryClient.cancelQueries({ queryKey: ["projects"], exact: true });
			await queryClient.invalidateQueries({ queryKey: ["projects"] });
		},
		onError: (error: any) => {
			alert(error.message);
		},
	});

	return (
		<form className="project-create" onSubmit={event => {
			event.preventDefault();
			if (!isCreating && newProject.trim()) createProject(newProject);
		}}>
			<Flex gap={2} flex={1}>
				<Input
					type='text'
					aria-label="Project name"
					disabled={isCreating}
					placeholder="Name your new project"
					value={newProject}
					onChange={(e) => setNewProject(e.target.value)}
				/>
				<Button
					type='submit'
					aria-label="Create project"
					disabled={isCreating || !newProject.trim()}
					_active={{
						transform: "scale(.97)",
					}}
				>
					{isCreating ? <Spinner size={"xs"} /> : <IoMdAdd size={24} />}
				</Button>
			</Flex>
		</form>
	);
};
export default ProjectForm;
