import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import ProxyRecordingPanel from "./ProxyRecordingPanel";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({ default: request }));
vi.mock("@/main", () => ({ BASE_URL: "/api/v1" }));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); vi.unstubAllGlobals(); });

const url = "/api/v1/projects/7/recording";
const target = "https://upstream.test";
const id = "9007199254740993";

function panel(session = {}) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } });
    client.setQueryData(["proxyRecording", "7"], session);
    render(<QueryClientProvider client={client}><ProxyRecordingPanel project="7" /></QueryClientProvider>);
}

it.each(["", "ignore", "overwrite", "create_new", "create_scenarios"])("starts a recording with policy %s", async policy => {
    panel();
    const data = policy ? { target, duplicatePolicy: policy } : { target };
    request.mockResolvedValueOnce({ data: { id, ...data } });
    fireEvent.change(screen.getByLabelText("Target API base URL"), { target: { value: " " + target + " " } });
    fireEvent.change(screen.getByLabelText("Duplicate requests"), { target: { value: policy } });
    if (policy === "overwrite") expect(screen.getByText(/manually created/)).toBeTruthy();
    if (policy === "create_scenarios") expect(screen.getByText(/last response repeats/)).toBeTruthy();
    fireEvent.click(screen.getByText("Start recording"));
    await screen.findByText("Stop recording");
    expect(request).toHaveBeenCalledWith({ url, method: "POST", data });
    expect(screen.queryByRole("combobox")).toBeNull();
});

it("shows the persisted policy and stops only that session", async () => {
    panel({ target, id, duplicatePolicy: "ignore" });
    expect(screen.getByText("Duplicate requests · Keep the first response")).toBeTruthy();
    request.mockResolvedValueOnce({ data: {} });
    fireEvent.click(screen.getByText("Stop recording"));
    await screen.findByText("Start recording");
    expect(request).toHaveBeenCalledWith({ url, method: "DELETE", params: { id } });
});

it("validates optional request rules before starting the recording", () => {
    panel();
    fireEvent.change(screen.getByLabelText("Target API base URL"), {target: {value: target}});
    fireEvent.click(screen.getByText("Request matching rules"));
    const input = screen.getByLabelText("Recording rules (JSON)");
    for (const value of ["[", "[]", "[{}]", '[{"template":{"request":[]}}]', "ж".repeat(33000)]) {
        fireEvent.change(input, {target: {value}});
        expect(screen.getByRole("alert")).toBeTruthy();
        expect((screen.getByText("Start recording") as HTMLButtonElement).disabled).toBe(true);
    }
    expect(request).not.toHaveBeenCalled();
});

it("posts the example as an array and displays only the active rule count", async () => {
    panel();
    fireEvent.change(screen.getByLabelText("Target API base URL"), {target: {value: target}});
    fireEvent.click(screen.getByText("Request matching rules"));
    fireEvent.click(screen.getByText("Use X-Plan example"));
    request.mockResolvedValueOnce({data: {id, target, ruleCount: 1}});
    fireEvent.click(screen.getByText("Start recording"));
    await screen.findByText("Active recording rules · 1");
    expect(request).toHaveBeenCalledWith({url, method: "POST", data: {target, stubTemplateTransformationRules: [
        {template: {request: {headers: {"X-Plan": {equalTo: "{{ recordedValue }}"}}}}},
    ]}});
    expect(screen.queryByText(/X-Plan/)).toBeNull();
    request.mockResolvedValueOnce({data: {}});
    fireEvent.click(screen.getByText("Stop recording"));
    expect((await screen.findByLabelText("Recording rules (JSON)") as HTMLTextAreaElement).value).toBe("");
});

it("starts a download-only session and retrieves only that session's mappings", async () => {
    const create = vi.fn(() => "blob:recording");
    const revoke = vi.fn();
    vi.stubGlobal("URL", class extends URL {
        static createObjectURL = create;
        static revokeObjectURL = revoke;
    });
    panel();
    const deferred = {persist: false, repeatsAsScenarios: true};
    request.mockResolvedValueOnce({data: ""}).mockResolvedValueOnce({data: {id, target, deferred}});
    fireEvent.change(screen.getByLabelText("Target API base URL"), {target: {value: target}});
    fireEvent.click(screen.getByLabelText("Collect mappings until stopped"));
    fireEvent.click(screen.getByLabelText("Save mappings to project"));
    fireEvent.click(screen.getByText("Start recording"));
    await screen.findByText(/Download only/);
    expect(request).toHaveBeenCalledWith({url: "/api/v1/mock-apis/7/recordings/start", method: "POST", data: {targetBaseUrl: target, ...deferred}});
    request.mockResolvedValueOnce({data: {mappings: [{id: "1"}]}});
    fireEvent.click(screen.getByText("Stop and prepare download"));
    const link = await screen.findByRole("link", {name: /Download recording/});
    expect(link.getAttribute("download")).toBe("recording-" + id + ".json");
    expect(request).toHaveBeenLastCalledWith({url: "/api/v1/mock-apis/7/recordings/stop", method: "POST", params: {sessionId: id}});
    expect(create).toHaveBeenCalledOnce();
    cleanup();
    expect(revoke).toHaveBeenCalledWith("blob:recording");
});

it("requires explicit confirmation to discard a staged recording", async () => {
    panel({id, target, deferred: {persist: true, repeatsAsScenarios: false}});
    expect(screen.getByText("Stop and save")).toBeTruthy();
    vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(screen.getByText("Discard recording"));
    expect(request).not.toHaveBeenCalled();
    request.mockResolvedValueOnce({data: {}});
    fireEvent.click(screen.getByText("Discard recording"));
    await screen.findByText("Start recording");
    expect(request).toHaveBeenCalledWith({url, method: "DELETE", params: {id, discard: true}});
});

it("downloads ID-only results for a session created through the API", async () => {
    vi.stubGlobal("URL", class extends URL {
        static createObjectURL = vi.fn(() => "blob:ids");
        static revokeObjectURL = vi.fn();
    });
    panel({id, target, deferred: {persist: true, repeatsAsScenarios: false}});
    request.mockResolvedValueOnce({data: {ids: ["one", "two"]}});
    fireEvent.click(screen.getByText("Stop and save"));
    await screen.findByText("Download recording (2 IDs)");
});

it.each(["all", "selected"])("validates %s header matching and submits only the active selection", async mode => {
    panel();
    request.mockResolvedValueOnce({data: ""}).mockResolvedValueOnce({data: {id, target, deferred: {persist: true, repeatsAsScenarios: true}}});
    fireEvent.change(screen.getByLabelText("Target API base URL"), {target: {value: target}});
    fireEvent.click(screen.getByLabelText("Collect mappings until stopped"));
    const select = screen.getByLabelText("Request headers");
    const start = screen.getByText("Start recording") as HTMLButtonElement;
    fireEvent.change(select, {target: {value: "selected"}});
    expect(start.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Headers to match"), {target: {value: "X-Plan, Accept"}});
    fireEvent.click(screen.getByLabelText("Ignore case in header values"));
    fireEvent.change(select, {target: {value: "all"}});
    const exclude = screen.getByLabelText("Headers to exclude");
    for (const value of ["X-Plan, x-PLAN", "bad header", "x,", "x".repeat(256)]) {
        fireEvent.change(exclude, {target: {value}});
        expect(start.disabled).toBe(true);
        expect(screen.getByRole("alert")).toBeTruthy();
    }
    expect(request).not.toHaveBeenCalled();
    fireEvent.change(exclude, {target: {value: " User-Agent, X-Trace-Id "}});
    fireEvent.change(select, {target: {value: mode}});
    fireEvent.click(start);
    await screen.findByText("Stop and save");
    const option = mode === "all" ? {captureAllHeaders: true, excludeHeaders: ["User-Agent", "X-Trace-Id"]} :
        {captureHeaders: {"X-Plan": {caseInsensitive: true}, Accept: {caseInsensitive: true}}};
    expect(request).toHaveBeenCalledWith({url: "/api/v1/mock-apis/7/recordings/start", method: "POST",
        data: {targetBaseUrl: target, persist: true, repeatsAsScenarios: true, ...option}});
});

it("validates independent text and binary thresholds and keeps zero", async () => {
    panel();
    const deferred = {persist: true, repeatsAsScenarios: true};
    request.mockResolvedValueOnce({data: ""}).mockResolvedValueOnce({data: {id, target, deferred}});
    fireEvent.change(screen.getByLabelText("Target API base URL"), {target: {value: target}});
    fireEvent.click(screen.getByLabelText("Collect mappings until stopped"));
    fireEvent.click(screen.getByText("Response file thresholds"));
    const start = screen.getByText("Start recording") as HTMLButtonElement;
    for (const value of ["-1", "3tb", "1,2 MB", "1e10", "10000000000 GB"]) {
        fireEvent.change(screen.getByLabelText("Extract text above"), {target: {value}});
        expect(start.disabled).toBe(true);
        expect(screen.getByRole("alert")).toBeTruthy();
    }
    fireEvent.change(screen.getByLabelText("Extract text above"), {target: {value: " 1.5 KB "}});
    fireEvent.change(screen.getByLabelText("Extract binary above"), {target: {value: "0"}});
    fireEvent.click(start);
    await screen.findByText("Stop and save");
    expect(request).toHaveBeenCalledWith({url: "/api/v1/mock-apis/7/recordings/start", method: "POST",
        data: {targetBaseUrl: target, ...deferred, extractBodyCriteria: {textSizeThreshold: "1.5 KB", binarySizeThreshold: "0"}}});
});

it("offers authorized downloads for external response files and retries without stopping twice", async () => {
    const file = "recorded-01020304-1234-4aac-8888-000000000000.bin";
    const inline = "recorded-01020304-1234-4aac-8888-000000000001.txt";
    const create = vi.fn(() => "blob:recording");
    vi.stubGlobal("URL", class extends URL {
        static createObjectURL = create;
        static revokeObjectURL = vi.fn();
    });
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    panel({id, target, deferred: {persist: true, repeatsAsScenarios: true}});
    request.mockResolvedValueOnce({data: {mappings: [
        {response: {bodyFileName: file}},
        {response: {bodyFileName: inline, transformerParameters: {supermockBodyFiles: {[inline]: "YQ=="}}}},
        {response: {bodyFileName: "../other"}},
    ]}});
    fireEvent.click(screen.getByText("Stop and save"));
    fireEvent.click(await screen.findByText("Response files (1)"));
    const button = screen.getByText("Download " + file);
    request.mockRejectedValueOnce(new Error("unavailable"));
    fireEvent.click(button);
    await screen.findByText(/Could not download the response file/);
    expect(request).toHaveBeenLastCalledWith({url: "/api/v1/mock-apis/7/files/" + file, responseType: "blob"});
    const data = new Blob([new Uint8Array([0, 255])]);
    request.mockResolvedValueOnce({data});
    fireEvent.click(button);
    await waitFor(() => {
        expect(click).toHaveBeenCalledOnce();
        expect((button as HTMLButtonElement).disabled).toBe(false);
        expect(screen.queryByRole("alert")).toBeNull();
    });
    expect(create).toHaveBeenLastCalledWith(data);
    expect((click.mock.instances[0] as unknown as HTMLAnchorElement).download).toBe(file);
    expect(request).toHaveBeenCalledTimes(3);
});

it.each(["stop", "file", "snapshot"])("does not start a late %s download after the panel closes", async action => {
    const create = vi.fn(() => "blob:recording");
    vi.stubGlobal("URL", class extends URL {
        static createObjectURL = create;
        static revokeObjectURL = vi.fn();
    });
    const file = "recorded-01020304-1234-4aac-8888-000000000000.bin";
    const result = {data: {mappings: [{response: {bodyFileName: file}}]}};
    let finish!: (value: unknown) => void;
    const pending = new Promise(resolve => { finish = resolve; });
    panel({id, target, deferred: {persist: true, repeatsAsScenarios: true}});
    request.mockResolvedValueOnce(action === "file" ? result : pending);
    fireEvent.click(screen.getByText(action === "snapshot" ? "Download snapshot" : "Stop and save"));
    if (action === "file") {
        fireEvent.click(await screen.findByText("Response files (1)"));
        request.mockReturnValueOnce(pending);
        fireEvent.click(screen.getByText("Download " + file));
    }
    await waitFor(() => expect(request).toHaveBeenCalledTimes(action === "file" ? 2 : 1));
    cleanup();
    create.mockClear();
    await act(async () => {
        finish(action === "file" ? {data: new Blob(["late"])} : result);
        await pending;
    });
    expect(create).not.toHaveBeenCalled();
});

it("sends names and typed parameters, warns when the server has no transformers and clears the form", async () => {
    panel();
    const deferred = {persist: false, repeatsAsScenarios: true};
    const headers = {"x-supermock-recording-transformers": "disabled"};
    request.mockResolvedValueOnce({data: "", headers}).mockResolvedValueOnce({data: {id, target, deferred}});
    fireEvent.change(screen.getByLabelText("Target API base URL"), {target: {value: target}});
    fireEvent.click(screen.getByLabelText("Collect mappings until stopped"));
    fireEvent.click(screen.getByLabelText("Save mappings to project"));
    fireEvent.click(screen.getByText("Recording transformers"));
    const names = screen.getByLabelText("Transformer names");
    const params = screen.getByLabelText("Transformer parameters (JSON)");
    const start = screen.getByText("Start recording") as HTMLButtonElement;
    for (const value of ["a,a", "a, ", ",a"]) {
        fireEvent.change(names, {target: {value}});
        expect(start.disabled).toBe(true);
    }
    fireEvent.change(names, {target: {value: "first, second "}});
    for (const value of ["null", "{}", "[", "[]", '{"a":[null]}', "x".repeat(65537)]) {
        fireEvent.change(params, {target: {value}});
        expect(start.disabled).toBe(value !== "{}");
    }
    expect(request).not.toHaveBeenCalled();
    const transformerParameters = {headerValue: "123", count: 2, nested: {ids: [true, false]}};
    fireEvent.change(params, {target: {value: JSON.stringify(transformerParameters)}});
    fireEvent.click(start);
    await screen.findByText("Stop and prepare download");
    expect(request).toHaveBeenCalledWith({url: "/api/v1/mock-apis/7/recordings/start", method: "POST",
        data: {targetBaseUrl: target, ...deferred, transformers: ["first", "second"], transformerParameters}});
    expect(screen.getByRole("alert").textContent).toContain("disabled");
    expect(screen.queryByDisplayValue(/headerValue/)).toBeNull();
    vi.spyOn(window, "confirm").mockReturnValueOnce(true);
    request.mockResolvedValueOnce({data: {}});
    fireEvent.click(screen.getByText("Discard recording"));
    await screen.findByText("Start recording");
    expect(screen.queryByRole("alert")).toBeNull();
    expect((screen.getByLabelText("Transformer names") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("Transformer parameters (JSON)") as HTMLTextAreaElement).value).toBe("");
});

it("keeps immediate recordings independent of deferred transformation settings", async () => {
    panel();
    fireEvent.change(screen.getByLabelText("Target API base URL"), {target: {value: target}});
    fireEvent.click(screen.getByLabelText("Collect mappings until stopped"));
    fireEvent.change(screen.getByLabelText("Transformer parameters (JSON)"), {target: {value: "["}});
    fireEvent.click(screen.getByLabelText("Collect mappings until stopped"));
    request.mockResolvedValueOnce({data: {id, target}});
    fireEvent.click(screen.getByText("Start recording"));
    await screen.findByText("Stop recording");
    expect(request).toHaveBeenCalledWith({url, method: "POST", data: {target}});
});

it("downloads only the active session without saving or stopping it", async () => {
    const create = vi.fn((_blob: Blob) => "blob:preview");
    const revoke = vi.fn();
    vi.stubGlobal("URL", class extends URL {
        static createObjectURL = create;
        static revokeObjectURL = revoke;
    });
    const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
    panel({id, target, deferred: {persist: true, repeatsAsScenarios: true}});
    let finish!: (value: unknown) => void;
    request.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
    fireEvent.click(screen.getByText("Download snapshot"));
    await screen.findByText("Preparing snapshot…");
    for (const label of ["Preparing snapshot…", "Stop and save", "Discard recording"]) {
        expect((screen.getByText(label) as HTMLButtonElement).disabled).toBe(true);
    }
    expect(request).toHaveBeenCalledWith({url: "/api/v1/mock-apis/7/recordings/snapshot", method: "POST",
        data: {persist: false, filters: {sessionId: id}}});
    const data = {mappings: [{request: {url: "/test"}}, {request: {url: "/second"}}]};
    finish({data, headers: {"x-supermock-recording-transformers": "disabled"}});
    await screen.findByText(/Snapshot downloaded \(2 mappings\)/);
    expect(screen.getByRole("alert").textContent).toContain("disabled");
    expect((screen.getByText("Stop and save") as HTMLButtonElement).disabled).toBe(false);
    expect(request).toHaveBeenCalledOnce();
    expect(create.mock.calls[0][0].size).toBe(JSON.stringify(data).length);
    expect((click.mock.instances[0] as unknown as HTMLAnchorElement).download).toBe(`recording-${id}-snapshot.json`);
    await waitFor(() => expect(revoke).toHaveBeenCalledWith("blob:preview"));
});

it("retries empty or failed snapshots and refreshes a replaced session", async () => {
    panel({id, target, deferred: {persist: false, repeatsAsScenarios: true}});
    request.mockResolvedValueOnce({data: {mappings: []}}).mockRejectedValueOnce(new Error("failed"))
        .mockRejectedValueOnce({isAxiosError: true, response: {status: 409}})
        .mockResolvedValueOnce({data: {id: "12", target}});
    fireEvent.click(screen.getByText("Download snapshot"));
    await screen.findByText(/No mappings yet/);
    fireEvent.click(screen.getByText("Download snapshot"));
    await screen.findByText(/Could not download the snapshot/);
    expect(screen.queryByText(/No mappings yet/)).toBeNull();
    fireEvent.click(screen.getByText("Download snapshot"));
    await screen.findByText("Stop recording");
    expect(request).toHaveBeenLastCalledWith({url});
    expect(screen.queryByText("Download snapshot")).toBeNull();
    expect(screen.queryByRole("alert")).toBeNull();
});

it("starts a deferred session with independent JSON comparison flags", async () => {
    panel();
    const deferred = {persist: true, repeatsAsScenarios: true};
    request.mockResolvedValueOnce({data: ""}).mockResolvedValueOnce({data: {id, target, deferred}});
    expect(screen.queryByLabelText("Request body matching")).toBeNull();
    fireEvent.change(screen.getByLabelText("Target API base URL"), {target: {value: target}});
    fireEvent.click(screen.getByLabelText("Collect mappings until stopped"));
    const matcher = screen.getByLabelText("Request body matching");
    fireEvent.change(matcher, {target: {value: "equalTo"}});
    fireEvent.click(screen.getByLabelText("Ignore case in request body"));
    fireEvent.change(matcher, {target: {value: "equalToJson"}});
    fireEvent.click(screen.getByLabelText("Ignore array order"));
    fireEvent.click(screen.getByText("Start recording"));
    await screen.findByText("Stop and save");
    expect(request).toHaveBeenCalledWith({url: "/api/v1/mock-apis/7/recordings/start", method: "POST",
        data: {targetBaseUrl: target, ...deferred,
            requestBodyPattern: {matcher: "equalToJson", ignoreArrayOrder: false, ignoreExtraElements: true}}});
});
