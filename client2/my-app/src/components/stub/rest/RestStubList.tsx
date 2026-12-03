import { Flex, Spinner, Stack, Text, Button, HStack, Box } from "@chakra-ui/react";
import { useQuery } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import RestStubItem from "./RestStubItem";
import apiClient from "@/utils/request";
import { useState } from "react";


export type RestStub = {
	id: number;
	name: string;
    project_id: string;
	created_at: string;
    path: string;
	method: string;
    response_body: string;
	response_status: number;
	response_headers: string;
	response_sequence: string;
	query_params: string;
	response_delay_ms: number;
};

type RequestLog = { id: number; method: string; path: string; status: number; matched: boolean; created_at: string };

const RestStubList = ({ ProjectId, restStubs, setRestStubs}: { ProjectId: string, restStubs: RestStub[], setRestStubs: React.Dispatch<React.SetStateAction<RestStub[]>> }) => {
	const [showLogs, setShowLogs] = useState(false);
	const { data: requestLogs } = useQuery<RequestLog[]>({
		queryKey: ["restRequestLogs", ProjectId],
		enabled: showLogs,
		queryFn: async () => (await apiClient({ url: BASE_URL + `/projects/${ProjectId}/stub-requests?limit=500`, method: "GET" })).data || [],
	});
	const exportOpenAPI = async () => {
		try {
			const response = await apiClient({ url: BASE_URL + `/projects/${ProjectId}/openapi`, method: "GET" });
			const blob = new Blob([JSON.stringify(response.data, null, 2)], { type: "application/json" });
			const url = URL.createObjectURL(blob); const link = document.createElement("a");
			link.href = url; link.download = `project-${ProjectId}-openapi.json`; link.click(); URL.revokeObjectURL(url);
		} catch { alert("OpenAPI export failed."); }
	};
	const importOpenAPI = async (event: React.ChangeEvent<HTMLInputElement>) => {
		const file = event.target.files?.[0]; if (!file) return;
		try {
			const contents = await file.text();
			await apiClient({ url: BASE_URL + `/projects/${ProjectId}/openapi`, method: "POST", headers: { "Content-Type": "application/yaml" }, data: contents });
			setRestStubs((await apiClient({ url: BASE_URL + `/projects/${ProjectId}/stub`, method: "GET" })).data || []);
		} catch { alert("OpenAPI import failed. Check that the file is valid JSON/YAML and that its operations are valid."); }
		event.target.value = "";
	};
	const { isLoading } = useQuery<RestStub[]>({
		queryKey: ["getRestStubs", ProjectId],
		queryFn: async () => {
			try {
				const res = await apiClient({
					url: BASE_URL + `/projects/` + ProjectId + `/stub`, 
					method: 'get'
				});
				const data = res.data

				setRestStubs(data)
				return data || [];
			} catch (error) {
				console.log(error);
			}
		},
	});

	return (
		<>
			<Text
				fontSize={"4xl"}
				textTransform={"uppercase"}
				fontWeight={"bold"}
				textAlign={"center"}
				my={2}
				bgGradient='linear(to-l, #0bf827ff, #4000ffff)'
				bgClip='text'
			>
				 
			</Text>
			{isLoading && (
				<Flex justifyContent={"center"} my={4}>
					<Spinner size={"xl"} />
				</Flex>
			)}
			<Stack gap={3}>
				<HStack>
					<Button onClick={exportOpenAPI}>Export OpenAPI</Button>
					<Button as="label">Import OpenAPI<input hidden type="file" accept="application/json,application/yaml,.json,.yaml,.yml" onChange={importOpenAPI} /></Button>
					<Button onClick={() => setShowLogs((shown) => !shown)}>{showLogs ? "Hide request log" : "Show request log"}</Button>
				</HStack>
				{showLogs && <Box maxH="240px" overflowY="auto" borderWidth="1px" borderRadius="md" p={3}>
					{requestLogs?.length ? requestLogs.map((entry) => <Text key={entry.id} fontSize="sm">{new Date(entry.created_at).toLocaleString()} · {entry.method} {entry.path} · {entry.status} {entry.matched ? "matched" : "unmatched"}</Text>) : <Text>No requests recorded yet.</Text>}
				</Box>}
				{restStubs?.map((Project) => (
					<RestStubItem key={Project.id} Project={Project} />
				))}
			</Stack>
		</>
	);
};
export default RestStubList;
