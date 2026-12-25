import { ChakraProvider } from "@chakra-ui/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { readProxyDraft, serializeProxy } from "./ProxyResponseFields";
import RestStubForm from "./RestStubForm";
import RestStubFullForm from "./RestStubFullForm";

const {request, navigate} = vi.hoisted(() => ({request: vi.fn(), navigate: vi.fn()}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@tanstack/react-router", () => ({useNavigate: () => navigate}));
vi.mock("@uiw/react-codemirror", () => ({useCodeMirror: () => ({setContainer: vi.fn()})}));
vi.mock("./CSVBindingFields", () => ({default: () => null}));
vi.mock("./RateLimitsPanel", () => ({RateLimitField: () => null}));
vi.mock("./ExpressionMatcherField", () => ({default: () => null}));
vi.mock("./WebhookFields", () => ({default: () => null}));

afterEach(() => {
    cleanup();
    vi.resetAllMocks();
    vi.unstubAllGlobals();
});

const config = {
    proxyBaseUrl: "https://stock.example.org/v2",
    proxyUrlPrefixToRemove: "/shop",
    additionalProxyRequestHeaders: {"X-Store": "{{request.query.store}}"},
    removeProxyRequestHeaders: ["X-Private", "X-Internal"],
    templated: true, rewriteOriginHostname: true,
};

function renderForm(edit = false) {
    const client = new QueryClient({defaultOptions: {queries: {retry: false, gcTime: 0}}});
    render(<ChakraProvider><QueryClientProvider client={client}>
        {edit ? <RestStubFullForm ProjectId="7" StubId="3" restStubs={[]} setRestStubs={vi.fn()} /> : <RestStubForm ProjectId="7" />}
    </QueryClientProvider></ChakraProvider>);
    return client;
}

function change(label: string | RegExp, value: string) {
    fireEvent.change(screen.getByLabelText(label), {target: {value}});
}

it("creates a proxy without submitting the regular response or its fault", async () => {
    request.mockResolvedValue({data: {id: 3}});
    renderForm();
    change("Stub name", "Stock");
    change("Request path", "/shop/items");
    change("Response body", "local draft");
    change("Status code", "404");
    change(/Network fault/, "EMPTY_RESPONSE");
    change("Response type", "proxy");
    expect(screen.queryByLabelText("Status code")).toBeNull();
    expect(screen.queryByLabelText(/Network fault/)).toBeNull();
    expect(screen.queryByLabelText("Response body")).toBeNull();
    change("Proxy base URL", config.proxyBaseUrl);
    change("Path prefix to remove", "/shop");
    change("Request headers to remove", "X-Private, X-Internal, ");
    fireEvent.click(screen.getByText("Add request header"));
    change("Header name 1", "X-Store");
    change("Header value 1", "{{request.query.store}}");
    fireEvent.click(screen.getByLabelText(/Use templates/));
    fireEvent.click(screen.getByLabelText(/Rewrite upstream/));
    change("Response type", "json");
    expect(screen.getByDisplayValue("local draft")).toBeTruthy();
    change("Response type", "proxy");
    fireEvent.click(screen.getByLabelText("Create stub"));
    await waitFor(() => expect(navigate).toHaveBeenCalledTimes(1));
    const [post] = request.mock.calls[0];
    expect(post).toMatchObject({method: "POST", url: "/api/v1/projects/7/stub"});
    const stub = JSON.parse(post.data);
    expect(stub).toMatchObject({type: "proxy", response_status: 200, fault: "", path: "/shop/items"});
    expect(JSON.parse(stub.response_body)).toEqual(config);
});

function loadProxy() {
    request.mockResolvedValueOnce({data: {id: 3, name: "Stock", method: "GET", path: "/shop/items",
        type: "proxy", response_body: JSON.stringify(config), response_delay_ms: 50, priority: 2}});
    request.mockImplementation(({data}) => Promise.resolve({data: {...JSON.parse(data), id: 3}}));
    return renderForm(true);
}

it("offers only supported response types when editing a stub", async () => {
    loadProxy();
    await screen.findByDisplayValue(config.proxyBaseUrl);
    const types = screen.getAllByRole("radio").map(input => (input as HTMLInputElement).value);
    expect(types.sort()).toEqual(["base64", "file-template", "json", "mountebank", "proxy", "template", "text"]);
});

it("edits a saved proxy and keeps its other options and cached detail", async () => {
    const client = loadProxy();
    await screen.findByDisplayValue(config.proxyBaseUrl);
    expect((screen.getByLabelText(/Rewrite upstream/) as HTMLInputElement).checked).toBe(true);
    change("Path prefix to remove", "/shop/items");
    fireEvent.click(screen.getByLabelText("Remove header 1"));
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    const [put] = request.mock.calls[1];
    expect(put).toMatchObject({method: "PUT", url: "/api/v1/projects/7/stub/3"});
    const stub = JSON.parse(put.data);
    expect(stub).toMatchObject({type: "proxy", priority: 2, response_delay_ms: 50});
    const expected = {...config, proxyUrlPrefixToRemove: "/shop/items", additionalProxyRequestHeaders: undefined};
    expect(JSON.parse(stub.response_body)).toEqual(expected);
    await waitFor(() => expect(client.getQueryData(["getStubById", "7", "3"])).toMatchObject(stub));
});

it("does not put proxy configuration into the response when switching to text", async () => {
    loadProxy();
    await screen.findByDisplayValue(config.proxyBaseUrl);
    fireEvent.click(screen.getByLabelText("text"));
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    expect(JSON.parse(request.mock.calls[1][0].data)).toMatchObject({type: "text", response_body: ""});
});

it("reports project permission errors and keeps the draft for correction", async () => {
    const alert = vi.fn();
    vi.stubGlobal("alert", alert);
    request.mockRejectedValue({response: {status: 400, data: "proxyBaseUrl is not allowed for this project\n"}});
    renderForm();
    change("Response type", "proxy");
    change("Proxy base URL", config.proxyBaseUrl);
    fireEvent.click(screen.getByLabelText("Create stub"));
    await waitFor(() => expect(alert).toHaveBeenCalledWith("proxyBaseUrl is not allowed for this project"));
    expect(screen.getByDisplayValue(config.proxyBaseUrl)).toBeTruthy();
    expect(navigate).not.toHaveBeenCalled();
});

it("rejects duplicate header names before converting rows to an object", () => {
    const draft = readProxyDraft(JSON.stringify(config));
    draft.headers.push({name: "x-store ", value: "other"});
    expect(() => serializeProxy(draft)).toThrow(/unique/);
});
