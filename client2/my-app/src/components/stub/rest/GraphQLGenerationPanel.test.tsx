import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import GraphQLGenerationPanel from "./GraphQLGenerationPanel";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); });

const url = "/api/v1/projects/7/graphql-schema";
const key = ["graphqlGeneration", url];
const initial = {revision: "9007199254740993", settings: {int: {max: -10}, listSize: 3}};
const newer = {revision: "9007199254740994", settings: {listSize: 7}};
const size = () => screen.getByLabelText("Items per list") as HTMLInputElement;
const button = (name: string) => screen.getByText(name) as HTMLButtonElement;
const edit = () => fireEvent.change(size(), {target: {value: "5"}});
function panel() {
    const client = new QueryClient({defaultOptions: {queries: {retry: false, staleTime: Infinity}}});
    client.setQueryData(key, initial);
    const onSaved = vi.fn();
    render(<QueryClientProvider client={client}><GraphQLGenerationPanel url={url} onSaved={onSaved} /></QueryClientProvider>);
    return {client, onSaved};
}

it("keeps edits across a refresh, blocks stale writes and confirms before discarding", async () => {
    const {client} = panel();
    edit();
    act(() => {client.setQueryData(key, newer);});
    await screen.findByText(/saved generation settings changed/);
    expect(size().value).toBe("5");
    expect(button("Save generation settings").disabled).toBe(true);
    expect(button("Restore defaults").disabled).toBe(true);
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(button("Reload saved settings"));
    expect(size().value).toBe("5");
    expect(request).not.toHaveBeenCalled();
    request.mockResolvedValueOnce({data: newer});
    fireEvent.click(button("Reload saved settings"));
    await waitFor(() => expect(size().value).toBe("7"));
    expect(confirm).toHaveBeenCalledTimes(2);
    expect(request.mock.calls[0][0].params).toEqual({view: "generation-configuration"});
});

it("sends the exact revision and keeps the form on a server conflict", async () => {
    const {onSaved} = panel();
    edit();
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 409}});
    fireEvent.click(button("Save generation settings"));
    await screen.findByText(/saved generation settings changed/);
    expect(request.mock.calls[0][0]).toMatchObject({method: "PUT", params: {view: "generation", revision: initial.revision},
        data: {int: {max: -10}, listSize: 5}});
    expect(size().value).toBe("5");
    expect(onSaved).not.toHaveBeenCalled();
    expect(button("Restore defaults").disabled).toBe(true);
});

it("reloads the new revision on success and uses it for restore defaults", async () => {
    const {onSaved} = panel();
    edit();
    request.mockResolvedValueOnce({}).mockResolvedValueOnce({data: newer});
    fireEvent.click(button("Save generation settings"));
    await waitFor(() => expect(size().value).toBe("7"));
    request.mockResolvedValueOnce({}).mockResolvedValueOnce({data: {revision:"9007199254740995",settings:{}}});
    fireEvent.click(button("Restore defaults"));
    await waitFor(() => expect(onSaved).toHaveBeenCalledTimes(2));
    expect(request.mock.calls[2][0]).toMatchObject({method:"PUT", data:{}, params:{view:"generation", revision:newer.revision}});
    await waitFor(() => expect(size().value).toBe(""));
});

it("keeps a draft if reloading after a conflict fails", async () => {
    const {client} = panel();
    edit();
    act(() => {client.setQueryData(key, newer);});
    const reload = await screen.findByText("Reload saved settings");
    vi.spyOn(window, "confirm").mockReturnValue(true);
    request.mockRejectedValueOnce(new Error("network unavailable"));
    fireEvent.click(reload);
    await screen.findByText("Could not load generation settings.");
    expect(size().value).toBe("5");
    expect(button("Save generation settings").disabled).toBe(true);
    expect(button("Restore defaults").disabled).toBe(true);
});
