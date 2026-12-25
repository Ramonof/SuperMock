import JournalField from "./JournalField";
import { LuRefreshCw } from "react-icons/lu";
import StubLanding from "./StubLanding";
import { Link } from "@tanstack/react-router";
import RequestTable from "./RequestTable";
import EndpointSettings from "./EndpointSettings";
import ProjectVersions from "@/components/project/ProjectVersions";
import { EndpointSidebar, type SidebarView } from "./EndpointSidebar";
import HttpHistory from '@/components/tools/HttpHistory'
import MappingManager from '@/components/tools/MappingManager'
import ImportJobs from '@/components/tools/ImportJobs'
import WireProject from '@/components/tools/WireProject'
import ToolDialog from '@/components/tools/ToolDialog'
import type { ChunkedDelay, DelayDistribution } from "./ResponseDelayFields";
import { isAxiosError } from "axios";
import { Flex, Spinner, Text, Button, Box } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import RestStubItem from "./RestStubItem";
import StubBrowser from "./StubBrowser";
import type { OperationTarget } from "./operationSelection";
import { ClientIPMatch } from "./ClientIPField";
import ClearHttpStubs from "./ClearHttpStubs";
import MatchedStub, { type StubMatch } from "./MatchedStub";
import { useCSVSourceCatalog, type CSVSourceRef } from "./csvSourceCatalog";
import ScenarioPanel from "./ScenarioPanel";
import JournalSnapshot from "./JournalSnapshot";
import ProxyRecordingPanel from "./ProxyRecordingPanel";
import RateLimitsPanel from "./RateLimitsPanel";
import ProjectDelayPanel from "./ProjectDelayPanel";
import ChaosPanel from "./ChaosPanel";
import { JournalCaptureSettings, RecordedRequestData, RecordedResponse, RecordedWebhookMessages } from "./JournalCapture";
import CSVSourcePanel from "./CSVSourcePanel";
import DatabaseSourcesPanel from "./DatabaseSourcesPanel";
import OpenAPIContractPanel, { type ContractTab } from "./OpenAPIContractPanel";
import GraphQLSchemaPanel from "./GraphQLSchemaPanel";
import MountebankImport from "./MountebankImport";
import WireMockImport from "./WireMockImport";
import StatefulSet from "./StatefulSet";
import MockAssistant from "./MockAssistant";
import apiClient from "@/utils/request";
import { useEffect, useMemo, useRef, useState } from "react";
import { focusSection, useShortcut } from "@/components/generic/Shortcuts";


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
	request_conditions?: Record<string, unknown> & {dataSource?: CSVSourceRef};
	response_delay_ms: number;
	delay_distribution?: DelayDistribution;
	rate_limit_name?: string;
	fault?: string;
	chunked_delay?: ChunkedDelay;
	priority?: number;
};

type NearMiss = { stub_id: number; name: string; method: string; path: string; differences: string[] };
function validMatcherJSON(text: string, kind: "array" | "object") {
	if (!text.trim()) return true;
	try {
		const rules: unknown = JSON.parse(text);
		if (kind === "object") return rules !== null && typeof rules === "object" && !Array.isArray(rules) && Object.keys(rules).length > 0;
		return Array.isArray(rules) && rules.length > 0 && rules.every(rule =>
			rule !== null && typeof rule === "object" && !Array.isArray(rule));
	} catch {
		return false;
	}
}
type ValidationIssue = { httpMessage: "request" | "response"; within: string; rule: string; field?: string };
type WebhookEvent = {hasMessages?: boolean; result: string; method?: string; origin?: string; status?: number; started?: string; finished?: string};
export type RequestLog = StubMatch & { webhook_events?: WebhookEvent[]; grpc_reason?: string; request_id: string; method: string; path: string; status: number; created_at: string; near_misses?: NearMiss[]; validation_issues?: ValidationIssue[]; can_convert?: boolean; has_request_body?: boolean; has_request_fields?: boolean; response_uuid?: string };

const RestStubList = ({ ProjectId, restStubs, setRestStubs, initialTarget, standalone, landing, children, openGraphQL }: { landing?: boolean, children?: React.ReactNode, openGraphQL?: boolean, standalone?: boolean, initialTarget?: "log" | "stubs", ProjectId: string, restStubs: RestStub[], setRestStubs: React.Dispatch<React.SetStateAction<RestStub[]>> }) => {
	const { sourceWarning } = useCSVSourceCatalog(ProjectId, !!restStubs?.some(stub => stub.request_conditions?.dataSource));
	const stubNames = useMemo(() => new Map(restStubs
		.filter(stub => String(stub.project_id) === ProjectId)
		.map(stub => [stub.id, stub.name])), [ProjectId, restStubs]);
	const [view, setView] = useState<SidebarView>("list");
	const sidebar = !!children || !!landing;
    const [contractTab, setContractTab] = useState<ContractTab>("Document");
	const [showSettings, setShowSettings] = useState(false);
	const [showList, setShowList] = useState(false);
	const [folded, setFolded] = useState(false);
	function selectView(next: SidebarView, tab: ContractTab = "Document") {
		setView(next);
		if (next === "scenarios") setShowScenarios(true);
		if (next === "settings") setShowSettings(true);
		if (next === "chaos") setShowChaos(true);
		if (next === "contract") { setShowContract(true); setContractTab(tab); }
		if (next === "log") setShowLogs(true);
		setShowList(false);
		setFolded(false);
	}
	const [showLogs, setShowLogs] = useState(initialTarget === "log");
	const list = useRef<HTMLDivElement>(null);
	const log = useRef<HTMLDivElement>(null);
	const [target, setTarget] = useState(initialTarget);
	useShortcut("S", "Go to REST stubs", () => { selectView("list"); setShowList(true); setTarget("stubs"); });
	useShortcut("R", "Go to request log", () => {
		selectView("log");
		setTarget("log");
	});
	useEffect(() => {
		if (!target) return;
		focusSection(target === "log" ? log.current : list.current);
		setTarget(undefined);
	}, [target]);
	const [showScenarios, setShowScenarios] = useState(false);
	const [showRecording, setShowRecording] = useState(false);
	const [showLimits, setShowLimits] = useState(false);
	const [showDelay, setShowDelay] = useState(false);
	const [showChaos, setShowChaos] = useState(false);
	const [showSources, setShowSources] = useState(false);
	const [showDatabaseSources, setShowDatabaseSources] = useState(false);
	const [showContract, setShowContract] = useState(false);
	const [operationTarget, setOperationTarget] = useState<OperationTarget>();
	const [showGraphQL, setShowGraphQL] = useState(!!openGraphQL);
	const [generateParameters, setGenerateParameters] = useState(false);
	const [matchFilter, setMatchFilter] = useState("");
	const [methodFilter, setMethodFilter] = useState("");
	const [pathFilter, setPathFilter] = useState("");
	const [searchFilter, setSearchFilter] = useState("");
	const [bodyPatterns, setBodyPatterns] = useState("");
	const [headerPatterns, setHeaderPatterns] = useState("");
	const [peer, setPeer] = useState({mode: "", value: ""});
	const [scheme, setScheme] = useState("");
	const [host, setHost] = useState("");
	const [port, setPort] = useState("");
	const [urlFilter, setUrlFilter] = useState("");
	const [pathPatterns, setPathPatterns] = useState("");
	const [urlMode, setUrlMode] = useState("url");
	const [cookiePatterns, setCookiePatterns] = useState("");
	const [multipartPatterns, setMultipartPatterns] = useState("");
	const [formPatterns, setFormPatterns] = useState("");
	const [queryPatterns, setQueryPatterns] = useState("");
	const [statusFilter, setStatusFilter] = useState("");
	const filters = new URLSearchParams();
	if (searchFilter.trim()) filters.set("search", searchFilter);
	if (bodyPatterns.trim()) filters.set("bodyPatterns", bodyPatterns);
	if (headerPatterns.trim()) filters.set("headers", headerPatterns);
	if (peer.mode) filters.set("clientIp", JSON.stringify({[peer.mode]: peer.value}));
	if (scheme) filters.set("scheme", scheme);
	if (host) filters.set("host", host);
	if (port) filters.set("port", port);
	if (urlFilter) filters.set(urlMode, urlFilter);
    const usePathPatterns = urlMode === "urlPathTemplate" && pathPatterns.trim() !== "";
    if (usePathPatterns) filters.set("pathParameters", pathPatterns);
	if (cookiePatterns.trim()) filters.set("cookies", cookiePatterns);
	if (multipartPatterns.trim()) filters.set("multipartPatterns", multipartPatterns);
	if (formPatterns.trim()) filters.set("formParameters", formPatterns);
	if (queryPatterns.trim()) filters.set("queryParameters", queryPatterns);
	if (matchFilter) filters.set("matched", matchFilter);
	if (methodFilter) filters.set("method", methodFilter);
	if (pathFilter) filters.set("path", pathFilter);
	if (statusFilter) filters.set("status", statusFilter);
	const validPathStatus = (!pathFilter || pathFilter.startsWith("/")) && (!statusFilter || /^[1-5]\d{2}$/.test(statusFilter));
	const validPatterns = validMatcherJSON(bodyPatterns, "array");
	const validPathPatterns = !usePathPatterns || (!!urlFilter && validMatcherJSON(pathPatterns, "object"));
	const validFields = [headerPatterns, queryPatterns, cookiePatterns, formPatterns].every(value => validMatcherJSON(value, "object"));
	const validMultipart = validMatcherJSON(multipartPatterns, "array");
	const validPeer = !peer.mode || peer.value.trim().length > 0;
	const validFilters = validPeer && validPathStatus && validPatterns && validFields && validMultipart && validPathPatterns;
	const queryClient = useQueryClient();
	const convert = useMutation({
		mutationFn: async ({project,id}: {project:string; id:string}) =>
			(await apiClient({url: BASE_URL + `/projects/${project}/stub-requests/${id}/convert`, method: "POST"})).data as RestStub,
		onSuccess: (_, {project}) => queryClient.invalidateQueries({queryKey:["getRestStubs", project]}),
	});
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
	const deleteFiltered = useMutation({
		mutationFn: async ({project, criteria}: {project: string; criteria: string}) => (await apiClient({
			url: BASE_URL + `/projects/${project}/stub-requests/remove?${criteria}`, method: "POST",
		})).data as {deleted: number},
		onSuccess: (_, {project}) => queryClient.invalidateQueries({queryKey: ["restRequestLogs", project]}),
	});
	const { data: requestLogs, error: logError, isLoading: loadingLog, isFetching: fetchingLog, refetch: refreshLog } = useQuery<RequestLog[]>({
		queryKey: ["restRequestLogs", ProjectId, filters.toString()],
		enabled: (sidebar ? view === "log" : showLogs) && validFilters,
		refetchInterval: query => query.state.data?.some(entry => Date.now() - Date.parse(entry.created_at) < 120000 &&
			entry.webhook_events?.some(event => event.result === "scheduled" || event.result === "sending")) ? 1000 : false,
		retry: (attempt, error) => !(isAxiosError(error) && error.response?.status === 400) && attempt < 3,
		queryFn: async ({signal}) => (await apiClient({
			url: BASE_URL + `/projects/${ProjectId}/stub-requests`,
			signal,
			params: { limit: 500, ...Object.fromEntries(filters) },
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
	const refreshImported = async () => {
		await refetch({ throwOnError: true });
		await queryClient.invalidateQueries({ queryKey: ["restScenarios", ProjectId] });
	};
	const importArchive = (format: "openapi" | "har" | "postman") => async (event: React.ChangeEvent<HTMLInputElement>) => {
		const file = event.target.files?.[0]; if (!file) return;
		event.target.value = "";
		try {
			const contents = await file.text();
			let params: Record<string, string | boolean> | undefined;
			if (format === "openapi" && generateParameters) params = { generateParameters: true };
			await apiClient({ url: BASE_URL + `/projects/${ProjectId}/${format}`, method: "POST",
				params,
				headers: { "Content-Type": format === "openapi" ? "application/yaml" : "application/json" }, data: contents });
			await refreshImported();
		} catch (error) {
			const detail = isAxiosError(error) && typeof error.response?.data === "string" ? error.response.data.trim() : "";
			alert(detail || `${format.toUpperCase()} import failed. Check the file for unsupported or conflicting routes.`);
		}
	};
	const { data, isLoading, refetch, isFetching, isError, isFetchedAfterMount } = useQuery<RestStub[]>({
        queryKey: ["getRestStubs", ProjectId],
        retry: false,
        queryFn: async ({signal}) => {
            const res = await apiClient({ url: BASE_URL + `/projects/${ProjectId}/stub`, signal, method: 'get' });
            return res.data ?? [];
        },
    });
    useEffect(() => {
        if (data) setRestStubs(data);
    }, [data, setRestStubs]);

    const tools = <>
			<details className="stub-toolbar" open>
				<summary>Endpoint tools <span>{restStubs.length} {restStubs.length === 1 ? 'endpoint' : 'endpoints'}</span></summary>
				<div className="tool-groups">
					<section className="tool-group">
						<h3>Traffic &amp; stubs</h3>
                        {sidebar && <Link to="/project/$projectId/rest/stubs" hash="manage" params={{ projectId: ProjectId }}>Manage endpoints</Link>}
						<ToolDialog title="HTTP history" topic="log"><HttpHistory key={ProjectId} project={ProjectId} /></ToolDialog>
						{!sidebar && <Button aria-expanded={showLogs} onClick={() => setShowLogs((shown) => !shown)}>{showLogs ? "Hide request log" : "Show request log"}</Button>}
						<Button onClick={() => setShowRecording(!showRecording)} aria-expanded={showRecording}>Record traffic</Button>
						<MockAssistant key={"ai-" + ProjectId} project={ProjectId} stubs={restStubs} refresh={refreshImported} />
						{!sidebar && <StatefulSet key={"set-" + ProjectId} project={ProjectId} refresh={refreshImported} />}
						{standalone && <ClearHttpStubs key={"clear-" + ProjectId} project={ProjectId} count={stubNames.size} />}
					</section>
					<section className="tool-group">
						<h3>State &amp; behavior</h3>
						{!sidebar && <Button aria-expanded={showScenarios} onClick={() => setShowScenarios(!showScenarios)}>{showScenarios ? "Hide scenarios" : "Show scenarios"}</Button>}
						<Button aria-expanded={showSources} onClick={() => setShowSources(!showSources)}>{showSources ? "Hide CSV sources" : "Show CSV sources"}</Button>
						<Button aria-expanded={showDatabaseSources} onClick={() => setShowDatabaseSources(!showDatabaseSources)}>Database sources</Button>
						<Button aria-expanded={showLimits} onClick={() => sidebar ? selectView("settings") : setShowLimits(!showLimits)}>Rate limits</Button>
						<Button aria-expanded={showDelay} onClick={() => sidebar ? selectView("chaos") : setShowDelay(!showDelay)}>Project delay</Button>
						{!sidebar && <Button aria-expanded={showChaos} onClick={() => setShowChaos(!showChaos)}>Project chaos</Button>}
					</section>
					<section className="tool-group">
						<h3>API contracts</h3>
						<Button aria-expanded={showGraphQL} onClick={() => setShowGraphQL(!showGraphQL)}>GraphQL schema</Button>
						{!sidebar && <Button aria-expanded={showContract} onClick={() => { setOperationTarget(undefined); setShowContract(!showContract); }}>OpenAPI validation</Button>}
						<Button onClick={() => exportMappings("openapi")}>Export OpenAPI</Button>
						<Button as="label" className="file-button">Import OpenAPI<input type="file" accept="application/json,application/yaml,.json,.yaml,.yml" onChange={importArchive("openapi")} /></Button>
						<label><input type="checkbox" checked={generateParameters} onChange={e => setGenerateParameters(e.target.checked)} /> Generate OpenAPI path and query values</label>
					</section>
					<section className="tool-group">
						<h3>Import &amp; export</h3>
						<Button as="label" className="file-button">Import HAR<input type="file" accept=".har" onChange={importArchive("har")} /></Button>
						<Button as="label" className="file-button">Import Postman<input type="file" accept=".json" onChange={importArchive("postman")} /></Button>
						<MountebankImport key={"mb-" + ProjectId} project={ProjectId} />
						<WireMockImport key={ProjectId} project={ProjectId} refresh={refreshImported} />
						<ToolDialog title="WireMock mappings" topic="mappings"><MappingManager key={ProjectId} project={ProjectId} refresh={refreshImported} /></ToolDialog>
						<ToolDialog title="Import jobs" topic="tools"><ImportJobs key={ProjectId} project={ProjectId} refresh={refreshImported} /></ToolDialog>
						<ToolDialog title="Replace mappings" topic="tools"><WireProject project={ProjectId} refresh={refreshImported} /></ToolDialog>
						<Button onClick={() => exportMappings("wiremock")}>Export WireMock</Button>
					</section>
				</div>
			</details>
			{showRecording && <ProxyRecordingPanel key={ProjectId} project={ProjectId} />}
			{!sidebar && showScenarios && <ScenarioPanel key={ProjectId} project={ProjectId} />}
			{showLimits && <RateLimitsPanel key={ProjectId} project={ProjectId} />}
			{showDelay && <ProjectDelayPanel key={ProjectId} project={ProjectId} />}
			{!sidebar && showChaos && <ChaosPanel key={ProjectId} project={ProjectId} />}
			{showSources && <CSVSourcePanel key={ProjectId} project={ProjectId} />}
			{showDatabaseSources && <DatabaseSourcesPanel key={ProjectId} project={ProjectId} />}
			{!sidebar && showContract && <OpenAPIContractPanel key={ProjectId} project={ProjectId} target={operationTarget} />}
			{showGraphQL && <GraphQLSchemaPanel key={ProjectId} project={ProjectId} />}
		</>;
	const journal = showLogs && <Box id="request-log" role="region" aria-label="Request log" tabIndex={-1} ref={log} className="request-log">
					<div className="journal-controls">
                        <label>Show requests
                            <select value={matchFilter} onChange={event => setMatchFilter(event.target.value)}>
                                <option value="">All</option>
                                <option value="true">Matched</option>
                                <option value="false">Unmatched</option>
                            </select>
                        </label>
                        <Button type="button" disabled={!validFilters || fetchingLog} onClick={() => void refreshLog()}>
                            <LuRefreshCw aria-hidden /> Refresh request log
                        </Button>
                        <label>Log method
                            <input placeholder="Any method" value={methodFilter} onChange={e => setMethodFilter(e.target.value.toUpperCase())} />
                        </label>
                        <label>Search log
                            <input type="search" placeholder="Path, method, status, body or diagnostics" value={searchFilter} onChange={e => setSearchFilter(e.target.value)} />
                        </label>
                    </div>
                    <details open={!sidebar || undefined}>
                        <summary>Advanced filters and recording</summary>
                        <JournalCaptureSettings key={ProjectId} project={ProjectId} />
                        <div className="journal-options journal-filters">
                            <h3>Filter recorded requests</h3>
                            <p>Requests must match all active filters. You can only search data that was recorded when the request arrived.</p>
                            <JournalField label="Recorded body patterns" hint="Enter a JSON array of rules to check saved request bodies, such as a JSONPath expression.">
                                <textarea placeholder={'[{"matchesJsonPath":"$.order.id"}]'} value={bodyPatterns} onChange={e => setBodyPatterns(e.target.value)} />
                            </JournalField>
                            <ClientIPMatch recorded mode={peer.mode} value={peer.value}
                                update={(mode, value) => setPeer({mode, value: mode ? value : ""})} />
                            {!validPeer && <Text role="alert">Enter a client IP address or pattern.</Text>}
                            <JournalField label="Recorded scheme" hint="Limit requests to HTTP or HTTPS using the recorded origin.">
                                <select value={scheme} onChange={e => setScheme(e.target.value)}><option value="">Any</option><option>http</option><option>https</option></select>
                            </JournalField>
                            <JournalField label="Recorded host" hint="Match the recorded hostname, for example api.example.org. Omit the scheme and port.">
                                <input value={host} onChange={e => setHost(e.target.value)} />
                            </JournalField>
                            <JournalField label="Recorded port" hint="Match the port of the recorded origin, for example 443.">
                                <input inputMode="numeric" value={port} onChange={e => setPort(e.target.value)} />
                            </JournalField>
                            <JournalField label="Recorded URL match" hint="Choose which parts to compare and how to match them. Path-only modes ignore the query string.">
                                <select value={urlMode} onChange={e => setUrlMode(e.target.value)}>
                                    <option value="url">Exact path and query</option><option value="urlPattern">Path and query regex</option>
                                    <option value="urlPathTemplate">Path template</option><option value="urlPath">Exact path</option><option value="urlPathPattern">Path regex</option>
                                </select>
                            </JournalField>
                            <JournalField label="Recorded URL filter" hint="Enter the path and query, a regular expression or a template such as /orders/{id} for the selected mode.">
                                <input value={urlFilter} onChange={e => setUrlFilter(e.target.value)} />
                            </JournalField>
                            {urlMode === "urlPathTemplate" && <JournalField label="Recorded path parameters" hint="Match named values from the path template. For /orders/{id}, add a JSON rule for id.">
                                <textarea placeholder={'{"id":{"equalTo":"42"}}'} value={pathPatterns} onChange={e => setPathPatterns(e.target.value)} />
                            </JournalField>}
                            {!validPathPatterns && <Text role="alert">Enter a path template and a JSON object of named path matchers.</Text>}
                            <JournalField label="Recorded header patterns" hint="Enter a JSON object with rules for saved request headers, keyed by header name.">
                                <textarea placeholder={'{"X-Region":{"equalTo":"west"}}'} value={headerPatterns} onChange={e => setHeaderPatterns(e.target.value)} />
                            </JournalField>
                            <JournalField label="Recorded multipart patterns" hint="Enter an array of rules for individual parts of a saved multipart body, such as an uploaded file.">
                                <textarea placeholder={'[{"name":"receipt","bodyPatterns":[{"contains":"tea"}]}]'} value={multipartPatterns} onChange={e => setMultipartPatterns(e.target.value)} />
                            </JournalField>
                            <JournalField label="Recorded form parameters" hint="Match named fields in a saved URL-encoded form body using JSON rules.">
                                <textarea placeholder={'{"sku":{"equalTo":"tea"}}'} value={formPatterns} onChange={e => setFormPatterns(e.target.value)} />
                            </JournalField>
                            <JournalField label="Recorded cookie patterns" hint="Match saved cookie values using a JSON rule for each cookie name.">
                                <textarea placeholder={'{"tier":{"equalTo":"gold"}}'} value={cookiePatterns} onChange={e => setCookiePatterns(e.target.value)} />
                            </JournalField>
                            <JournalField label="Recorded query patterns" hint="Match saved query parameter values using a JSON rule for each parameter name.">
                                <textarea placeholder={'{"tag":{"contains":"blue"}}'} value={queryPatterns} onChange={e => setQueryPatterns(e.target.value)} />
                            </JournalField>
                            <JournalField label="Log path" hint="Enter the exact request path without its query string, for example /orders/42.">
                                <input value={pathFilter} onChange={e => setPathFilter(e.target.value)} />
                            </JournalField>
                            <JournalField label="Log status" hint="Show requests that returned a particular HTTP status code, such as 404.">
                                <input inputMode="numeric" value={statusFilter} onChange={e => setStatusFilter(e.target.value)} />
                            </JournalField>
                            {!validPathStatus && <Text role="alert">Use a path starting with / and a status between 100 and 599.</Text>}
                            {!validMultipart && <Text role="alert">Enter a nonempty JSON array of multipart matchers.</Text>}
                            {!validPatterns && <Text role="alert">Enter a nonempty JSON array of body matchers.</Text>}
                            {!validFields && <Text role="alert">Enter a JSON object with at least one named field matcher.</Text>}
                        </div>
                    </details>
                    {filters.size > 0 && <Button disabled={!validFilters || !requestLogs?.length || !!logError || deleteFiltered.isPending} onClick={() => {
						const description = Array.from(filters, ([key, value]) => `${key}=${value}`).join(", ");
						if (window.confirm(`Delete all project requests matching ${description}, including matches beyond the displayed list?`)) {
							deleteFiltered.mutate({project: ProjectId, criteria: filters.toString()});
						}
					}}>Delete filtered requests</Button>}
					{deleteFiltered.variables?.project === ProjectId && deleteFiltered.variables.criteria === filters.toString() && <>
						{deleteFiltered.isError && <div role="alert">Could not delete filtered requests.</div>}
						{deleteFiltered.isSuccess && <div role="status">Deleted {deleteFiltered.data.deleted} matching requests.</div>}
					</>}
					<Button disabled={resetLog.isPending} onClick={() => {
						if (window.confirm("Clear all recorded requests for this project?")) resetLog.mutate(ProjectId);
					}}>Clear request log</Button>
					{resetLog.isError && <Text role="alert">Could not clear the request log.</Text>}
					{logError && <Text role="alert">{isAxiosError(logError) && logError.response?.status === 400 && typeof logError.response.data === "string"
						? logError.response.data.trim() : "Could not load the request log."}</Text>}
					{loadingLog && <Spinner aria-label="Loading request log" />}
					<JournalSnapshot key={ProjectId + ":" + filters.toString()} project={ProjectId} entries={validFilters && !logError ? requestLogs : undefined}>
					{selector => {
                    const details = (entry: RequestLog) => <Box key={entry.request_id}>
						{!sidebar && <Text data-request-id={entry.request_id}>{new Date(entry.created_at).toLocaleString()} · {entry.method} {entry.path} · {entry.grpc_code !== undefined ? `gRPC ${entry.grpc_code} ${entry.grpc_reason ?? ""}` : entry.status || "No HTTP response"} {entry.matched ? "matched" : "unmatched"}</Text>}
						{!sidebar && <MatchedStub project={ProjectId} entry={entry} names={stubNames} />}
						 {!!entry.webhook_events?.length && <details>
							<summary>Webhook deliveries</summary>
							<ol>{entry.webhook_events.map((event, index) => <li key={index}>
								{[event.method, event.origin, event.result, event.status && "HTTP " + event.status].filter(Boolean).join(" · ")}
								{event.hasMessages && <RecordedWebhookMessages project={ProjectId} id={entry.request_id} index={index} />}
                                {event.finished && <time dateTime={event.finished}> · {new Date(event.finished).toLocaleTimeString()}</time>}
							</li>)}</ol>
						</details>}
						{(entry.has_request_body || entry.has_request_fields) && <RecordedRequestData expanded={sidebar} project={ProjectId} id={entry.request_id} hasFields={entry.has_request_fields} />}
						{sidebar && <>
                            {!entry.has_request_body && !entry.has_request_fields && <p>Request fields and body were not recorded.</p>}
                            <h3>Response</h3>
                            <MatchedStub project={ProjectId} entry={entry} names={stubNames} />
                            <p>{entry.grpc_code !== undefined ? `gRPC ${entry.grpc_code} ${entry.grpc_reason ?? ""}` : entry.status ? `HTTP ${entry.status}` : "No HTTP response"}</p>
                            {!entry.response_uuid && <p>Response content was not recorded.</p>}
                        </>}
                        {selector(entry)}
						{entry.response_uuid && <RecordedResponse expanded={sidebar} project={ProjectId} uuid={entry.response_uuid} />}
						{entry.can_convert && <Button size="xs" disabled={convert.isPending}
							onClick={() => convert.mutate({project:ProjectId,id:entry.request_id})}>Convert to stub</Button>}
						{convert.variables?.project === ProjectId && convert.variables.id === entry.request_id &&
							(convert.isSuccess ? <Text role="status">Created {convert.data.name}.</Text> :
							 convert.isError ? <Text role="alert">{isAxiosError(convert.error) && convert.error.response?.status === 409
								? "A stub with this name or route already exists, or the recording is unavailable." : "Could not convert this request."}</Text> : null)}
						{!sidebar && !!entry.validation_issues?.length && <details>
							<summary>{entry.validation_issues.every(issue => issue.within === "GraphQL") ? "GraphQL" :
								entry.validation_issues.some(issue => issue.within === "GraphQL") ? "API" : "OpenAPI"} validation issues</summary>
							<ul>{entry.validation_issues.map((issue, index) => <li key={index}>
								{issue.httpMessage === "request" ? "Request" : "Response"} · {issue.within}{issue.field && ` ${issue.field}`} · {issue.rule}
							</li>)}</ul>
						</details>}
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
					</Box>;
                    return sidebar ? validFilters && !logError && requestLogs?.length ?
                        <RequestTable entries={requestLogs} names={stubNames} details={details} /> : null
                        : requestLogs?.map(details);
                    }}
					</JournalSnapshot>
					{!logError && requestLogs?.length === 0 && <Text>{filters.size ? "No requests match this filter." : "No requests recorded yet."}</Text>}
				</Box>;
	const browser = <>
            {!landing && isError && <p role="alert">Could not load stubs. <button onClick={() => void refetch()}>Try again</button></p>}
			{isLoading && (
				<Flex justifyContent={"center"} my={4} aria-label="Loading stubs">
					<Spinner size={"xl"} />
				</Flex>
			)}
			<div className="stub-list" tabIndex={-1} ref={list} role="region" aria-label="REST stubs">
				<StubBrowser allowCreate refresh={sidebar ? () => void refetch() : undefined} fetching={isFetching} key={ProjectId} project={ProjectId} stubs={restStubs}
					editOperation={(operation, revision) => {
						selectView("contract");
						setOperationTarget({ project: ProjectId, revision, operation });
						setShowContract(true);
					}} renderStub={stub =>
					<RestStubItem preview={sidebar} key={stub.id} Project={stub} sourceWarning={sourceWarning(stub.request_conditions?.dataSource)} />
				} empty={!landing && !isError && !isLoading && <div className="empty-state"><div className="empty-state__mark">↗</div><Text className="section-title">No request stubs yet</Text><Text className="section-copy">Add an endpoint to start shaping your mock API.</Text></div>} />
			</div>
		</>;
	if (!sidebar) return <>{tools}{journal}{browser}</>;
    // Resolve the index before mounting interactive project controls so a redirect
    // cannot discard a just-opened tool or a draft.
    const entry = landing && <StubLanding projectId={ProjectId} loading={!isFetchedAfterMount || isFetching}
        first={data?.[0]?.id} failed={isError} retry={() => void refetch()} />;
    if (entry && (!isFetchedAfterMount || (!isError && data?.length))) return entry;
	return <EndpointSidebar project={ProjectId} count={restStubs.length} view={view} select={selectView} refresh={refreshImported}
		showList={showList} toggleList={setShowList} folded={folded} setFolded={setFolded}
		panels={{
			list: browser, tools, log: journal,
			settings: showSettings && <EndpointSettings project={ProjectId} />,
			scenarios: showScenarios && <ScenarioPanel project={ProjectId} />,
			chaos: showChaos && <ChaosPanel workspace project={ProjectId} />,
			contract: showContract && <OpenAPIContractPanel tab={contractTab} onTab={setContractTab} project={ProjectId} target={operationTarget} />,
			history: view === "history" && <div className="project-tools"><ProjectVersions project={ProjectId} expanded /></div>,
		}}>
		{entry || children}
    </EndpointSidebar>;
};
export default RestStubList;
