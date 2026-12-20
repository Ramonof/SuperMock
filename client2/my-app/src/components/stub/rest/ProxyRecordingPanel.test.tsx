import { cleanup, fireEvent, render, screen } from "@testing-library/react";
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
    const link = await screen.findByRole("link");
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
