import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { JournalCaptureSettings, RecordedRequestData, RecordedResponse } from "./JournalCapture";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => { cleanup(); request.mockReset(); });

function setup() {
    const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
    render(<QueryClientProvider client={client}>
        <JournalCaptureSettings project="42" />
        <RecordedRequestData project="42" id="13" hasFields />
    </QueryClientProvider>);
    return screen.getByLabelText("Record client IP addresses") as HTMLInputElement;
}

it("only updates the IP setting and handles an omitted false value", async () => {
    const original = {recordOrigin: true, recordBodies: false};
    request.mockResolvedValueOnce({data: original})
        .mockResolvedValueOnce({data: {...original, recordClientIp: true}})
        .mockResolvedValueOnce({data: original});
    const toggle = setup();
    await waitFor(() => expect(toggle.disabled).toBe(false));
    expect(toggle.checked).toBe(false);
    for (const recordClientIp of [true, false]) {
        fireEvent.click(toggle);
        await waitFor(() => expect(request).toHaveBeenLastCalledWith({
            url: "/api/v1/projects/42/journal-settings", method: "PUT", data: {recordClientIp},
        }));
        await waitFor(() => expect(toggle.disabled).toBe(false));
        expect(toggle.checked).toBe(recordClientIp);
        expect((screen.getByLabelText("Record scheme, host and port") as HTMLInputElement).checked).toBe(true);
    }
});

it("reverts the checkbox after a failed settings update", async () => {
    request.mockResolvedValueOnce({data: {recordClientIp: true}}).mockRejectedValueOnce(new Error("offline"));
    const toggle = setup();
    await waitFor(() => expect(toggle.checked).toBe(true));
    fireEvent.click(toggle);
    await screen.findByRole("alert");
    expect(toggle.checked).toBe(true);
    expect(toggle.disabled).toBe(false);
});

it.each([undefined, "2001:db8::2"])("loads the recorded IP %s only on demand", async clientIp => {
    request.mockResolvedValueOnce({data: {recordBodies: false}})
        .mockResolvedValueOnce({data: {request_fields: {host: "example.org", clientIp}}});
    const toggle = setup();
    await waitFor(() => expect(toggle.disabled).toBe(false));
    expect(request).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByText("Recorded request data"));
    await screen.findByText(/example\.org/);
    expect(request).toHaveBeenLastCalledWith({url: "/api/v1/projects/42/stub-requests/13"});
    expect(screen.queryByText("Client IP") !== null).toBe(!!clientIp);
    if (clientIp) expect(screen.getByText(clientIp).tagName).toBe("CODE");
    expect(screen.getByText(/example\.org/).textContent).not.toContain("clientIp");
});

it("allows recording responses without recording request bodies", async () => {
    const initial = {recordBodies: false};
    request.mockResolvedValueOnce({data: initial})
        .mockResolvedValueOnce({data: {...initial, recordResponses: true}})
        .mockResolvedValueOnce({data: initial});
    setup();
    const toggle = screen.getByLabelText(/Record HTTP responses/) as HTMLInputElement;
    const binary = screen.getByLabelText(/Include binary request and response bodies/) as HTMLInputElement;
    await waitFor(() => expect(toggle.disabled).toBe(false));
    expect(toggle.checked).toBe(false);
    expect(binary.disabled).toBe(true);
    expect(screen.getByText(/sensitive data/)).toBeTruthy();
    for (const recordResponses of [true, false]) {
        fireEvent.click(toggle);
        await waitFor(() => expect(request).toHaveBeenLastCalledWith({
            url: "/api/v1/projects/42/journal-settings", method: "PUT", data: {recordResponses},
        }));
        await waitFor(() => expect(toggle.disabled).toBe(false));
        expect(toggle.checked).toBe(recordResponses);
        expect(binary.disabled).toBe(!recordResponses);
        expect((screen.getByLabelText(/Record text request bodies/) as HTMLInputElement).checked).toBe(false);
    }
});

it.each([
    [{body: "<img src=x>"}, "<img src=x>", "Response body"],
    [{base64Body: "AP8="}, "AP8=", "Response body (Base64)"],
    [{body: ""}, "(empty)", "Response body"],
] as const)("opens recorded response %j only on demand", async (payload, expected, label) => {
    request.mockResolvedValueOnce({data: {responseDefinition: {status: 202, headers: {Vary: ["Origin", "Accept"]}, ...payload}}});
    render(<QueryClientProvider client={new QueryClient()}>
        <RecordedResponse project="42" uuid="event-id" />
    </QueryClientProvider>);
    const summary = screen.getByText("Recorded response");
    expect(request).not.toHaveBeenCalled();
    fireEvent.click(summary);
    expect((await screen.findByText(expected)).tagName).toBe("PRE");
    expect(request).toHaveBeenCalledWith(expect.objectContaining({url: "/api/v1/projects/42/requests/event-id"}));
    expect(screen.getByText(label)).toBeTruthy();
    expect(screen.getByText("Origin, Accept")).toBeTruthy();
    expect(screen.queryByRole("img")).toBeNull();
    fireEvent.click(summary);
    await waitFor(() => expect(screen.queryByText(expected)).toBeNull());
});

it("explains every recording option and saves the three name lists independently", async () => {
    const fields = {headerNames: ["X-Test", "Accept"], queryNames: ["page"], cookieNames: []};
    request.mockResolvedValueOnce({data: {recordBodies: false, cookieNames: ["locale"]}})
        .mockResolvedValueOnce({data: fields});
    const toggle = setup();
    await waitFor(() => expect(toggle.disabled).toBe(false));
    fireEvent.click(screen.getByText("Choose request fields to record"));
    const switches = screen.getAllByRole("checkbox");
    const names = screen.getAllByRole("textbox");
    expect(switches).toHaveLength(8);
    expect(names).toHaveLength(3);
    const hints = [...switches, ...names].map(control => {
        const hint = document.getElementById(control.getAttribute("aria-describedby")!);
        expect(hint?.textContent).toBeTruthy();
        expect(control.closest(".journal-field")?.contains(hint)).toBe(true);
        return hint;
    });
    expect(new Set(hints).size).toBe(11);
    fireEvent.change(screen.getByLabelText(/Header names/), {target: {value: " X-Test\n\nAccept "}});
    fireEvent.change(screen.getByLabelText(/Query parameter names/), {target: {value: "page"}});
    fireEvent.change(screen.getByLabelText(/Cookie names/), {target: {value: ""}});
    fireEvent.click(screen.getByRole("button", {name: "Save recorded fields"}));
    await waitFor(() => expect(request).toHaveBeenLastCalledWith({
        url: "/api/v1/projects/42/journal-settings", method: "PUT", data: fields,
    }));
});
