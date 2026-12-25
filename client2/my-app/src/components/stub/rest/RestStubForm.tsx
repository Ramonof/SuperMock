import ResponseOptions, { ResponseHeaderRows } from "./ResponseOptions";
import { CodeField, RequestConditions } from "./CodeField";
import type { operationDraft } from "./openapiOperations";
import { stubMethods } from "@/utils/httpMethods";
import FileResponseFields, { fileProblem, readFileDraft, serializeFiles } from "./FileResponseFields";
import StubSectionHeading from "./StubSectionHeading";
import MountebankCopyFields, { readCopyDraft, serializeCopy } from "./MountebankCopyFields";
import ProxyResponseFields, { readProxyDraft, serializeProxy } from "./ProxyResponseFields";
import ClientIPField from "./ClientIPField";
import MatcherFields, { StubDescription } from "./MatcherFields";
import WebhookFields from "./WebhookFields";
import { RateLimitField } from "./RateLimitsPanel";
import ResponseDelayFields, { type DelayDistribution, type ChunkedDelay } from "./ResponseDelayFields";
import { UrlMatchMode, writeUrlMatch, type UrlMode } from "./UrlMatchMode";
import CSVBindingFields from "./CSVBindingFields";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { Input, Button, Spinner, Stack, Text, Select } from "@chakra-ui/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { IoMdAdd } from "react-icons/io";

const RestStubForm = ({ ProjectId, initial }: { ProjectId: string; initial?: ReturnType<typeof operationDraft> }) => {
	const [urlMode, setUrlMode] = useState<UrlMode>("path");
	const [conditions, setConditions] = useState("{}");
	const [priority, setPriority] = useState(5);
	const [newRestStubName, setNewRestStubName] = useState(initial?.name ?? "");
	const [newRestStubPath, setNewRestStubPath] = useState(initial?.path ?? "");
	const [newRestStubResponseBody, setNewRestStubResponseBody] = useState("");
	const [responseType, setResponseType] = useState("json");
	const [method, setMethod] = useState(initial?.method ?? "GET");
	const [status, setStatus] = useState(initial?.status ?? 200);
	const [headers, setHeaders] = useState("{}");
	const [delayMs, setDelayMs] = useState(0);
	const [distribution, setDistribution] = useState<DelayDistribution>();
	const [rateLimit, setRateLimit] = useState("");
	const [fault, setFault] = useState("");
	const [chunks, setChunks] = useState<ChunkedDelay>();
	const [proxy, setProxy] = useState(() => readProxyDraft());
	const isProxy = responseType === "proxy";
	const isCopy = responseType === "mountebank";
	const isFile = responseType === "file-template";
	const [files, setFiles] = useState(() => readFileDraft());
	const [copy, setCopy] = useState(() => readCopyDraft());

	const navigate = useNavigate();

	const queryClient = useQueryClient();

	const { mutate: createRestStub, isPending: isCreating } = useMutation({
		mutationKey: ["createRestStub"],
		mutationFn: async () => {
			try {
				const res = await apiClient({
					url: BASE_URL + `/projects/` + ProjectId + `/stub`, 
					method: 'POST',
					data: JSON.stringify({ ...writeUrlMatch(urlMode, newRestStubPath, conditions), priority, name: newRestStubName, method, type: responseType, response_body: isProxy ? serializeProxy(proxy) : isCopy ? serializeCopy(copy) : isFile ? serializeFiles(files) : fault && responseType === "json" && !newRestStubResponseBody.trim() ? "{}" : newRestStubResponseBody, response_status: isProxy ? 200 : status, response_headers: headers, response_sequence: "[]", query_params: "{}", response_delay_ms: distribution ? 0 : delayMs, delay_distribution: distribution, chunked_delay: chunks, fault: isProxy ? "" : fault, rate_limit_name: rateLimit || null }),
				});

				setNewRestStubName("");
				setNewRestStubPath("");
				setNewRestStubResponseBody("");
				setFiles(readFileDraft());
				setCopy(readCopyDraft());
				setProxy(readProxyDraft());
				setHeaders("{}");
				navigate({
					to: '/project/$projectId/rest/stubs/$stubId',
					params: { projectId: ProjectId, stubId: res.data.id },
				})
				return res;
			} catch (error: any) {
				if (error.response?.status === 400 && typeof error.response.data === "string") throw new Error(error.response.data.trim());
				throw error;
			}
		},
		onSuccess: () => {
			queryClient.invalidateQueries({ queryKey: ["getRestStubs"] });
		},
		onError: (error: any) => {
			alert(error.message);
		},
	});

	return (
		<form onSubmit={(event) => { event.preventDefault(); createRestStub(); }} className="stub-form">
			<section className="endpoint-editor" aria-label="New REST stub" tabIndex={0}>
			<Stack gap={2}>
				<h2 className="stub-details-title">New REST stub</h2>
				<Text>
					Name
				</Text>
				<Input
					type='text'
					placeholder="Example: Get customer profile"
					aria-label="Stub name"
					value={newRestStubName}
					onChange={(e) => setNewRestStubName(e.target.value)}
					// ref={(input) => input && input.focus()}
				/>
				<StubDescription value={conditions} onChange={setConditions} />
				<StubSectionHeading section="Request" />
				<div className="stub-url-row">
				<Select value={method} onChange={(e) => setMethod(e.target.value)} aria-label="HTTP method">
					{stubMethods.map((value) => <option key={value} value={value}>{value}</option>)}
				</Select>
				<Input
					type='text'
					placeholder="/api/v1/customers/{id}"
					aria-label="Request path"
					value={newRestStubPath}
					onChange={(e) => setNewRestStubPath(e.target.value)}
					// ref={(input) => input && input.focus()}
				/>
				</div>
				<details className="request-advanced" open>
				<summary>Advanced</summary>
				<div className="request-options">
				<UrlMatchMode mode={urlMode} onChange={setUrlMode} />
				<label>Priority (1 is highest)
				    <Input type="number" required min={1} max={2147483647} value={priority} onChange={(e) => setPriority(Number(e.target.value))} />
				</label>
				</div>
				<MatcherFields value={conditions} onChange={setConditions} template={urlMode === "pathTemplate"} />
				<RequestConditions value={conditions} onChange={setConditions} />
				<ClientIPField conditions={conditions} onChange={setConditions} />
				<CSVBindingFields project={ProjectId} conditions={conditions} onChange={setConditions} />
				</details>
				<StubSectionHeading section="Response" />
				<ResponseOptions type={responseType} setType={setResponseType} fault={fault} setFault={setFault}
				    headers={headers} setHeaders={setHeaders} busy={files.busy} />
				{!isProxy && !(isCopy && copy.statusCode) && <>
					<Text>Status code</Text>
					<Input aria-label="Status code" type="number" min={100} max={599} value={status} onChange={(e) => setStatus(Number(e.target.value))} />
				</>}
				<ResponseHeaderRows value={headers} onChange={setHeaders} />
				<CodeField label="Response headers" hint="JSON object" value={headers} onChange={setHeaders} placeholder='{"X-Request-Id":"abc123"}' />
				<label htmlFor="new-stub-response-type">Response type</label>
				<Select isDisabled={files.busy} id="new-stub-response-type" value={responseType} onChange={e => setResponseType(e.target.value)}>
					<option value="json">JSON</option>
					<option value="text">Text</option>
					<option value="base64">Base64</option>
					<option value="template">Template</option>
					<option value="file-template">File template</option>
					<option value="proxy">Proxy</option>
					<option value="mountebank">Mountebank copy</option>
				</Select>
				{isFile ? <FileResponseFields draft={files} onChange={setFiles} /> :
					isProxy ? <ProxyResponseFields draft={proxy} onChange={setProxy} /> :
					isCopy ? <MountebankCopyFields project={ProjectId} draft={copy} onChange={setCopy} /> : <CodeField label="Response body" large templates={responseType === "template"}
                    placeholder='{"id":"cust_1042","active":true}' value={newRestStubResponseBody} onChange={setNewRestStubResponseBody} />}
				<RateLimitField project={ProjectId} value={rateLimit} onChange={setRateLimit} />
				<ResponseDelayFields allowFault={!isProxy && !fault} fault={fault} setFault={setFault} fixed={delayMs} setFixed={setDelayMs} distribution={distribution} setDistribution={setDistribution} chunks={chunks} setChunks={setChunks} />
				<WebhookFields conditions={conditions} onChange={setConditions} />
			</Stack>
			</section>
			<div className="endpoint-actions editor-actions">
				<Button
					mx={2}
					type='submit'
					isDisabled={isCreating || (isFile && !!fileProblem(files))}
					aria-label="Create stub"
					_active={{
						transform: "scale(.97)",
					}}
				>
					{isCreating ? <Spinner size={"xs"} /> : <IoMdAdd size={18} />} Create stub
				</Button>
				<button type="button" disabled={isCreating} onClick={() => navigate({
					to: '/project/$projectId/rest/stubs', params: {projectId: ProjectId},
				})}>Cancel</button>
			</div>
		</form>
	);
};
export default RestStubForm;
