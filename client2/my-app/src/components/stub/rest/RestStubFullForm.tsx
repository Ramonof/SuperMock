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
import getColor from "@/utils/color";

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
        setNewRestStubResponseBody(stub.response_body);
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
                    data: JSON.stringify({ ...writeUrlMatch(urlMode, newRestStubPath, conditions), priority, name: newRestStubName, method: newRestStubMethod, type: newRestStubType, response_body: newRestStubResponseBody, response_status: responseStatus, response_headers: responseHeaders, response_sequence: responseSequence, query_params: queryParams, response_delay_ms: distribution ? 0 : responseDelayMs, delay_distribution: distribution, chunked_delay: chunks, fault, rate_limit_name: rateLimit || null }),
				});

                setRestStubs(restStubs.map(item => (item.id == res.data.id ? res.data : item)));
                
                return res;
            } catch (error: any) {
                throw new Error(error);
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
                <Text color={getColor()}  fontSize='xl'>
                    Request
                </Text>
                <Text color={getColor()}>
                    Name
                </Text>
                <Input
                    type='text'
                    value={newRestStubName}
                    onChange={(e) => setNewRestStubName(e.target.value)}
                    // ref={(input) => input && input.focus()}
                    textFillColor={getColor()}
                />
                <Text color={getColor()}>
                    Request path
                </Text>
                <UrlMatchMode mode={urlMode} onChange={setUrlMode} />
                <HStack>
                    <Select value={newRestStubMethod} onChange={(e) => setNewRestStubMethod(e.target.value)} color={getColor()} width={'fit-content'}>
                        <option value='ANY'>ANY</option>
                        <option value='GET'>GET</option>
                        <option value='POST'>POST</option>
                        <option value='PUT'>PUT</option>
                        <option value='PATCH'>PATCH</option>
                        <option value='DELETE'>DELETE</option>
                        <option value='HEAD'>HEAD</option>
                        <option value='OPTIONS'>OPTIONS</option>
                    </Select>
                    <Input
                        type='text'
                        aria-label="Request path"
                        value={newRestStubPath}
                        onChange={(e) => setNewRestStubPath(e.target.value)}
                        // ref={(input) => input && input.focus()}
                        textFillColor={getColor()}
                    />
                </HStack>
                <Text color={getColor()}  fontSize='xl'>
                    Response
                </Text>
                <label>Request conditions (pathParameters, queryParameters, formParameters, headers, cookies, bodyPatterns, multipartPatterns, graphqlQuery, scenario, stateMatchers, stateOperations including SET_VARIABLE)
                    <Textarea value={conditions} onChange={(e) => setConditions(e.target.value)} placeholder='{"headers":{"X-Mode":{"equalTo":"preview"}}}' />
                </label>
                <CSVBindingFields project={ProjectId} conditions={conditions} onChange={setConditions} />
                <label>Priority (1 is highest)
                    <Input type="number" required min={1} max={2147483647} value={priority} onChange={(e) => setPriority(Number(e.target.value))} />
                </label>
                <Text color={getColor()}>Status code</Text>
                <Input type="number" min={100} max={599} value={responseStatus} onChange={(e) => setResponseStatus(Number(e.target.value))} />
                <RateLimitField project={ProjectId} value={rateLimit} onChange={setRateLimit} />
                <ResponseDelayFields fault={fault} setFault={setFault} fixed={responseDelayMs} setFixed={setResponseDelayMs} distribution={distribution} setDistribution={setDistribution} chunks={chunks} setChunks={setChunks} />
                <Text color={getColor()}>Response headers (JSON object)</Text>
                <Textarea value={responseHeaders} onChange={(e) => setResponseHeaders(e.target.value)} placeholder='{"X-Request-Id":"abc123"}' />
                <Text color={getColor()}>Response sequence (JSON array; cycles in order)</Text>
                <Textarea value={responseSequence} onChange={(e) => setResponseSequence(e.target.value)} placeholder='[{"response_status":200,"response_body":"{\\"step\\":1}"},{"response_status":500,"response_body":"{\\"step\\":2}"}]' />
                <Text color={getColor()}>Query match (JSON key/value pairs; empty object matches any query)</Text>
                <Textarea value={queryParams} onChange={(e) => setQueryParams(e.target.value)} placeholder='{"page":"1"}' />
                <Text color={getColor()} >Body</Text>
                <RadioGroup onChange={onTypeChange} value={newRestStubType}>
                    <Stack direction='row'>
                        <Radio value='json' textColor={getColor()} colorScheme='green'>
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
                    </Stack>
                </RadioGroup>
                {newRestStubType === "template" && <Text fontSize="sm">Use {'{{request.method}}'}, {'{{request.path.[0]}}'} or {'{{request.query.name}}'}. Triple braces insert the raw value.</Text>}
                {/* <CodeMirror value={newRestStubResponseBody} height="200px" extensions={[json(), linter(jsonParseLinter()), javascript()]} onChange={onChange} /> */}
                <div ref={editor} />
                <ExpressionMatcherField conditions={conditions} onChange={setConditions} />
                <WebhookFields conditions={conditions} onChange={setConditions} />
                <Button
                    mx={2}
                    type='submit'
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
