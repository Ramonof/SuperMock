import { stubMethods } from "@/utils/httpMethods";
import FileResponseFields, { fileProblem, readFileDraft, serializeFiles } from "./FileResponseFields";
import StubSectionHeading from "./StubSectionHeading";
import MountebankCopyFields, { readCopyDraft, serializeCopy } from "./MountebankCopyFields";
import ProxyResponseFields, { readProxyDraft, serializeProxy } from "./ProxyResponseFields";
import ClientIPField from "./ClientIPField";
import ExpressionMatcherField from "./ExpressionMatcherField";
import WebhookFields from "./WebhookFields";
import { RateLimitField } from "./RateLimitsPanel";
import ResponseDelayFields, { type DelayDistribution, type ChunkedDelay } from "./ResponseDelayFields";
import { UrlMatchMode, readUrlMatch, writeUrlMatch, type UrlMode } from "./UrlMatchMode";
import CSVBindingFields from "./CSVBindingFields";
import { BASE_URL } from "@/main";
import { Input, Button, Spinner, Stack, Text, HStack, Select, Radio, RadioGroup, useColorModeValue, useColorMode, Textarea } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { IoMdAdd } from "react-icons/io";
import type { RestStub } from "./RestStubList";
import apiClient from "@/utils/request";
import {json} from "@codemirror/lang-json"
import {javascript} from "@codemirror/lang-javascript"
import { useCodeMirror } from '@uiw/react-codemirror';
import React from "react";

const extensionsJson = [json(), javascript()];
const extensionsJs = [javascript()];

const RestStubFullForm = ({ ProjectId, StubId, restStubs, setRestStubs }: { ProjectId: string, StubId: string, restStubs: RestStub[], setRestStubs: React.Dispatch<React.SetStateAction<RestStub[]>> }) => {
    const color = useColorModeValue("gray.800", "yellow.100")
    const { colorMode } = useColorMode();
    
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

    const [extensions, setExtensions] = useState(extensionsJson)

    const onTypeChange = React.useCallback((val: React.SetStateAction<string>) => {
        setNewRestStubType(val)
        if (val === "json") {
            setExtensions(extensionsJson)
        } else {
            setExtensions(extensionsJs)
        }
    }, []);

    const onChange = React.useCallback((val: string) => {
        setNewRestStubResponseBody(val)
    }, []);

    const editor = useRef(null);
    const { setContainer } = useCodeMirror({
        container: editor.current,
        extensions,
        value: newRestStubResponseBody,
        onChange: onChange,
        height: "200px",
        theme: colorMode === "light" ? "light" : "dark"
    });

    useEffect(() => {
        if (editor.current) {
            setContainer(editor.current);
        }
    }, [editor.current]);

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
        setNewRestStubResponseBody(stub.type === "file-template" || stub.type === "proxy" || stub.type === "mountebank" ? "" : stub.response_body);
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
        setExtensions(stub.type === "json" ? extensionsJson : extensionsJs);
    }, [ProjectId, StubId, stub]);

    const { mutate: updateRestStub, isPending: isCreating } = useMutation({
        mutationKey: ["updateRestStub"],
        mutationFn: async () => {
            try {
                const res = await apiClient({
					url: BASE_URL + "/projects/" + ProjectId + "/stub/" + StubId, 
					method: 'PUT',
                    headers: {
                        "Content-Type": "application/json",
                    },
                    data: JSON.stringify({ ...writeUrlMatch(urlMode, newRestStubPath, conditions), priority, name: newRestStubName, method: newRestStubMethod, type: newRestStubType, response_body: isProxy ? serializeProxy(proxy) : isCopy ? serializeCopy(copy) : isFile ? serializeFiles(files) : newRestStubResponseBody, response_status: isProxy ? 200 : responseStatus, response_headers: responseHeaders, response_sequence: responseSequence, query_params: queryParams, response_delay_ms: distribution ? 0 : responseDelayMs, delay_distribution: distribution, chunked_delay: chunks, fault: isProxy ? "" : fault, rate_limit_name: rateLimit || null }),
				});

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

    return (
        <form onSubmit={(event) => { event.preventDefault(); updateRestStub(); }} className="stub-form">
            <Stack gap={2}>
                {isLoading && <Spinner size="sm" />}
                <StubSectionHeading section="Request" />
                <Text color={color}>
                    Name
                </Text>
                <Input
                    type='text'
                    value={newRestStubName}
                    onChange={(e) => setNewRestStubName(e.target.value)}
                    // ref={(input) => input && input.focus()}
                    textFillColor={color}
                />
                <Text color={color}>
                    Request path
                </Text>
                <UrlMatchMode mode={urlMode} onChange={setUrlMode} />
                <HStack>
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
                <label>Request conditions (pathParameters, queryParameters, formParameters, headers, cookies, clientIp, bodyPatterns, multipartPatterns, graphqlQuery, scenario, stateMatchers, stateOperations including SET_VARIABLE)
                    <Textarea value={conditions} onChange={(e) => setConditions(e.target.value)} placeholder='{"headers":{"X-Mode":{"equalTo":"preview"}}}' />
                </label>
                <ClientIPField conditions={conditions} onChange={setConditions} />
                <CSVBindingFields project={ProjectId} conditions={conditions} onChange={setConditions} />
                <label>Priority (1 is highest)
                    <Input type="number" required min={1} max={2147483647} value={priority} onChange={(e) => setPriority(Number(e.target.value))} />
                </label>
                <Text color={color}>Query match (JSON key/value pairs; empty object matches any query)</Text>
                <Textarea value={queryParams} onChange={(e) => setQueryParams(e.target.value)} placeholder='{"page":"1"}' />
                <ExpressionMatcherField conditions={conditions} onChange={setConditions} />
                <StubSectionHeading section="Response" />
                {!isProxy && !(isCopy && copy.statusCode) && <>
                    <Text color={color}>Status code</Text>
                    <Input aria-label="Status code" type="number" min={100} max={599} value={responseStatus} onChange={(e) => setResponseStatus(Number(e.target.value))} />
                </>}
                <RateLimitField project={ProjectId} value={rateLimit} onChange={setRateLimit} />
                <ResponseDelayFields allowFault={!isProxy} fault={fault} setFault={setFault} fixed={responseDelayMs} setFixed={setResponseDelayMs} distribution={distribution} setDistribution={setDistribution} chunks={chunks} setChunks={setChunks} />
                <Text color={color}>Response headers (JSON object)</Text>
                <Textarea value={responseHeaders} onChange={(e) => setResponseHeaders(e.target.value)} placeholder='{"X-Request-Id":"abc123"}' />
                <Text color={color}>Response sequence (JSON array; cycles in order)</Text>
                {isCopy && responseSequence.trim() !== "[]" && <Text fontSize="sm">Steps with their own response body override the copy rules below. Edit these steps in the sequence.</Text>}
                <Textarea value={responseSequence} onChange={(e) => setResponseSequence(e.target.value)} placeholder='[{"response_status":200,"response_body":"{\\"step\\":1}"},{"response_status":500,"response_body":"{\\"step\\":2}"}]' />
                <Text color={color}>Response type</Text>
                <RadioGroup isDisabled={files.busy} onChange={onTypeChange} value={newRestStubType}>
                    <Stack direction='row' wrap='wrap'>
                        <Radio value='json' textColor={color} colorScheme='green'>
                            <Text color={color}>json</Text>
                        </Radio>
                        <Radio textColor={color} value='javascript' colorScheme='red'>
                            <Text color={color}>javascript</Text>
                        </Radio>
                        <Radio textColor={color} value='goroovy' colorScheme='green'>
                            <Text color={color}>goroovy</Text>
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
                <div ref={editor} hidden={isProxy || isCopy || isFile} />
                <WebhookFields conditions={conditions} onChange={setConditions} />
                <Button
                    mx={2}
                    type='submit'
                    isDisabled={isFile && !!fileProblem(files)}
                    _active={{
                        transform: "scale(.97)",
                    }}
                >
                    {isCreating ? <Spinner size={"xs"} /> : <IoMdAdd size={30} />} Save
                </Button>
            </Stack>
        </form>
    );
};
export default RestStubFullForm;
