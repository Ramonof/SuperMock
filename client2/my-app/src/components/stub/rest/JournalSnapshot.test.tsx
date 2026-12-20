import { ChakraProvider } from "@chakra-ui/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import RestStubList from "./RestStubList";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/components/generic/Shortcuts", () => ({useShortcut: vi.fn(), focusSection: vi.fn()}));
vi.mock("./StubBrowser", () => ({default: () => null}));
vi.mock("./RestStubItem", () => ({default: () => null}));
vi.mock("./WireMockImport", () => ({default: () => null}));
vi.mock("./StatefulSet", () => ({default: () => null}));
vi.mock("./csvSourceCatalog", () => ({useCSVSourceCatalog: () => ({})}));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });


const api = "/api/v1/mock-apis/8/recordings/snapshot";
const log = "/api/v1/projects/8/stub-requests";
const first = "abcde700-0000-4000-8000-000000000001";
const second = "abcde700-0000-4000-8000-000000000002";
const entry = {created_at: "2026-12-19T14:00:00Z", method: "GET", path: "/example", status: 200};
const rows = [
    {...entry, request_id: "1", response_uuid: first},
    {...entry, request_id: "2", response_uuid: second, status: 503},
    {...entry, request_id: "3"},
    {...entry, request_id: "4", response_uuid: "gRPC", grpc_code: 0},
    {...entry, request_id: "5", response_uuid: "incomplete", status: 0},
];
function setup() {
    const snapshot = vi.fn();
    const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
    const invalidate = vi.spyOn(client, "invalidateQueries");
    request.mockImplementation(async ({url, ...rest}) => {
        if (url === api) return snapshot(rest);
        if (url.endsWith("/stub-requests")) return {data: rows};
        return {data: url.endsWith("journal-settings") ? {} : []};
    });
    render(<ChakraProvider><QueryClientProvider client={client}>
        <RestStubList initialTarget="log" ProjectId="8" restStubs={[]} setRestStubs={vi.fn()} />
    </QueryClientProvider></ChakraProvider>);
    return {client, snapshot, invalidate};
}

it("exports only checked HTTP responses and never sends an empty filter", async () => {
    const create = vi.fn(() => "blob:download");
    vi.stubGlobal("URL", class extends URL {
        static createObjectURL = create;
        static revokeObjectURL = vi.fn();
    });
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    const {snapshot, invalidate} = setup();
    snapshot.mockResolvedValueOnce({data: {mappings: [{response: {status: 503}}]}});
    const boxes = await screen.findAllByLabelText(/^Select response /);
    expect(boxes).toHaveLength(2);
    fireEvent.click(screen.getByText("Download selected (0)"));
    expect(snapshot).not.toHaveBeenCalled();
    fireEvent.click(boxes[1]);
    fireEvent.click(screen.getByText("Replay repeats in order"));
    fireEvent.click(screen.getByText("Download selected (1)"));
    await screen.findByText("Downloaded 1 mapping.");
    expect(snapshot).toHaveBeenCalledWith({method: "POST", data: {
        persist: false, repeatsAsScenarios: false, filters: {ids: [second], allowNonProxied: true},
    }});
    expect((click.mock.instances[0] as unknown as HTMLAnchorElement).download).toBe("project-8-snapshot.json");
    expect(invalidate).not.toHaveBeenCalled();
});

it("requires confirmation for writes, allows retry and refreshes stubs and scenarios after saving", async () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValue(true);
    const {snapshot, invalidate} = setup();
    snapshot.mockRejectedValueOnce({isAxiosError: true, response: {status: 413}}).mockResolvedValueOnce({data: {ids: ["a", "b"]}});
    fireEvent.click(await screen.findByText("Select all visible responses"));
    const save = screen.getByText("Save selected to project");
    fireEvent.click(save);
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("2 selected"));
    expect(snapshot).not.toHaveBeenCalled();
    fireEvent.click(save);
    await screen.findByText(/Snapshot too large/);
    expect(invalidate).not.toHaveBeenCalled();
    fireEvent.click(save);
    await screen.findByText("Saved 2 mappings.");
    expect(snapshot).toHaveBeenCalledWith({method: "POST", data: {persist: true, outputFormat: "IDS",
        repeatsAsScenarios: true, filters: {ids: [first, second], allowNonProxied: true}}});
    expect(invalidate).toHaveBeenCalledWith({queryKey: ["getRestStubs", "8"]});
    expect(invalidate).toHaveBeenCalledWith({queryKey: ["restScenarios", "8"]});
    expect((save as HTMLButtonElement).disabled).toBe(true);
});

it("prunes missing entries, clears selection on filter change and skips empty files", async () => {
    const {client, snapshot} = setup();
    snapshot.mockResolvedValueOnce({data: {mappings: []}});
    fireEvent.click(await screen.findByText("Select all visible responses"));
    act(() => { client.setQueryData(["restRequestLogs", "8", ""], rows.slice(1)); });
    fireEvent.click(await screen.findByText("Download selected (1)"));
    await screen.findByText(/No selected responses remain/);
    expect(snapshot.mock.calls[0][0].data.filters.ids).toEqual([second]);
    fireEvent.change(screen.getByLabelText("Log method"), {target: {value: "get"}});
    await screen.findByText("Download selected (0)");
    expect(request).toHaveBeenCalledWith(expect.objectContaining({url: log, params: {limit: 500, method: "GET"}}));
    expect(screen.queryByText(/No selected responses remain/)).toBeNull();
});

it("ignores late downloads after the log closes", async () => {
    const {snapshot} = setup();
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    let finish!: (value: unknown) => void;
    const pending = new Promise(resolve => { finish = resolve; });
    snapshot.mockReturnValueOnce(pending);
    fireEvent.click(await screen.findByText("Select all visible responses"));
    fireEvent.click(screen.getByText("Download selected (2)"));
    await screen.findByText("Preparing snapshot…");
    expect((screen.getByText("Save selected to project") as HTMLButtonElement).disabled).toBe(true);
    cleanup();
    await act(async () => { finish({data: {mappings: [{}]}}); await pending; });
    expect(click).not.toHaveBeenCalled();
});

it("validates snapshot header rules and distinguishes clearing from inheriting", async () => {
    const {snapshot} = setup();
    snapshot.mockResolvedValue({data: {mappings: []}});
    fireEvent.click(await screen.findByText("Select all visible responses"));
    fireEvent.click(screen.getByText("Snapshot matching"));
    const mode = screen.getByLabelText("Request headers");
    const download = screen.getByText("Download selected (2)") as HTMLButtonElement;
    fireEvent.change(mode, {target: {value: "selected"}});
    const names = screen.getByLabelText("Headers to match");
    fireEvent.change(names, {target: {value: "x-plan, X-Plan"}});
    expect(download.disabled).toBe(true);
    fireEvent.change(names, {target: {value: " X-Plan "}});
    fireEvent.click(screen.getByLabelText("Ignore case in header values"));
    for (const [value, expected] of [
        ["selected", {captureHeaders: {"X-Plan": {caseInsensitive: true}}}],
        ["all", {captureAllHeaders: true, excludeHeaders: ["X-Pin"]}],
        ["clear", {captureHeaders: {}}],
        ["none", {}],
    ] as const) {
        fireEvent.change(mode, {target: {value}});
        if (value === "all") fireEvent.change(screen.getByLabelText("Headers to exclude"), {target: {value: "X-Pin"}});
        fireEvent.click(download);
        await screen.findByText(/No selected responses remain/);
        expect(snapshot).toHaveBeenLastCalledWith({method: "POST", data: {
            persist: false, repeatsAsScenarios: true, filters: {ids: [first, second], allowNonProxied: true}, ...expected,
        }});
    }
});

it("overrides only the active body matcher and can restore staged rules", async () => {
    const {snapshot} = setup();
    snapshot.mockResolvedValue({data: {mappings: []}});
    fireEvent.click(await screen.findByText("Select all visible responses"));
    fireEvent.click(screen.getByText("Snapshot matching"));
    const mode = screen.getByLabelText("Request body matching");
    for (const [matcher, options] of [
        ["equalToJson", {ignoreArrayOrder: true, ignoreExtraElements: false}],
        ["equalTo", {caseInsensitive: true}], ["equalToXml", {}], ["auto", {}], ["", {}],
    ] as const) {
        fireEvent.change(mode, {target: {value: matcher}});
        if (matcher === "equalToJson") fireEvent.click(screen.getByLabelText("Allow extra JSON fields"));
        if (matcher === "equalTo") fireEvent.click(screen.getByLabelText("Ignore case in request body"));
        fireEvent.click(screen.getByText("Download selected (2)"));
        await screen.findByText(/No selected responses remain/);
        const body = matcher ? {requestBodyPattern: {matcher, ...options}} : {};
        expect(snapshot).toHaveBeenLastCalledWith({method: "POST", data: {persist: false, repeatsAsScenarios: true,
            filters: {ids: [first, second], allowNonProxied: true}, ...body}});
    }
});
