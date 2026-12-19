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
    auth.mockReturnValue({user: {role}});
    render(<QueryClientProvider client={new QueryClient()}><Users/></QueryClientProvider>);
    expect(request).not.toHaveBeenCalled();
}

async function open() {
    request.mockResolvedValue({data: {users: [{id: 8, user: "operator", role: "admin"}],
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
    fireEvent.change(screen.getByLabelText("Username contains"), {target: {value: "OP"}});
    fireEvent.click(screen.getByText("Find users"));
    await waitFor(() => expect(request).toHaveBeenCalledWith(expect.objectContaining({params: {q: "OP", page: 1, limit: 20}})));
});
