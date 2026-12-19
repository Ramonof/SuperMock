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
    expect(screen.queryByRole("combobox")).toBeNull();
});

it("removes editing controls after the current user loses access", async () => {
    request.mockResolvedValueOnce(directory()).mockRejectedValue(new Error("denied"));
    open();
    fireEvent.change(await screen.findByLabelText("user · alice"), {target: {value: "admin"}});
    await screen.findByText("Could not load project access. Check your permissions.");
    expect(screen.queryByRole("combobox")).toBeNull();
});
