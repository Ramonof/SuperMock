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

it("requires a single DNS label and resets the subdomain after creation", async () => {
    request.mockResolvedValue({data: {mockApi: {id: "8", name: "catalog", hostname: "shop"}}});
    const form = setup();
    const toggle = screen.getByRole("checkbox", {name: "Use a custom subdomain"}) as HTMLInputElement;
    fireEvent.click(toggle);
    const host = screen.getByLabelText("Mock subdomain");
    for (const value of ["", "bad.host", "bad:8080", "-foo", "foo-", "x".repeat(64)]) {
        fireEvent.change(host, {target: {value}});
        fireEvent.submit(form);
    }
    expect(request).not.toHaveBeenCalled();
    fireEvent.change(host, {target: {value: "Shop"}});
    fireEvent.submit(form);
    await waitFor(() => expect(toggle.checked).toBe(false));
    expect(request).toHaveBeenCalledTimes(1);
    expect(request.mock.calls[0][0]).toMatchObject({
        url: "/api/v1/mock-apis", method: "POST",
        data: JSON.stringify({mockApi: {name: "catalog", hostname: "shop"}}),
    });
    expect(screen.queryByLabelText("Mock subdomain")).toBeNull();
});

it("preserves input after a conflict and ignores the host after opting out", async () => {
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 409}})
        .mockResolvedValueOnce({data: {id: 7, name: "catalog"}});
    const form = setup();
    const toggle = screen.getByRole("checkbox");
    fireEvent.click(toggle);
    const input = screen.getByLabelText("Mock subdomain") as HTMLInputElement;
    fireEvent.change(input, {target: {value: "taken"}});
    fireEvent.submit(form);
    expect((await screen.findByRole("alert")).textContent).toContain("already in use");
    expect(input.value).toBe("taken");
    fireEvent.click(toggle);
    expect(screen.queryByRole("alert")).toBeNull();
    fireEvent.submit(form);
    await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
    expect(request.mock.calls[1][0]).toMatchObject({url: "/api/v1/projects", data: JSON.stringify({name: "catalog"})});
});

const template = { name: "Orders", slug: "orders", type: "REST", count: 2, tags: ["commerce"],
    digest: "abcd", description: "Order lookup", routes: [{method: "GET", url: "/orders", status: 200}] };

it("filters templates, previews routes and creates the reviewed version only", async () => {
    request.mockResolvedValueOnce({data: {templates: [template, {...template, name: "Other", slug: "other", tags: []}]}})
        .mockResolvedValueOnce({data: template}).mockResolvedValueOnce({data: {id: 9}});
    const form = setup();
    fireEvent.click(screen.getByRole("button", {name: "Start from a template"}));
    const select = await screen.findByLabelText("API template");
    fireEvent.click(screen.getByLabelText("Use a custom subdomain"));
    const hostname = screen.getByLabelText("Mock subdomain");
    fireEvent.change(hostname, {target: {value: "Orders"}});
    fireEvent.submit(form);
    expect(request).toHaveBeenCalledTimes(1);
    fireEvent.change(screen.getByLabelText("Search templates"), {target: {value: "COMMERCE"}});
    expect(screen.queryByText("Other (other)")).toBeNull();
    fireEvent.change(select, {target: {value: "orders"}});
    await screen.findByText("/orders");
    expect(screen.getByText("Order lookup")).toBeTruthy();
    expect(request.mock.calls[1][0].url).toBe("/api/v1/api-templates/orders/preview");
    fireEvent.submit(form);
    await screen.findByRole("button", {name: "Start from a template"});
    expect(request.mock.calls[2][0]).toMatchObject({url: "/api/v1/api-templates/orders/projects", method: "POST",
        params: {name: "catalog"}, data: {digest: "abcd", hostname: "orders"}});
    expect(screen.queryByLabelText("Mock subdomain")).toBeNull();
    expect((screen.getByLabelText("Project name") as HTMLInputElement).value).toBe("");
});

it("requires a new preview when publication changed and preserves the proposed name", async () => {
    request.mockResolvedValueOnce({data: {templates: [template]}}).mockResolvedValueOnce({data: template})
        .mockRejectedValueOnce({isAxiosError: true, response: {status: 412}})
        .mockResolvedValue({data: {templates: [template]}});
    const form = setup();
    fireEvent.click(screen.getByText("Start from a template"));
    fireEvent.change(await screen.findByLabelText("API template"), {target: {value: "orders"}});
    await screen.findByText("/orders");
    fireEvent.submit(form);
    expect((await screen.findByRole("alert")).textContent).toContain("template changed");
    expect((screen.getByLabelText("API template") as HTMLSelectElement).value).toBe("");
    expect((screen.getByLabelText("Project name") as HTMLInputElement).value).toBe("catalog");
    expect((screen.getByLabelText("Create project") as HTMLButtonElement).disabled).toBe(true);
});

it("retries a failed catalogue and supports returning to blank creation", async () => {
    request.mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce({data: {templates: []}})
        .mockResolvedValueOnce({data: {id: 7}});
    const form = setup();
    fireEvent.click(screen.getByText("Start from a template"));
    fireEvent.click(await screen.findByText("Retry"));
    await screen.findByText("templates sync");
    fireEvent.click(screen.getByText("Start with a blank project"));
    fireEvent.submit(form);
    await waitFor(() => expect(request.mock.calls[2][0].url).toBe("/api/v1/projects"));
});

it("distinguishes a built-in example from a workspace template with the same name", async () => {
    const builtin = {...template, slug: "builtin.orders", description: "Offline sample", digest: "version2"};
    request.mockResolvedValueOnce({data: {templates: [template, builtin]}})
        .mockResolvedValueOnce({data: builtin}).mockResolvedValueOnce({data: {id: 10}});
    const form = setup();
    fireEvent.click(screen.getByText("Start from a template"));
    const select = await screen.findByLabelText("API template");
    expect(request.mock.calls[0][0]).toMatchObject({params: {includeBuiltins: true}});
    expect(screen.getByText("Orders (orders)").parentElement?.getAttribute("label")).toBe("Workspace");
    expect(screen.getByText("Orders (builtin.orders)").parentElement?.getAttribute("label")).toBe("Built-in examples");
    fireEvent.change(screen.getByLabelText("Search templates"), {target: {value: "OFFLINE"}});
    expect(screen.queryByText("Orders (orders)")).toBeNull();
    fireEvent.change(select, {target: {value: builtin.slug}});
    await screen.findByText("Offline sample");
    fireEvent.submit(form);
    await waitFor(() => expect(request).toHaveBeenCalledTimes(3));
    expect(request.mock.calls[2][0]).toMatchObject({url: "/api/v1/api-templates/builtin.orders/projects",
        params: {name: "catalog"}, data: {digest: "version2"}});
});
