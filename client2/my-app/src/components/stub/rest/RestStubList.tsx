import { isAxiosError } from "axios";
import { Flex, Spinner, Text, Button, HStack, Box } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import RestStubItem from "./RestStubItem";
import ScenarioPanel from "./ScenarioPanel";
import apiClient from "@/utils/request";
import { useState } from "react";


export type RestStub = {
	id: number;
	name: string;
    project_id: string;
	created_at: string;
    type: string;
    path: string;
	method: string;
    response_body: string;
	response_status: number;
	response_headers: string;
	response_sequence: string;
	query_params: string;
	request_conditions?: Record<string, unknown>;
	response_delay_ms: number;
	priority?: number;
};

type NearMiss = { stub_id: number; name: string; method: string; path: string; differences: string[] };
type RequestLog = { request_id: string; method: string; path: string; status: number; matched: boolean; created_at: string; near_misses?: NearMiss[] };

const RestStubList = ({ ProjectId, restStubs, setRestStubs}: { ProjectId: string, restStubs: RestStub[], setRestStubs: React.Dispatch<React.SetStateAction<RestStub[]>> }) => {
	const [showLogs, setShowLogs] = useState(false);
	const [showScenarios, setShowScenarios] = useState(false);
	const [matchFilter, setMatchFilter] = useState("");
	const queryClient = useQueryClient();
	const resetLog = useMutation({
		mutationFn: (project: string) => apiClient({ url: BASE_URL + `/projects/${project}/stub-requests`, method: "DELETE" }),
		onSuccess: (_, project) => queryClient.invalidateQueries({ queryKey: ["restRequestLogs", project] }),
	});
	const deleteEntry = useMutation({
		mutationFn: ({project, id}: {project: string; id: string}) => apiClient({
			url: BASE_URL + `/projects/${project}/stub-requests/${id}`,
			method: "DELETE",
			validateStatus: (status: number) => status === 204 || status === 404,
		}),
		onSuccess: (_, { project }) => queryClient.invalidateQueries({ queryKey: ["restRequestLogs", project] }),
	});
	const { data: requestLogs, isError: logError, isLoading: loadingLog } = useQuery<RequestLog[]>({
		queryKey: ["restRequestLogs", ProjectId, matchFilter],
		enabled: showLogs,
		queryFn: async () => (await apiClient({
			url: BASE_URL + `/projects/${ProjectId}/stub-requests`,
			params: { limit: 500, matched: matchFilter || undefined },
		})).data,
	});
	const exportMappings = async (format: "openapi" | "wiremock") => {
		try {
			const response = await apiClient({ url: BASE_URL + `/projects/${ProjectId}/${format}`, method: "GET" });
			const blob = new Blob([JSON.stringify(response.data, null, 2)], { type: "application/json" });
			const url = URL.createObjectURL(blob); const link = document.createElement("a");
			link.href = url; link.download = `project-${ProjectId}-${format}.json`; link.click(); URL.revokeObjectURL(url);
		} catch (error) {
            const detail = isAxiosError(error) && typeof error.response?.data === "string" ? error.response.data.trim() : "";
            alert(detail || `${format} export failed.`);
        }
	};
	const importArchive = (format: "openapi" | "har" | "postman" | "wiremock") => async (event: React.ChangeEvent<HTMLInputElement>) => {
		const file = event.target.files?.[0]; if (!file) return;
		try {
			const contents = await file.text();
			await apiClient({ url: BASE_URL + `/projects/${ProjectId}/${format}`, method: "POST", headers: { "Content-Type": format === "openapi" ? "application/yaml" : "application/json" }, data: contents });
			setRestStubs((await apiClient({ url: BASE_URL + `/projects/${ProjectId}/stub`, method: "GET" })).data || []);
			await queryClient.invalidateQueries({ queryKey: ["restScenarios", ProjectId] });
		} catch { alert(`${format.toUpperCase()} import failed. Check the file for unsupported or conflicting routes.`); }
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
				const data = res.data ?? []

				setRestStubs(data)
				return data;
			} catch (error) {
				console.log(error);
			}
		},
	});

	return (
		<>
			{isLoading && (
				<Flex justifyContent={"center"} my={4} aria-label="Loading stubs">
					<Spinner size={"xl"} />
				</Flex>
			)}
			<div className="stub-toolbar">
				<Text className="section-copy">{restStubs.length} {restStubs.length === 1 ? 'endpoint' : 'endpoints'}</Text>
				<HStack className="stub-toolbar__actions" gap={2} flexWrap="wrap">
					<Button onClick={() => exportMappings("openapi")}>Export OpenAPI</Button>
					<Button as="label">Import OpenAPI<input hidden type="file" accept="application/json,application/yaml,.json,.yaml,.yml" onChange={importArchive("openapi")} /></Button>
					<Button as="label">Import HAR<input hidden type="file" accept=".har" onChange={importArchive("har")} /></Button>
					<Button as="label">Import Postman<input hidden type="file" accept=".json" onChange={importArchive("postman")} /></Button>
					<Button as="label">Import WireMock<input hidden type="file" accept=".json" onChange={importArchive("wiremock")} /></Button>
                    <Button onClick={() => exportMappings("wiremock")}>Export WireMock</Button>
					<Button onClick={() => setShowLogs((shown) => !shown)}>{showLogs ? "Hide request log" : "Show request log"}</Button>
					<Button aria-expanded={showScenarios} onClick={() => setShowScenarios(!showScenarios)}>{showScenarios ? "Hide scenarios" : "Show scenarios"}</Button>
				</HStack>
			</div>
			{showScenarios && <ScenarioPanel key={ProjectId} project={ProjectId} />}
			{showLogs && <Box className="request-log">
					<label>Show requests <select value={matchFilter} onChange={(event) => setMatchFilter(event.target.value)}>
						<option value="">All</option>
						<option value="true">Matched</option>
						<option value="false">Unmatched</option>
					</select></label>
					<Button disabled={resetLog.isPending} onClick={() => {
						if (window.confirm("Clear all recorded requests for this project?")) resetLog.mutate(ProjectId);
					}}>Clear request log</Button>
					{resetLog.isError && <Text role="alert">Could not clear the request log.</Text>}
					{logError && <Text role="alert">Could not load the request log.</Text>}
					{loadingLog && <Spinner aria-label="Loading request log" />}
					{requestLogs?.map((entry) => <Box key={entry.request_id}>
						<Text>{new Date(entry.created_at).toLocaleString()} · {entry.method} {entry.path} · {entry.status} {entry.matched ? "matched" : "unmatched"}</Text>
						{!!entry.near_misses?.length && <details>
							<summary>Closest stubs</summary>
							<ol>{entry.near_misses.map((stub) => <li key={stub.stub_id}>
								<strong>{stub.name}</strong> · {stub.method} {stub.path} · Mismatch: {stub.differences.join(", ")}
							</li>)}</ol>
						</details>}
						<Button size="xs" aria-label={`Delete request ${entry.request_id}`} disabled={deleteEntry.isPending} onClick={() => {
							if (window.confirm(`Delete recorded request ${entry.method} ${entry.path}?`)) {
								deleteEntry.mutate({project: ProjectId, id: entry.request_id});
							}
						}}>Delete request</Button>
						{deleteEntry.isError && deleteEntry.variables?.project === ProjectId && deleteEntry.variables.id === entry.request_id &&
							<Text role="alert">Could not delete this request.</Text>}
					</Box>)}
					{!logError && requestLogs?.length === 0 && <Text>{matchFilter ? "No requests match this filter." : "No requests recorded yet."}</Text>}
				</Box>}
			<div className="stub-list">
				{restStubs?.map((Project) => <RestStubItem key={Project.id} Project={Project} />)}
				{!isLoading && restStubs.length === 0 && <div className="empty-state"><div className="empty-state__mark">↗</div><Text className="section-title">No request stubs yet</Text><Text className="section-copy">Add an endpoint to start shaping your mock API.</Text></div>}
			</div>
		</>
	);
};
export default RestStubList;
