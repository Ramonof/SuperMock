import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import GitKeyDirectory from "./GitKeyDirectory";
import OpenAPIGitPanel from "./OpenAPIGitPanel";

const {request, auth} = vi.hoisted(() => ({request: vi.fn(), auth: vi.fn()}));
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("@/context/auth", () => ({useAuth: auth}));
vi.mock("@chakra-ui/react", () => ({Button: "button", Text: "p"}));
afterEach(() => {cleanup(); request.mockReset(); vi.restoreAllMocks();});

const entry = {id: "key-1", name: "Billing", repository: "git@example.org:team/api.git", publicKey: "ssh-ed25519 sample"};
const result = {data: {keys: [entry], meta: {total: 8, totalPages: 2}}};
const url = "/api/v1/git-keys";
const roles = url + "/key-1/roles";
function mount(role = "admin") {
    auth.mockReturnValue({user: {role, id: 3}});
    const choose = vi.fn();
    render(<QueryClientProvider client={new QueryClient()}>
        <GitKeyDirectory repository={entry.repository} choose={choose}/>
    </QueryClientProvider>);
    return choose;
}

it("paginates and searches visible keys without exposing admin controls", async () => {
    request.mockResolvedValue(result);
    const choose = mount("user");
    fireEvent.click(await screen.findByText("Next keys"));
    await screen.findByText(/Page 2/);
    expect(request.mock.calls[1][0].params).toEqual({q: "", page: 2, limit: 5});
    fireEvent.change(screen.getByLabelText("Search SSH keys"), {target: {value: "Bill"}});
    fireEvent.click(await screen.findByText("Use key · Billing"));
    expect(request.mock.calls[2][0].params).toEqual({q: "Bill", page: 1, limit: 5});
    expect(choose).toHaveBeenCalledWith(entry);
    expect(screen.queryByText(/Create shared key|Delete Billing|Share Billing/)).toBeNull();
});

it("creates a repository-bound key and leaves selection to the editor", async () => {
    request.mockImplementation(async r => r.method === "POST" ? {data: entry} : result);
    const choose = mount();
    fireEvent.change(screen.getByLabelText("New key name"), {target: {value: " Billing "}});
    fireEvent.click(screen.getByText("Create shared key"));
    await waitFor(() => expect((screen.getByLabelText("Search SSH keys") as HTMLInputElement).value).toBe("Billing"));
    expect(request).toHaveBeenCalledWith({url, method: "POST", data: {name: "Billing", repository: entry.repository}});
    expect(choose).not.toHaveBeenCalled();
});

it("grants and revokes team use and reports deletion conflicts", async () => {
    let granted = false;
    request.mockImplementation(async r => {
        if (r.url === roles) return {data: [{id: 5, kind: "team", name: "QA", role: granted ? "use" : ""}]};
        if (r.url === roles + "/team/5") {granted = r.method === "PUT"; return {status: 204};}
        if (r.method === "DELETE") throw {isAxiosError: true, response: {status: 409, data: "Key in use"}};
        return result;
    });
    mount();
    fireEvent.click(await screen.findByText("Share Billing"));
    const team = await screen.findByRole("checkbox") as HTMLInputElement;
    fireEvent.click(team);
    await waitFor(() => expect(team.checked && !team.matches(":disabled")).toBe(true));
    fireEvent.click(team);
    await waitFor(() => expect(team.checked).toBe(false));
    expect(granted).toBe(false);
    vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(screen.getByText("Delete Billing"));
    expect(request.mock.calls.some(([r]) => r.url === url + "/key-1")).toBe(false);
    fireEvent.click(screen.getByText("Delete Billing"));
    await screen.findByText("Key in use");
});

it("pins the selected repository and only sends its key ID on explicit save", async () => {
    auth.mockReturnValue({user: {role: "user", id: 3}});
    const client = new QueryClient({defaultOptions: {queries: {staleTime: Infinity}}});
    const settings = {repository: "git@example.org:old.git", branch: "main", file: "path.yaml", revision: "v1", publicKey: "old"};
    client.setQueryData(["openapiGit", "7"], settings);
    request.mockImplementation(async r => r.url === url ? result :
        {data: {...settings, ...r.data, publicKey: entry.publicKey, revision: "v2"}});
    render(<QueryClientProvider client={client}>
        <OpenAPIGitPanel project="7" hasDraft={false} published={false}/>
    </QueryClientProvider>);
    fireEvent.click(screen.getByText("Git repository settings"));
    fireEvent.click(screen.getByText("Browse SSH keys"));
    fireEvent.click(await screen.findByText("Use key · Billing"));
    const repo = screen.getByLabelText("SSH repository") as HTMLInputElement;
    expect(repo.value).toBe(entry.repository);
    expect(repo.readOnly).toBe(true);
    expect(request).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByText("Save Git settings"));
    await screen.findByText("Git settings saved.");
    expect(request.mock.calls[1][0]).toEqual({url: "/api/v1/projects/7/openapi-git", method: "PUT",
        params: {revision: "v1"}, data: {repository: entry.repository, keyId: entry.id, branch: "main", file: "path.yaml"}});
    fireEvent.click(screen.getByText("Use project key"));
    expect(repo.readOnly).toBe(false);
    fireEvent.click(screen.getByText("Discard Git changes"));
    expect(repo.readOnly).toBe(true);
});
