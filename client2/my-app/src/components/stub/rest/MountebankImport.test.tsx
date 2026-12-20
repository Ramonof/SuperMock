import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import MountebankImport from "./MountebankImport";
import { readImposters } from "./mountebankDocument";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); });

const single = `{"protocol":"https","name":"Billing","port":8443,"allowCORS":true,
    "requests":[{"body":"private-traffic"}],"numberOfRequests":123,"_links":{"self":"private-address"},
    "stubs":[{"matches":[{"request":"private-match"}],"_links":{"self":"private-link"},
    "responses":[{"is":{"body":{"id":9007199254740993,"matches":"keep","requests":[true]}}}]}]}`;
const bundle = `{"imposters":[{"protocol":"tcp","stubs":[]},
    {"protocol":"http","name":"private-service","stubs":[]},${single}]}`;
const endpoint = "/api/v1/projects/19/mountebank";
function setup() {
    const client = new QueryClient();
    const invalidate = vi.spyOn(client, "invalidateQueries");
    const view = render(<QueryClientProvider client={client}><MountebankImport project="19" /></QueryClientProvider>);
    function select(source: string, size = source.length, text = async () => source) {
        fireEvent.change(screen.getByLabelText("Mountebank JSON file"), {target: {files: [{size, text}]}});
    }
    return {select, invalidate, unmount: view.unmount};
}

it("uploads only the selected imposter without history, keeping response fields and large numbers intact", async () => {
    const {select, invalidate} = setup();
    request.mockResolvedValueOnce({data: {imported: 2}});
    select(bundle);
    const choice = await screen.findByLabelText("Service to import") as HTMLSelectElement;
    expect(choice.options[1].disabled).toBe(true);
    expect(choice.options[3].textContent).toContain("Billing · https · 8443");
    const confirm = screen.getByRole("button", {name: "Import selected service"}) as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    expect(request).not.toHaveBeenCalled();
    fireEvent.change(choice, {target: {value: "2"}});
    expect(screen.getByText(/responds to CORS/)).toBeTruthy();
    fireEvent.click(confirm);
    await screen.findByText("Imported 2 Mountebank stubs.");
    expect(request).toHaveBeenCalledOnce();
    expect(request).toHaveBeenCalledWith({url: endpoint, method: "POST", headers: {"Content-Type": "application/json"}, data: expect.any(String)});
    const data = request.mock.calls[0][0].data;
    expect(data).not.toMatch(/private-|_links|numberOfRequests|imposters/);
    expect(data).toContain('"id":9007199254740993');
    expect(JSON.parse(data).stubs[0].responses[0].is.body).toMatchObject({matches:"keep", requests:[true]});
    expect(invalidate).toHaveBeenCalledWith({queryKey: ["getRestStubs", "19"]});
    expect(invalidate).toHaveBeenCalledWith({queryKey: ["restScenarios", "19"]});
    expect(screen.queryByLabelText("Service to import")).toBeNull();
});

it("keeps the single-service shortcut, displays API errors and allows retry", async () => {
    const {select} = setup();
    request.mockRejectedValueOnce({isAxiosError:true,response:{data:"route conflict\n"}}).mockResolvedValueOnce({data:{imported:1}});
    select(single);
    await screen.findByText("route conflict");
    fireEvent.click(screen.getByText("Import selected service"));
    await screen.findByText("Imported 1 Mountebank stub.");
    expect(request.mock.calls[0][0]).toEqual(request.mock.calls[1][0]);
    expect(request.mock.calls[0][0].data).not.toContain("private-");
});

it("cancels a choice and prevents invalid or oversized uploads", async () => {
    const {select} = setup();
    select(bundle);
    fireEvent.click(await screen.findByText("Cancel"));
    expect(screen.queryByLabelText("Service to import")).toBeNull();
    const read = vi.fn(async () => single);
    select("",5*1024*1024+1, read);
    await screen.findByText(/5 MiB/);
    expect(read).not.toHaveBeenCalled();
    select("{");
    await screen.findByText(/valid Mountebank JSON/);
    expect(request).not.toHaveBeenCalled();
});

it("does not import after leaving the project during file reading", async () => {
    const {select, unmount} = setup();
    let finish!: (s: string) => void;
    const data = new Promise<string>(resolve => { finish = resolve; });
    const read = vi.fn(() => data);
    select("",1,read);
    await waitFor(() => expect(read).toHaveBeenCalledOnce());
    unmount();
    await act(async () => { finish(single); await data; });
    expect(request).not.toHaveBeenCalled();
});

it.each(['null','[]','{"imposters":[]}', '{"protocol":"tcp","stubs":[]}', '{"imposters":[],"stubs":[]}',
    '{"protocol":"http","stubs":[null]}', '{"protocol":"http","stubs":[],"Stubs":[]}',
    '{"protocol":"http","stubs":[{"matches":[],"matches":[]}]}'])("rejects ambiguous or malformed service %s", raw => {
    expect(() => readImposters(raw)).toThrow();
});
