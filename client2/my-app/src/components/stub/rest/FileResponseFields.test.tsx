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

function form(body?: object) {
    if (body) request.mockResolvedValueOnce({data: {id: 3, name: "Staff", method: "GET", path: "/staff",
        type: "file-template", response_body:JSON.stringify(body)}});
    request.mockImplementation(({data}) => Promise.resolve({data: {...JSON.parse(data), id: 3}}));
    const client = new QueryClient({defaultOptions: {queries: {retry: false, gcTime: 0}}});
    render(<ChakraProvider><QueryClientProvider client={client}>
        {body ? <RestStubFullForm ProjectId="7" StubId="3" restStubs={[]} setRestStubs={vi.fn()} /> : <RestStubForm ProjectId="7" />}
    </QueryClientProvider></ChakraProvider>);
}

function change(label: string | RegExp, value: string) {
    fireEvent.change(screen.getByLabelText(label), {target: {value}});
}


it("creates named UTF-8 response files and catches duplicates before saving", async () => {
    form();
    change("Stub name", "Localized");
    change("Request path", "/doc");
    change("Response type", "file-template");
    change("File path template", "docs/{{request.query.lang}}.txt");
    change("Relative file path", "docs/uk.txt");
    change("File contents", "Вітаю {{request.method}}");
    fireEvent.click(screen.getByText("Add file"));
    change("Relative file path", "docs/uk.txt");
    expect(screen.getByRole("alert").textContent).toMatch(/unique/);
    expect((screen.getByLabelText("Create stub") as HTMLButtonElement).disabled).toBe(true);
    change("Relative file path", "docs/en.txt");
    change("File contents", "Hi");
    fireEvent.click(screen.getByLabelText("Create stub"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    const payload = JSON.parse(request.mock.calls[0][0].data);
    expect(payload.type).toBe("file-template");
    expect(JSON.parse(payload.response_body)).toEqual({bodyFileName:"docs/{{request.query.lang}}.txt", files:{
        "docs/uk.txt": btoa(unescape(encodeURIComponent("Вітаю {{request.method}}"))), "docs/en.txt":"SGk="
    }});
});

it("keeps binary responses intact when editing another file and removing an entry", async () => {
    const bodyFileName = "images/{{request.query.id}}";
    form({bodyFileName, files:{"images/first":"AP8=", "images/second":"Yg==", "images/third":"Yw=="}, disableBodyFileTemplating:true});
    await screen.findByDisplayValue(bodyFileName);
    expect(screen.getByText(/Binary file/)).toBeTruthy();
    expect(screen.queryByDisplayValue("AP8=")).toBeNull();
    fireEvent.click(screen.getByLabelText("Send file contents unchanged"));
    expect((screen.getByText("Save").closest("button") as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByLabelText("Send file contents unchanged"));
    change("Selected file", "2");
    fireEvent.click(screen.getByText("Remove file"));
    change("Selected file", "1");
    change("File contents", "changed");
    fireEvent.click(screen.getByText("Save"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    const payload = JSON.parse(request.mock.calls[1][0].data);
    expect(payload.type).toBe("file-template");
    expect(JSON.parse(payload.response_body)).toEqual({bodyFileName,files:{"images/first":"AP8=","images/second":btoa("changed")},disableBodyFileTemplating:true});
});

it("checks paths and reads binary attachments without rendering them as text", async () => {
    form();
    change("Response type", "file-template");
    change("File path template", "logo.bin");
    change("Relative file path", "../logo.bin");
    expect(screen.getByRole("alert").textContent).toMatch(/relative/i);
    change("Relative file path", "logo.bin");
    fireEvent.change(screen.getByLabelText("Load file"), {target: {files:[new File([new Uint8Array([0,255])],"logo.bin")]}});
    await screen.findByText(/Binary file/);
    expect(screen.getByRole("alert").textContent).toMatch(/unchanged/i);
    fireEvent.click(screen.getByLabelText("Send file contents unchanged"));
    expect(screen.queryByRole("alert")).toBeNull();
    change("Response type", "json");
    expect((screen.getByLabelText("Response body") as HTMLTextAreaElement).value).toBe("");
});

it("blocks accidental overwrites when a saved file set is not readable", async () => {
    form({bodyFileName:"broken.txt", files:{"broken.txt":"!invalid!"}});
    await screen.findByText(/Cannot read the saved response files/);
    expect((screen.getByText("Save").closest("button") as HTMLButtonElement).disabled).toBe(true);
    expect(screen.queryByLabelText("File contents")).toBeNull();
    expect(request).toHaveBeenCalledTimes(1);
});
