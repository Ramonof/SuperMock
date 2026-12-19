import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import GraphQLSchemaPanel from "./GraphQLSchemaPanel";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("./GraphQLGenerationPanel", () => ({default: () => null}));
vi.mock("./GraphQLValidationMode", () => ({default: () => null}));
vi.mock("./GraphQLRecording", () => ({default: () => null}));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); });

const initial = {document: "type Query { a: Int }", revision: "9007199254740993", federated: false};
const newer = {document: "type Query { b: Int }", revision: "9007199254740994", federated: true};
const draft = "type Query { draft: Int }";
const editor = () => screen.getByLabelText("Schema definition (SDL)") as HTMLTextAreaElement;
const button = (label: string) => screen.getByText(label) as HTMLButtonElement;

function panel() {
    const client = new QueryClient({defaultOptions: {queries: {retry: false, staleTime: Infinity}}});
    client.setQueryData(["graphqlSchema", "7"], initial);
    render(<QueryClientProvider client={client}><GraphQLSchemaPanel project="7" /></QueryClientProvider>);
    return client;
}

it("keeps the local document and federation mode together across a background refresh", async () => {
    const client = panel();
    fireEvent.change(editor(), {target: {value: draft}});
    act(() => { client.setQueryData(["graphqlSchema", "7"], newer); });
    await screen.findByText(/saved schema or its settings changed/);
    expect(editor().value).toBe(draft);
    expect((screen.getByLabelText("Apollo Federation subgraph") as HTMLInputElement).checked).toBe(false);
    expect(button("Save schema").disabled).toBe(true);
    expect(button("Remove schema").disabled).toBe(true);
    expect(request).not.toHaveBeenCalled();
});

it("preserves the draft on 409 or cancelled reload and fetches the saved schema on confirmation", async () => {
    panel();
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 409}});
    fireEvent.change(editor(), {target: {value: draft}});
    fireEvent.click(button("Save schema"));
    const reload = await screen.findByText("Reload saved schema");
    expect(request.mock.calls[0][0].params).toEqual({revision: initial.revision, federation: false});
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(reload);
    expect(editor().value).toBe(draft);
    expect(request).toHaveBeenCalledTimes(1);
    request.mockResolvedValueOnce({status: 200, data: newer});
    fireEvent.click(reload);
    await waitFor(() => expect(editor().value).toBe(newer.document));
    expect(confirm).toHaveBeenCalledTimes(2);
    expect(screen.queryByText("Reload saved schema")).toBeNull();
});

it("uses the refreshed revision for removal and zero for the next creation", async () => {
    panel();
    vi.spyOn(window, "confirm").mockReturnValue(true);
    request.mockResolvedValueOnce({status: 204}).mockResolvedValueOnce({status: 200, data: newer})
        .mockResolvedValueOnce({status: 204}).mockResolvedValueOnce({status: 204})
        .mockResolvedValueOnce({status: 204}).mockResolvedValueOnce({status: 200, data: initial});
    fireEvent.change(editor(), {target: {value: newer.document}});
    fireEvent.click(screen.getByLabelText("Apollo Federation subgraph"));
    fireEvent.click(button("Save schema"));
    await screen.findByText("Schema saved.");
    fireEvent.click(button("Remove schema"));
    await screen.findByText("Schema removed.");
    expect(request.mock.calls[2][0]).toMatchObject({method: "DELETE", params: {revision: newer.revision}});
    fireEvent.change(editor(), {target: {value: initial.document}});
    fireEvent.click(button("Save schema"));
    await screen.findByText("Schema saved.");
    expect(request.mock.calls[4][0].params).toEqual({revision: "0", federation: false});
});
