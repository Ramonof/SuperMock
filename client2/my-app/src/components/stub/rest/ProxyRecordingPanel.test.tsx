import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import ProxyRecordingPanel from "./ProxyRecordingPanel";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({ default: request }));
vi.mock("@/main", () => ({ BASE_URL: "/api/v1" }));
afterEach(() => { cleanup(); request.mockReset(); });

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
