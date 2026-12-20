import { ChakraProvider } from "@chakra-ui/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import RestStubForm from "./RestStubForm";
import RestStubFullForm from "./RestStubFullForm";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@tanstack/react-router", () => ({useNavigate: () => vi.fn()}));
vi.mock("@uiw/react-codemirror", () => ({useCodeMirror: () => ({setContainer: vi.fn()})}));
vi.mock("./CSVBindingFields", () => ({default: () => null}));
vi.mock("./RateLimitsPanel", () => ({RateLimitField: () => null}));
vi.mock("./WebhookFields", () => ({default: () => null}));
afterEach(() => {cleanup(); request.mockReset();});

const headers = {"X-Version": {equalTo:"1"}};
function form(conditions?: object) {
    if (conditions) request.mockResolvedValueOnce({data: {id: 3, name: "Staff", method: "GET", path: "/staff",
        type: "json", response_body:"{}", request_conditions: conditions}});
    request.mockImplementation(({data}) => Promise.resolve({data: {...JSON.parse(data), id: 3}}));
    const client = new QueryClient({defaultOptions: {queries: {retry: false, gcTime: 0}}});
    render(<ChakraProvider><QueryClientProvider client={client}>
        {conditions ? <RestStubFullForm ProjectId="7" StubId="3" restStubs={[]} setRestStubs={vi.fn()} /> : <RestStubForm ProjectId="7" />}
    </QueryClientProvider></ChakraProvider>);
}

function change(label: string | RegExp, value: string) {
    fireEvent.change(screen.getByLabelText(label), {target: {value}});
}

it("submits a client IP expression alongside manually entered headers", async () => {
    form();
    change("Stub name", "Staff");
    change("Request path", "/staff");
    change("Response body", "{}");
    change(/^Request conditions/, JSON.stringify({headers}));
    change("Client IP match", "matches");
    expect((screen.getByLabelText("Client IP pattern") as HTMLInputElement).required).toBe(true);
    change("Client IP pattern", "2001:db8:.*");
    fireEvent.click(screen.getByLabelText("Create stub"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    expect(JSON.parse(request.mock.calls[0][0].data).request_conditions).toEqual({headers, clientIp:{matches:"2001:db8:.*"}});
});

it("loads and removes a saved address without removing other conditions", async () => {
    form({headers, clientIp:{equalTo:"192.0.2.7"}});
    await screen.findByDisplayValue("192.0.2.7");
    const response = screen.getByText("Response");
    expect(screen.getByLabelText("Client IP match").compareDocumentPosition(response) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    change("Client IP match", "");
    expect(screen.queryByLabelText("Client IP address")).toBeNull();
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    expect(JSON.parse(request.mock.calls[1][0].data).request_conditions).toEqual({headers});
});

it("leaves compound rules and incomplete JSON in the text editor", async () => {
    const conditions = {clientIp:{or:[{equalTo:"::1"},{equalTo:"127.0.0.1"}]}};
    form(conditions);
    await screen.findByText(/Edit the client IP rule in Request conditions/);
    expect(screen.queryByLabelText("Client IP match")).toBeNull();
    const editor = screen.getByLabelText(/^Request conditions/) as HTMLTextAreaElement;
    expect(JSON.parse(editor.value)).toEqual(conditions);
    change(/^Request conditions/, '{"clientIp":');
    expect(editor.value).toBe('{"clientIp":');
    expect((screen.getByLabelText("Client IP match") as HTMLSelectElement).disabled).toBe(true);
    change(/^Request conditions/, '{"clientIp":{"equalTo":"::1"}}');
    expect((screen.getByLabelText("Client IP address") as HTMLInputElement).value).toBe("::1");
});
