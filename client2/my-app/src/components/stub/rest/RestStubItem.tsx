import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { Flex, Spinner, Link, Box, Text } from "@chakra-ui/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { MdDelete } from "react-icons/md";
import { Link as TanstackLink } from "@tanstack/react-router";
import type { RestStub } from "./RestStubList";

const RestStubItem = ({ Project }: { Project: RestStub }) => {
	const queryClient = useQueryClient();
	const { mutate: deleteStub, isPending } = useMutation({
		mutationKey: ["deleteRestStub", Project.id],
		mutationFn: async () => apiClient({
			url: BASE_URL + `/projects/${Project.project_id}/stub/${Project.id}`,
			method: "DELETE",
		}),
		onSuccess: () => queryClient.invalidateQueries({ queryKey: ["getRestStubs"] }),
		onError: (error: Error) => alert(error.message),
	});

	return (
		<Flex gap={2} alignItems="center">
			<Flex flex={1} alignItems="center" border="1px" borderColor="gray.600" p={2} borderRadius="lg" justifyContent="space-between">
				<Link as={TanstackLink} to={`/project/${Project.project_id}/rest/stubs/${Project.id}`}>
					{Project.name}
				</Link>
				<Text fontSize="sm" color="gray.500">{Project.method} {Project.path}</Text>
			</Flex>
			<Box color="red.500" cursor="pointer" onClick={() => deleteStub()} aria-label={`Delete ${Project.name}`}>
				{isPending ? <Spinner size="sm" /> : <MdDelete size={25} />}
			</Box>
		</Flex>
	);
};

export default RestStubItem;
