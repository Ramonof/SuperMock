import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ProjectForm from "./ProjectForm";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({ default: request }));
vi.mock("@/main", () => ({ BASE_URL: "/api/v1" }));
vi.mock("@chakra-ui/react", () => ({ Flex: "div", Input: "input", Button: "button", Spinner: "span" }));
afterEach(() => { cleanup(); request.mockReset(); });

function List({load}: {load: () => Promise<string[]>}) {
    const { data } = useQuery({queryKey: ["projects"], queryFn: load});
    return <output>{data?.join(",")}</output>;
}

function setup(load = async () => [] as string[]) {
    const client = new QueryClient({ defaultOptions: { queries: {retry: false, gcTime: 0} } });
    render(<QueryClientProvider client={client}><ProjectForm/><List load={load}/></QueryClientProvider>);
    const input = screen.getByLabelText("Project name") as HTMLInputElement;
    fireEvent.change(input, {target: {value: "catalog"}});
    return input.form!;
}

it("cancels native navigation during submit and posts the submitted name once", async () => {
    request.mockResolvedValue({data: {id: 7, name: "catalog"}});
    const form = setup();
    const event = new Event("submit", {bubbles: true, cancelable: true});
    fireEvent(form, event);
    expect(event.defaultPrevented).toBe(true);
    await waitFor(() => expect(request).toHaveBeenCalledTimes(1));
    expect(request.mock.calls[0][0]).toMatchObject({method: "POST", data: JSON.stringify({name: "catalog"})});
});

it("refreshes after creation even when the initial list request is still in flight", async () => {
    let finish!: (rows: string[]) => void;
    const old = new Promise<string[]>(resolve => {finish = resolve;});
    const load = vi.fn().mockReturnValueOnce(old).mockResolvedValue(["catalog"]);
    request.mockResolvedValue({data: {id: 7, name: "catalog"}});
    fireEvent.submit(setup(load));
    await screen.findByText("catalog");
    finish(["outdated"]);
    await waitFor(() => expect(load).toHaveBeenCalledTimes(2));
    expect(screen.getByRole("status").textContent).toBe("catalog");
});
