import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import Teams from "./Teams";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); });

function openTeams() {
    render(<QueryClientProvider client={new QueryClient()}><Teams /></QueryClientProvider>);
    expect(request).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Teams"));
}

it("uses persistent IDs to add and remove a member and reloads the directory", async () => {
    const directory = (members: number[]) => ({data: {teams: [{id: 42, name: "QA", members, canManage: true, administrators: []}], users: [{id: 8, username: "alex"}]}});
    request.mockResolvedValueOnce(directory([])).mockResolvedValueOnce({}).mockResolvedValueOnce(directory([8]))
        .mockResolvedValueOnce({}).mockResolvedValueOnce(directory([]));
    openTeams();
    fireEvent.click(await screen.findByText("QA (0)"));
    const member = screen.getByLabelText("alex") as HTMLInputElement;
    fireEvent.click(member);
    await waitFor(() => expect(member.checked).toBe(true));
    expect(request).toHaveBeenCalledWith(expect.objectContaining({method: "PUT", url: "/api/v1/teams/42/members/8"}));
    fireEvent.click(member);
    await waitFor(() => expect(request).toHaveBeenCalledTimes(5));
    expect(request).toHaveBeenCalledWith(expect.objectContaining({method: "DELETE", url: "/api/v1/teams/42/members/8"}));
    await waitFor(() => expect(member.checked).toBe(false));
});

it("hides the team editor when access is denied", async () => {
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 403}});
    openTeams();
    await screen.findByText("You no longer have access to the team directory.");
    expect(screen.queryByLabelText("Team name")).toBeNull();
});

it("shows a read-only roster without team management controls", async () => {
    request.mockResolvedValue({data: {teams: [{id: 9, name: "Ops", members: [3, 4], administrators: [3], canManage: false}],
        users: [{id: 3, username: "alex"}, {id: 4, username: "beth"}, {id: 5, username: "other"}]}});
    openTeams();
    fireEvent.click(await screen.findByText("Ops (2)"));
    expect(screen.getByText("alex · Administrator")).toBeTruthy();
    expect(screen.getByText("beth · Member")).toBeTruthy();
    expect(screen.queryByText("other")).toBeNull();
    expect(screen.queryByText("Delete Ops")).toBeNull();
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.getByText("Create team")).toBeTruthy();
});

it("asks for confirmation before delegating team administration", async () => {
    const team = (administrators: number[]) => ({data: {
        teams: [{id: 9, name: "Ops", members: [4], administrators, canManage: true}],
        users: [{id: 4, username: "beth"}],
    }});
    request.mockResolvedValueOnce(team([])).mockResolvedValueOnce({}).mockResolvedValueOnce(team([4]));
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValueOnce(true);
    openTeams();
    fireEvent.click(await screen.findByText("Ops (1)"));
    const role = screen.getByLabelText("Team role for beth in Ops") as HTMLSelectElement;
    fireEvent.change(role, {target: {value: "team_admin"}});
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("beth"));
    expect(request).toHaveBeenCalledTimes(1);
    fireEvent.change(role, {target: {value: "team_admin"}});
    await waitFor(() => expect(role.value).toBe("team_admin"));
    expect(request).toHaveBeenCalledWith({method: "POST", url: "/api/v1/teams/9/members",
        data: {member: {memberId: "4", permissionFriendlyId: "team_admin"}}});
});
