import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { JournalCaptureSettings, RecordedRequestData } from "./JournalCapture";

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
