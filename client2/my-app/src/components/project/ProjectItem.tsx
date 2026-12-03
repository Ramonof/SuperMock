import { Flex, Link } from "@chakra-ui/react";
import type { Project } from "./ProjectList";
import { Link as TanstackLink } from "@tanstack/react-router";
import getColor from "@/utils/color";

const ProjectItem = ({ Project }: { Project: Project }) => {

	return (
		<Flex gap={2} alignItems={"center"}>
			<Flex
				flex={1}
				alignItems={"center"}
				border={"1px"}
				borderColor={"gray.600"}
				p={2}
				borderRadius={"lg"}
				justifyContent={"space-between"}
			>
				<Link as={TanstackLink}
					to={`/project/${Project.id}`}
					color={getColor()}
					variant="underline"
				>
					{Project.name}
				</Link>{" "}
			</Flex>
		</Flex>
	);
};
export default ProjectItem;
