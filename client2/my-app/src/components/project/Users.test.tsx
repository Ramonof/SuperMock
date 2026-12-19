import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import Users from "./Users";

const {request, auth} = vi.hoisted(() => ({request: vi.fn(), auth: vi.fn()}));
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("@/context/auth", () => ({useAuth: auth}));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); });

function renderUsers(role = "admin") {
    auth.mockReturnValue({user: {id: 8, role}});
    render(<QueryClientProvider client={new QueryClient()}><Users/></QueryClientProvider>);
    expect(request).not.toHaveBeenCalled();
}

async function open() {
    request.mockResolvedValue({data: {users: [{id: "8", username: "operator", emailAddress: "", role: "admin"}],
        meta: {total: 25, totalPages: 2, page: 1}}});
    renderUsers();
    fireEvent.click(screen.getByText("Users"));
    await screen.findByText("operator · admin");
}

function fill(password: string) {
    fireEvent.change(screen.getByLabelText("New username"), {target: {value: "  alice  "}});
    fireEvent.change(screen.getByLabelText("New password"), {target: {value: password}});
}

it("keeps account management hidden for regular users", () => {
    renderUsers("user");
    expect(screen.queryByText("Users")).toBeNull();
});

it("creates a regular user by default, clears credentials and finds the new account", async () => {
    await open();
    fill("a test password");
    fireEvent.click(screen.getByText("Create account"));
    await screen.findByText("Created alice.");
    expect(request).toHaveBeenCalledWith({url: "/api/v1/users", method: "POST",
        data: {username: "alice", password: "a test password", role: "user"}});
    expect((screen.getByLabelText("New password") as HTMLInputElement).value).toBe("");
    await waitFor(() => expect(request).toHaveBeenCalledWith(expect.objectContaining({params: {q: "alice", page: 1, limit: 20}})));
});

it("checks UTF-8 length and asks before granting administrator rights", async () => {
    await open();
    fill("ю".repeat(37));
    fireEvent.click(screen.getByText("Create account"));
    await screen.findByRole("alert");
    expect(request).toHaveBeenCalledTimes(1);
    fill("ю".repeat(6));
    fireEvent.change(screen.getByLabelText("Workspace role"), {target: {value: "admin"}});
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(screen.getByText("Create account"));
    expect(confirm).toHaveBeenCalledOnce();
    expect(request).toHaveBeenCalledTimes(1);
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 409}});
    fireEvent.click(screen.getByText("Create account"));
    await screen.findByText("This username is already in use.");
    expect(request).toHaveBeenCalledTimes(2);
});

it("returns to the first page when the username filter changes", async () => {
    await open();
    fireEvent.click(screen.getByText("Next users"));
    await screen.findByText("25 accounts · Page 2 of 2");
    fireEvent.change(screen.getByLabelText("Username or shared email contains"), {target: {value: "OP"}});
    fireEvent.click(screen.getByText("Find users"));
    await waitFor(() => expect(request).toHaveBeenCalledWith(expect.objectContaining({params: {q: "OP", page: 1, limit: 20}})));
});

async function openWithMember() {
    request.mockResolvedValue({data: {users: [
        {id: "7", username: "alex", emailAddress: "shared@example.org", role: "user"}, {id: "8", username: "operator", emailAddress: "", role: "admin"}],
        meta: {total: 2, totalPages: 1, page: 1}}});
    renderUsers();
    fireEvent.click(screen.getByText("Users"));
    return screen.findByRole("button", {name: "Delete account alex"});
}

it("requires confirmation and targets only the selected regular account by id", async () => {
    const button = await openWithMember();
    expect(screen.queryByRole("button", {name: "Delete account operator"})).toBeNull();
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(button);
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("alex"));
    expect(request).toHaveBeenCalledTimes(1);
    request.mockResolvedValueOnce({status: 204}).mockResolvedValue({data: {users: [], meta: {total: 0, totalPages: 0, page: 1}}});
    fireEvent.click(button);
    await screen.findByText("Deleted alex.");
    expect(request).toHaveBeenCalledWith({method: "DELETE", url: "/api/v1/users/7"});
    await waitFor(() => expect(screen.queryByText("alex · user")).toBeNull());
});

it("keeps the login when removing a member from the organisation", async () => {
    await openWithMember();
    const remove = screen.getByRole("button", {name: "Remove from organisation alex"});
    expect(screen.queryByRole("button", {name: "Remove from organisation operator"})).toBeNull();
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(remove);
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("empty personal workspace"));
    expect(request).toHaveBeenCalledTimes(1);
    request.mockResolvedValueOnce({status: 204}).mockResolvedValue({data: {users: [], meta: {total: 0, totalPages: 0, page: 1}}});
    fireEvent.click(remove);
    await screen.findByText("Removed alex from this organisation.");
    expect(request).toHaveBeenCalledWith({method: "DELETE", url: "/api/v1/organisations/self/members/7"});
    expect(request).not.toHaveBeenCalledWith({method: "DELETE", url: "/api/v1/users/7"});
});

it("keeps the account visible if removal fails and permits a retry", async () => {
    const button = await openWithMember();
    vi.spyOn(window, "confirm").mockReturnValue(true);
    request.mockRejectedValueOnce(new Error("private"));
    fireEvent.click(button);
    expect((await screen.findByRole("alert")).textContent).toContain("Could not delete");
    expect(screen.queryByText("private")).toBeNull();
    expect((button as HTMLButtonElement).disabled).toBe(false);
});

it("links an identity only after showing the account and role, then revokes the exact link", async () => {
    await openWithMember();
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 404}});
    fireEvent.click(screen.getByRole("button", {name: "Manage SSO for alex"}));
    const issuer = "https://login.example.org/tenant";
    const subject = "External|42";
    const id = "9007199254740993";
    const url = "/api/v1/users/7/oidc";
    fireEvent.change(await screen.findByLabelText("OIDC issuer"), {target: {value: issuer}});
    fireEvent.change(screen.getByLabelText("OIDC subject"), {target: {value: subject}});
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValue(true);
    const link = screen.getByRole("button", {name: "Link SSO"});
    fireEvent.click(link);
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("alex (user)"));
    expect(request).toHaveBeenCalledTimes(2);
    request.mockResolvedValueOnce({data: {issuer, subject, id}});
    fireEvent.click(link);
    await screen.findByText("Subject · " + subject);
    expect(request).toHaveBeenCalledWith({url, method: "PUT", data: {issuer, subject}});
    request.mockResolvedValueOnce({status: 204});
    fireEvent.click(screen.getByRole("button", {name: "Unlink SSO"}));
    await screen.findByLabelText("OIDC subject");
    expect(request).toHaveBeenCalledWith({url, method: "DELETE", params: {id}});
});

it("does not offer to change links after a failed lookup", async () => {
    await open();
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 500}});
    fireEvent.click(screen.getByRole("button", {name: "Manage SSO for operator"}));
    await screen.findByText("Retry");
    expect(screen.queryByLabelText("OIDC subject")).toBeNull();
    expect(screen.queryByRole("button", {name: "Unlink SSO"})).toBeNull();
});

it("displays shared addresses and searches only the organisation directory", async () => {
    await openWithMember();
    expect(screen.getByText("shared@example.org")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Username or shared email contains"), {target: {value: "  @example.org  "}});
    fireEvent.click(screen.getByText("Find users"));
    await waitFor(() => expect(request).toHaveBeenCalledWith(expect.objectContaining({
        url: "/api/v1/organisations/self/users", params: {q: "@example.org", page: 1, limit: 20},
    })));
});

it("confirms elevation, then refreshes the exact member and offers demotion", async () => {
    await openWithMember();
    const grant = screen.getByRole("button", {name: "Make administrator alex"});
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValue(true);
    fireEvent.click(grant);
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("existing API tokens"));
    expect(request).toHaveBeenCalledTimes(1);
    request.mockResolvedValueOnce({status: 204}).mockResolvedValue({data: {
        users: [{id: "7", username: "alex", role: "admin", emailAddress: ""}],
        meta: {total: 1, totalPages: 1, page: 1},
    }});
    fireEvent.click(grant);
    await screen.findByRole("button", {name: "Make member alex"});
    expect(request).toHaveBeenCalledWith({method: "PUT", url: "/api/v1/organisations/self/members/7/role",
        data: {role: "organisation_admin"}});
    expect(screen.queryByRole("button", {name: "Delete account alex"})).toBeNull();
});

it("explains why the last administrator cannot give up access", async () => {
    await open();
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(true);
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 409}});
    fireEvent.click(screen.getByRole("button", {name: "Make member operator"}));
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("your own administrator access"));
    await screen.findByText(/before removing the last administrator/);
    expect(request).toHaveBeenCalledWith({method: "PUT", url: "/api/v1/organisations/self/members/8/role",
        data: {role: "organisation_member"}});
});
