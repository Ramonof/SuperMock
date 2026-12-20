import { ChakraProvider } from "@chakra-ui/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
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
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); });

const log = "/api/v1/projects/8/stub-requests";
function setup() {
    const client = new QueryClient({defaultOptions: {queries: {retry: false}}});
    request.mockImplementation(async ({url}) => {
        if (url === log) return {data: [{request_id: "12", created_at:"2026-11-15T08:00:00Z", method:"GET", path:"/abc", status:200}]};
        if (url.startsWith(log + "/remove?")) return {data: {deleted: 1}};
        return {data: url.endsWith("journal-settings") ? {} : []};
    });
    render(<ChakraProvider><QueryClientProvider client={client}>
        <RestStubList initialTarget="log" ProjectId="8" restStubs={[]} setRestStubs={vi.fn()} />
    </QueryClientProvider></ChakraProvider>);
}
function change(label: string, value: string) {
    fireEvent.change(screen.getByLabelText(label), {target: {value}});
}
function latestFilters() {
    return request.mock.calls.filter(([call]) => call.url === log).at(-1)?.[0].params;
}

it("uses identical IP and method criteria to read and delete journal rows", async () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    setup();
    await waitFor(() => expect(latestFilters()).toEqual({limit: 500}));
    change("Log method", "get");
    change("Recorded client IP match", "doesNotMatch");
    const remove = () => screen.getByText("Delete filtered requests") as HTMLButtonElement;
    expect(remove().disabled).toBe(true);
    expect((screen.getByText("Refresh request log") as HTMLButtonElement).disabled).toBe(true);
    change("Recorded client IP pattern", "2001:db8:.+");
    const clientIp = JSON.stringify({doesNotMatch:"2001:db8:.+"});
    await waitFor(() => expect(latestFilters()).toEqual({limit:500, method:"GET", clientIp}));
    await waitFor(() => expect(remove().disabled).toBe(false));
    fireEvent.click(remove());
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining(clientIp));
    await waitFor(() => expect(request).toHaveBeenCalledWith({
        url: log+"/remove?"+new URLSearchParams({clientIp,method:"GET"}),method:"POST",
    }));
});

it("clears only the address rule when returning to any address", async () => {
    setup();
    change("Log method", "post");
    change("Recorded client IP match","equalTo");
    change("Recorded client IP address","192.0.2.7");
    await waitFor(() => expect(latestFilters()?.clientIp).toBe('{"equalTo":"192.0.2.7"}'));
    change("Recorded client IP match","");
    await waitFor(() => expect(latestFilters()).toEqual({limit:500,method:"POST"}));
    expect(screen.queryByLabelText("Recorded client IP address")).toBeNull();
});
