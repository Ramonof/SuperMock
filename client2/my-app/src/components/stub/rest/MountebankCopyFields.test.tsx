import { ChakraProvider } from "@chakra-ui/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import RestStubForm from "./RestStubForm";
import RestStubFullForm from "./RestStubFullForm";

const {request, navigate} = vi.hoisted(() => ({request: vi.fn(), navigate: vi.fn()}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@tanstack/react-router", () => ({useNavigate: () => navigate}));
vi.mock("@uiw/react-codemirror", () => ({useCodeMirror: () => ({setContainer: vi.fn()})}));
vi.mock("./csvSourceCatalog", () => ({ useCSVSourceCatalog: () => ({ local: { data: [{name:"stock.csv"}] } }) }));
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
    type: "text", body: "BOOK[1] SKU", statusCode: "CODE",
    copy: [
        {from: "body", into: "BOOK", using: {method: "xpath", selector: "//b:Title", ns: {b: "urn:books"}}},
        {from: {headers: "X-ID"}, into: "SKU", using: {method: "regex", selector: "[a-z]+", options: {ignoreCase: true}}},
        {from: "path", into: "CODE", using: {method: "regex", selector: "[0-9]+"}},
    ],
};

function form(edit = false, response_sequence = "[]", initial: unknown = config) {
    const client = new QueryClient({defaultOptions:{queries:{retry:false, gcTime:0}}});
    if (edit) request.mockResolvedValueOnce({data: {id:3, path:"/books", method:"GET", name:"Books", type:"mountebank", response_sequence, response_body:JSON.stringify(initial)}});
    request.mockImplementation(({data}) => Promise.resolve({data: {...JSON.parse(data),id:3}}));
    render(<ChakraProvider><QueryClientProvider client={client}>
        {edit ? <RestStubFullForm ProjectId="7" StubId="3" restStubs={[]} setRestStubs={vi.fn()} /> : <RestStubForm ProjectId="7" />}
    </QueryClientProvider></ChakraProvider>);
}

function change(label:string, value:string) {
    fireEvent.change(screen.getByLabelText(label), {target:{value}});
}

it("creates a copy response and keeps the ordinary body draft separate", async () => {
    form();
    change("Stub name","Book");
    change("Request path","/books");
    change("Response body","regular");
    change("Response type","mountebank");
    change("Copy response body","TITLE");
    change("Token 1","TITLE");
    change("Source 1","body");
    change("Selector method 1","jsonpath");
    change("Selector 1","$.title");
    change("Response type","json");
    expect(screen.getByDisplayValue("regular")).toBeTruthy();
    change("Response type","mountebank");
    fireEvent.click(screen.getByLabelText("Create stub"));
    await waitFor(()=>expect(navigate).toHaveBeenCalledOnce());
    const stub=JSON.parse(request.mock.calls[0][0].data);
    expect(stub.type).toBe("mountebank");
    expect(JSON.parse(stub.response_body)).toEqual({type:"text",body:"TITLE",copy:[{from:"body",into:"TITLE",using:{method:"jsonpath",selector:"$.title"}}]});
});

it("keeps namespaces, flags, named fields and status while moving rules", async () => {
    const sequence = JSON.stringify([{type:"mountebank", response_body:JSON.stringify(config)}, {type:"text", response_body:"done"}]);
    form(true, sequence);
    await screen.findByDisplayValue("//b:Title");
    fireEvent.click(screen.getByLabelText("Move rule 2 up"));
    fireEvent.click(screen.getByText("Add copy rule"));
    fireEvent.click(screen.getByLabelText("Remove rule 4"));
    fireEvent.click(screen.getByText("Save"));
    await waitFor(()=>expect(request).toHaveBeenCalledTimes(2));
    const saved=JSON.parse(request.mock.calls[1][0].data);
    expect(saved.response_sequence).toBe(sequence);
    expect(JSON.parse(saved.response_body)).toEqual({...config,copy:[config.copy[1],config.copy[0],config.copy[2]]});
});

it("keeps the configuration out of a plain text response", async () => {
    form(true);
    await screen.findByDisplayValue("//b:Title");
    fireEvent.click(screen.getByLabelText("text"));
    fireEvent.click(screen.getByText("Save"));
    await waitFor(()=>expect(request).toHaveBeenCalledTimes(2));
    expect(JSON.parse(request.mock.calls[1][0].data)).toMatchObject({type:"text",response_body:""});
});

it("reports invalid namespace bindings before sending the request", async () => {
    const alert=vi.fn();
    vi.stubGlobal("alert",alert);
    form(true);
    await screen.findByDisplayValue("//b:Title");
    change("Namespaces 1","[]");
    fireEvent.click(screen.getByText("Save"));
    await waitFor(()=>expect(alert).toHaveBeenCalledWith(expect.stringMatching(/namespace/i)));
    expect(request).toHaveBeenCalledOnce();
});

it("creates a lookup with a case-sensitive CSV key and a capture index", async () => {
    form();
    change("Stub name", "Stock");
    change("Request path", "/books");
    change("Response type", "mountebank");
    change("Copy response body", "ROW[Name]");
    change("Token 1", "ROW");
    change("Source 1", "path");
    change("Selector method 1", "regex");
    change("Selector 1", "/(.*)");
    change("Behavior 1", "lookup");
    expect(screen.getByRole("option", {name: "stock.csv", hidden: true})).toBeDefined();
    change("CSV source 1", "stock.csv");
    change("Key column 1", "BookID");
    change("Key index 1", "1");
    fireEvent.click(screen.getByLabelText("Create stub"));
    await waitFor(() => expect(navigate).toHaveBeenCalledOnce());
    const response = JSON.parse(JSON.parse(request.mock.calls[0][0].data).response_body);
    expect(response.copy[0]).toEqual({from:"path", into:"ROW", using:{method:"regex", selector:"/(.*)"},
        lookup:{source:"stock.csv", keyColumn:"BookID", index:1}});
});

it("preserves imported lookup rules and zero index while reordering", async () => {
    const rule = {...config.copy[1], lookup:{source:"missing.csv", keyColumn:"Item"}};
    form(true, "[]", {...config, copy:[config.copy[0], rule, config.copy[2]]});
    await screen.findByDisplayValue("missing.csv");
    expect(screen.getByLabelText("Key index 2")).toHaveProperty("value", "0");
    fireEvent.click(screen.getByLabelText("Move rule 2 up"));
    change("Key column 1", "SKU");
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    const response = JSON.parse(JSON.parse(request.mock.calls[1][0].data).response_body);
    expect(response.copy).toEqual([{...rule,lookup:{source:"missing.csv",keyColumn:"SKU"}}, config.copy[0], config.copy[2]]);
});

it("rejects filesystem paths and invalid key indexes before saving", async () => {
    const alert=vi.fn();
    vi.stubGlobal("alert",alert);
    form(true);
    await screen.findByDisplayValue("//b:Title");
    change("Behavior 1", "lookup");
    change("CSV source 1", "../stock.csv");
    change("Key column 1", "ID");
    fireEvent.click(screen.getByText("Save"));
    await waitFor(()=>expect(alert).toHaveBeenCalledWith(expect.stringMatching(/CSV source/i)));
    change("CSV source 1", "stock.csv");
    change("Key index 1", "-1");
    fireEvent.click(screen.getByText("Save"));
    await waitFor(()=>expect(alert).toHaveBeenCalledWith(expect.stringMatching(/index/i)));
    expect(request).toHaveBeenCalledOnce();
});

it("stores socket fields without a named field selector", async () => {
    form(true);
    await screen.findByDisplayValue("//b:Title");
    change("Source 2", "ip");
    change("Source 3", "requestFrom");
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    const response = JSON.parse(JSON.parse(request.mock.calls[1][0].data).response_body);
    expect(response.copy[1].from).toBe("ip");
    expect(response.copy[2].from).toBe("requestFrom");
});
