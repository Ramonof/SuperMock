import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import ProjectSharing from "./ProjectSharing";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); });

function open() {
    render(<QueryClientProvider client={new QueryClient()}><ProjectSharing project="41"/></QueryClientProvider>);
    expect(request).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Project access"));
}

const directory = (role?: string) => ({data: {role: "admin", subjects: [
    {id: 3, kind: "team", name: "QA", role},
    {id: 3, kind: "user", name: "alice"},
    {id: 0, kind: "workspace", name: "Everyone in this workspace"},
]}});

it("updates the selected team and refreshes after grant and revocation", async () => {
    request.mockResolvedValueOnce(directory()).mockResolvedValueOnce({}).mockResolvedValueOnce(directory("write"))
        .mockResolvedValueOnce({}).mockResolvedValueOnce(directory());
    open();
    const team = await screen.findByLabelText("team · QA") as HTMLSelectElement;
    fireEvent.change(screen.getByLabelText("Find recipient"), {target: {value: "qa"}});
    expect(screen.queryByLabelText("user · alice")).toBeNull();
    fireEvent.change(team, {target: {value: "write"}});
    await waitFor(() => expect(team.value).toBe("write"));
    expect(request).toHaveBeenCalledWith({url: "/api/v1/projects/41/roles/team/3", method: "PUT", data: {role: "write"}});
    fireEvent.change(team, {target: {value: ""}});
    await waitFor(() => expect(request).toHaveBeenCalledTimes(5));
    expect(request).toHaveBeenCalledWith(expect.objectContaining({url: "/api/v1/projects/41/roles/team/3", method: "DELETE"}));
    await waitFor(() => expect(team.value).toBe(""));
});

it("requires confirmation before sharing with all current and future accounts", async () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    request.mockResolvedValue(directory());
    open();
    const all = await screen.findByLabelText("Everyone in this workspace");
    fireEvent.change(all, {target: {value: "read"}});
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledTimes(1);
    fireEvent.change(all, {target: {value: "read"}});
    await waitFor(() => expect(request).toHaveBeenCalledTimes(3));
    expect(request).toHaveBeenCalledWith({url: "/api/v1/projects/41/roles/workspace", method: "PUT", data: {role: "read"}});
});

it.each(["read", "write"])("shows existing assignments without edit controls for %s", async role => {
    request.mockResolvedValue({data: {role, subjects: [{kind: "team", id: 1, name: "Staff", role: "read"}]}});
    open();
    await screen.findByText("team · Staff · Read");
    expect(screen.queryByText("HTTP mock authentication")).toBeNull();
    expect(screen.queryByRole("combobox")).toBeNull();
});

it("removes editing controls after the current user loses access", async () => {
    request.mockResolvedValueOnce(directory()).mockRejectedValue(new Error("denied"));
    open();
    fireEvent.change(await screen.findByLabelText("user · alice"), {target: {value: "admin"}});
    await screen.findByText("Could not load project access. Check your permissions.");
    expect(screen.queryByRole("combobox")).toBeNull();
});

async function openAuth() {
    request.mockResolvedValueOnce(directory()).mockResolvedValueOnce({data: {type: "none"}});
    open();
    fireEvent.click(await screen.findByRole("button", {name: "HTTP mock authentication"}));
    await screen.findByText("Enable HTTP Basic");
}
const settings = "/api/v1/projects/41/settings/mock-auth";
const basic = {type: "basic", username: "robot"};
function submit(password: string, button = "Enable HTTP Basic") {
    fireEvent.change(screen.getByLabelText("Mock username"), {target: {value: "robot"}});
    fireEvent.change(screen.getByLabelText("New mock password"), {target: {value: password}});
    fireEvent.click(screen.getByText(button));
}

it("saves and rotates credentials without retaining passwords, and confirms public access", async () => {
    await openAuth();
    request.mockResolvedValueOnce({data: basic}).mockResolvedValueOnce({data: basic}).mockResolvedValueOnce({});
    submit("first");
    await screen.findByText("HTTP Basic enabled for robot");
    expect(request).toHaveBeenLastCalledWith({url: settings, method: "PUT", data: {...basic, password: "first"}});
    expect((screen.getByLabelText("New mock password") as HTMLInputElement).value).toBe("");
    submit("second", "Replace credentials");
    await screen.findByText("Credentials saved.");
    expect(request).toHaveBeenLastCalledWith({url: settings, method: "PUT", data: {...basic, password: "second"}});
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    fireEvent.click(screen.getByText("Disable authentication"));
    expect(confirm).toHaveBeenCalledTimes(1);
    expect(request).toHaveBeenCalledTimes(4);
    fireEvent.click(screen.getByText("Disable authentication"));
    await screen.findByText("Enable HTTP Basic");
    expect(request).toHaveBeenLastCalledWith({url: settings, method: "DELETE"});
});

it("checks the UTF-8 password limit and clears the input even on failure", async () => {
    await openAuth();
    submit("я".repeat(37));
    await screen.findByText("Password must be at most 72 bytes.");
    expect(request).toHaveBeenCalledTimes(2);
    request.mockRejectedValueOnce(new Error("sensitive details"));
    submit("try-again");
    await screen.findByText(/Could not save HTTP mock/);
    expect(screen.queryByText(/sensitive details/)).toBeNull();
    expect((screen.getByLabelText("New mock password") as HTMLInputElement).value).toBe("");
});

it("sets a custom credential header and does not reuse a Basic password as a matcher", async () => {
    await openAuth();
    fireEvent.change(screen.getByLabelText("New mock password"), {target: {value: "old-password"}});
    fireEvent.change(screen.getByLabelText("Authentication method"), {target: {value: "header"}});
    const expected = screen.getByLabelText("Expected header value") as HTMLInputElement;
    expect(expected.value).toBe("");
    fireEvent.change(screen.getByLabelText("Credential header"), {target: {value: "X-Gateway"}});
    fireEvent.change(screen.getByLabelText("Header condition"), {target: {value: "matches"}});
    fireEvent.change(expected, {target: {value: "test-[0-9]+"}});
    const policy = {type: "header", header: "X-Gateway"};
    request.mockResolvedValueOnce({data: policy});
    fireEvent.click(screen.getByText("Enable header match"));
    await screen.findByText("Header match enabled for X-Gateway");
    expect(request).toHaveBeenLastCalledWith({url: settings, method: "PUT", data: {...policy, matcher: {matches: "test-[0-9]+"}}});
    expect((screen.getByLabelText("Expected header value") as HTMLInputElement).value).toBe("");
});

it("saves an issuer with all required audiences and a custom JWT header", async () => {
    await openAuth();
    fireEvent.change(screen.getByLabelText("Authentication method"), {target: {value: "oidc"}});
    expect(screen.queryByLabelText("New mock password")).toBeNull();
    const data = {type: "oidc", issuer: "https://id.example", header: "X-JWT", audiences: ["orders", "stock"]};
    fireEvent.change(screen.getByLabelText("Issuer URL"), {target: {value: data.issuer}});
    fireEvent.change(screen.getByLabelText("JWT header"), {target: {value: data.header}});
    fireEvent.change(screen.getByLabelText(/Required audiences/), {target: {value: "orders \n\nstock"}});
    request.mockResolvedValueOnce({data});
    fireEvent.click(screen.getByText("Enable OpenID Connect"));
    await screen.findByText("OpenID Connect enabled for https://id.example via X-JWT");
    expect(request).toHaveBeenLastCalledWith({url: settings, method: "PUT", data});
    expect((screen.getByLabelText(/Required audiences/) as HTMLTextAreaElement).value).toBe("orders\nstock");
});
