import ResponseOptions, { ResponseHeaderRows } from "./ResponseOptions";
import { Help } from './WorkspaceHelp'
import ResponseCode from "./ResponseCode";
import { CodeField, RequestConditions } from "./CodeField";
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
import { UrlMatchMode, readUrlMatch, writeUrlMatch, type UrlMode } from "./UrlMatchMode";
import CSVBindingFields from "./CSVBindingFields";
import { BASE_URL } from "@/main";
import { Input, Button, Spinner, Stack, Text, HStack, Select, Radio, RadioGroup, useColorModeValue } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from "react";
import { LuCopy, LuTrash2, LuSave, LuX } from "react-icons/lu";
import type { RestStub } from "./RestStubList";
import apiClient from "@/utils/request";


const RestStubFullForm = ({ ProjectId, StubId, restStubs, setRestStubs, onCancel, onSelect }: { onSelect?: (id?: number) => void, onCancel?: () => void, ProjectId: string, StubId: string, restStubs: RestStub[], setRestStubs: Dispatch<SetStateAction<RestStub[]>> }) => {
    const [cloning, setCloning] = useState(false);
    const editor = useRef<HTMLElement>(null);
    const color = useColorModeValue("gray.800", "yellow.100")
    
    const [urlMode, setUrlMode] = useState<UrlMode>("path");
    const [conditions, setConditions] = useState("{}");
    const [priority, setPriority] = useState(5);
    const [newRestStubName, setNewRestStubName] = useState("");
    const [newRestStubPath, setNewRestStubPath] = useState("");
    const [newRestStubMethod, setNewRestStubMethod] = useState("");
    const [newRestStubType, setNewRestStubType] = useState("json")
    const [newRestStubResponseBody, setNewRestStubResponseBody] = useState("");
    const [responseStatus, setResponseStatus] = useState(200);
    const [responseHeaders, setResponseHeaders] = useState("{}");
    const [responseSequence, setResponseSequence] = useState("[]");
    const [queryParams, setQueryParams] = useState("{}");
    const [responseDelayMs, setResponseDelayMs] = useState(0);
    const [distribution, setDistribution] = useState<DelayDistribution>();
    const [rateLimit, setRateLimit] = useState("");
    const [fault, setFault] = useState("");
    const [chunks, setChunks] = useState<ChunkedDelay>();
    const [proxy, setProxy] = useState(() => readProxyDraft());
    const isProxy = newRestStubType === "proxy";
    const isCopy = newRestStubType === "mountebank";
    const isFile = newRestStubType === "file-template";
    const [files, setFiles] = useState(() => readFileDraft());
    const [copy, setCopy] = useState(() => readCopyDraft());

    const queryClient = useQueryClient();

    const { data: stub, isLoading } = useQuery<RestStub>({
        queryKey: ["getStubById", ProjectId, StubId],
        queryFn: async () => (await apiClient({ url: BASE_URL + "/projects/" + ProjectId + "/stub/" + StubId })).data,
    });

    const initializedStub = useRef<string | null>(null);
    useEffect(() => {
        const key = ProjectId + "/" + StubId;
        if (!stub || initializedStub.current === key) return;
        initializedStub.current = key;
        setNewRestStubName(stub.name);
        const url = readUrlMatch(stub);
        setNewRestStubPath(url.value);
        setUrlMode(url.mode);
        setNewRestStubMethod(stub.method);
        setProxy(readProxyDraft(stub.type === "proxy" ? stub.response_body : undefined));
        setCopy(readCopyDraft(stub.type === "mountebank" ? stub.response_body : undefined));
        setFiles(readFileDraft(stub.type === "file-template" ? stub.response_body : undefined));
        setNewRestStubResponseBody(stub.type === "file-template" || stub.type === "proxy" || stub.type === "mountebank" ? "" : stub.response_body ?? "");
        setResponseStatus(stub.response_status || 200);
        setResponseHeaders(stub.response_headers || "{}");
        setResponseSequence(stub.response_sequence || "[]");
        setConditions(JSON.stringify(url.conditions, null, 2));
        setQueryParams(stub.query_params || "{}");
        setPriority(stub.priority ?? 5);
        setResponseDelayMs(stub.response_delay_ms || 0);
        setDistribution(stub.delay_distribution);
        setChunks(stub.chunked_delay);
        setFault(stub.fault ?? "");
        setRateLimit(stub.rate_limit_name ?? "");
        setNewRestStubType(stub.type);
    }, [ProjectId, StubId, stub]);

    const collection = BASE_URL + "/projects/" + ProjectId + "/stub";
    const remove = useMutation({
        mutationFn: () => apiClient({url: collection + "/" + StubId, method: "DELETE"}),
        onSuccess: () => {
            void queryClient.invalidateQueries({queryKey: ["getRestStubs", ProjectId]});
            onSelect?.(restStubs.find(item => String(item.id) !== StubId)?.id);
        },
    });
    const { mutate: updateRestStub, isPending: isCreating, isSuccess, reset } = useMutation({
        mutationKey: ["updateRestStub"],
        mutationFn: async () => {
            try {
                const res = await apiClient({
					url: cloning ? collection : collection + "/" + StubId,
                    method: cloning ? 'POST' : 'PUT',
                    headers: {
                        "Content-Type": "application/json",
                    },
                    data: JSON.stringify({ ...writeUrlMatch(urlMode, newRestStubPath, conditions), priority, name: newRestStubName, method: newRestStubMethod, type: newRestStubType, response_body: isProxy ? serializeProxy(proxy) : isCopy ? serializeCopy(copy) : isFile ? serializeFiles(files) : fault && newRestStubType === "json" && !newRestStubResponseBody.trim() ? "{}" : newRestStubResponseBody, response_status: isProxy ? 200 : responseStatus, response_headers: responseHeaders, response_sequence: responseSequence, query_params: queryParams, response_delay_ms: distribution ? 0 : responseDelayMs, delay_distribution: distribution, chunked_delay: chunks, fault: isProxy ? "" : fault, rate_limit_name: rateLimit || null }),
				});

                if (cloning) {
                    onSelect?.(res.data.id);
                    return res;
                }
                queryClient.setQueryData(["getStubById", ProjectId, StubId], res.data);
                setRestStubs(restStubs.map(item => (item.id == res.data.id ? res.data : item)));
                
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

    useEffect(() => {
        if (!isSuccess) return;
        const timer = window.setTimeout(reset, 2500);
        return () => window.clearTimeout(timer);
    }, [isSuccess, reset]);

    return (
        <form onSubmit={(event) => { event.preventDefault(); updateRestStub(); }} className="stub-form" onChange={() => { if (isSuccess) reset(); }}>
            <section ref={editor} className="endpoint-editor" aria-label="Edit response" tabIndex={0}>
                <Stack gap={2}>
                    <h2 className="stub-details-title">{cloning ? 'Clone stub' : <>Stub details <span>#{StubId}</span></>}</h2>
                    {isLoading && <Spinner size="sm" />}
                    <Text color={color}>
                        Name
                    </Text>
                    <Input
                        type='text'
                        aria-label="Stub name"
                        value={newRestStubName}
                        onChange={(e) => setNewRestStubName(e.target.value)}
                        // ref={(input) => input && input.focus()}
                        textFillColor={color}
                    />
                    <StubDescription value={conditions} onChange={setConditions} />
                    <StubSectionHeading section="Request" />
                    <HStack className="stub-url-row">
                        <Select aria-label="HTTP method" value={newRestStubMethod} onChange={(e) => setNewRestStubMethod(e.target.value)} color={color} width={'fit-content'}>
                            {stubMethods.map(method => <option key={method} value={method}>{method}</option>)}
                        </Select>
                        <Input
                            type='text'
                            aria-label="Request path"
                            value={newRestStubPath}
                            onChange={(e) => setNewRestStubPath(e.target.value)}
                            // ref={(input) => input && input.focus()}
                            textFillColor={color}
                        />
                    </HStack>
                    <details className="request-advanced" open>
                        <summary>Advanced <Help topic="matching" /></summary>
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
                        <details className="stub-json-options" open={queryParams.trim() !== "{}" || undefined}>
                            <summary>Exact query JSON</summary>
                            <CodeField label="Query match" value={queryParams} onChange={setQueryParams}
                                hint="Use JSON key/value pairs. An empty object matches any query." placeholder='{"page":"1"}' />
                        </details>
                    </details>
                    <StubSectionHeading section="Response" />
                    <ResponseOptions type={newRestStubType} setType={setNewRestStubType} fault={fault} setFault={setFault}
                        headers={responseHeaders} setHeaders={setResponseHeaders} busy={files.busy} />
                    {!isProxy && !(isCopy && copy.statusCode) && <>
                        <Text color={color}>Status code</Text>
                        <Input aria-label="Status code" type="number" min={100} max={599} value={responseStatus} onChange={(e) => setResponseStatus(Number(e.target.value))} />
                    </>}
                    <ResponseHeaderRows value={responseHeaders} onChange={setResponseHeaders} />
                    <details className="stub-json-options" open={responseSequence.trim() !== "[]" || undefined}>
                        <summary>Headers JSON and response sequence</summary>
                        <CodeField label="Response headers" hint="JSON object" value={responseHeaders} onChange={setResponseHeaders} placeholder='{"X-Request-Id":"abc123"}' />
                        {isCopy && responseSequence.trim() !== "[]" && <Text fontSize="sm">Steps with their own response body override the copy rules below. Edit these steps in the sequence.</Text>}
                        <CodeField label="Response sequence" value={responseSequence} onChange={setResponseSequence}
                            hint="Responses cycle in array order." placeholder='[{"response_status":200},{"response_status":500}]' />
                    </details>
                    <Text color={color}>Response type</Text>
                    <RadioGroup isDisabled={files.busy} onChange={setNewRestStubType} value={newRestStubType}>
                        <Stack className="stub-response-types" direction="row" flexWrap="wrap">
                            <Radio value='json' textColor={color} colorScheme='green'>
                                <Text color={color}>json</Text>
                            </Radio>
                            <Radio textColor={color} value='text' colorScheme='blue'><Text color={color}>text</Text></Radio>
                            <Radio textColor={color} value='base64' colorScheme='purple'><Text color={color}>base64</Text></Radio>
                            <Radio textColor={color} value='template' colorScheme='purple'><Text color={color}>template</Text></Radio>
                            <Radio textColor={color} value="file-template" colorScheme="purple">File template</Radio>
                            <Radio textColor={color} value="proxy" colorScheme="blue">Proxy</Radio>
                            <Radio textColor={color} value="mountebank" colorScheme="blue">Mountebank copy</Radio>
                        </Stack>
                    </RadioGroup>
                    {newRestStubType === "template" && <Text fontSize="sm">Use {'{{request.method}}'}, {'{{request.path.[0]}}'} or {'{{request.query.name}}'}. Triple braces insert the raw value.</Text>}
                    {isProxy && <ProxyResponseFields draft={proxy} onChange={setProxy} />}
                    {isCopy && <MountebankCopyFields project={ProjectId} draft={copy} onChange={setCopy} />}
                    {isFile && <FileResponseFields key={ProjectId + "/" + StubId} draft={files} onChange={setFiles} />}
                    {!isProxy && !isCopy && !isFile &&
                        <ResponseCode type={newRestStubType} value={newRestStubResponseBody} onChange={value => { setNewRestStubResponseBody(value); if (isSuccess) reset(); }} />}
                    <RateLimitField project={ProjectId} value={rateLimit} onChange={setRateLimit} />
                    <ResponseDelayFields allowFault={!isProxy && !fault} fault={fault} setFault={setFault} fixed={responseDelayMs} setFixed={setResponseDelayMs} distribution={distribution} setDistribution={setDistribution} chunks={chunks} setChunks={setChunks} />
                    <WebhookFields conditions={conditions} onChange={setConditions} />
                </Stack>
            </section>
            <div className="endpoint-actions editor-actions">
                <Button type="submit" isDisabled={!stub || remove.isPending || isCreating || (isFile && !!fileProblem(files))}>
                    {isCreating ? <Spinner size="xs" /> : <LuSave />} {cloning ? "Save clone" : "Save"}
                </Button>
                {onSelect && !cloning && <button type="button" disabled={!stub || isCreating || remove.isPending} onClick={() => {
                    reset();
                    setCloning(true);
                    setNewRestStubName(name => name + " (copy)");
                    editor.current?.scrollTo({top: 0});
                    editor.current?.querySelector<HTMLInputElement>('input[aria-label="Stub name"]')?.select();
                }}><LuCopy /> Clone</button>}
                {onCancel && <button type="button" disabled={isCreating || remove.isPending} onClick={onCancel}><LuX /> Cancel</button>}
                {onSelect && !cloning && <button className="delete-current" type="button" disabled={!stub || remove.isPending || isCreating}
                    onClick={() => { if (window.confirm(`Delete "${stub?.name}" and discard edits?`)) remove.mutate(); }}>
                    <LuTrash2 /> Delete
                </button>}
                {remove.isError && <span role="alert">Could not delete this stub.</span>}
                {isSuccess && <span role="status">Saved</span>}
            </div>
        </form>
    );
};
export default RestStubFullForm;
