import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import Teams from "./Teams";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => { cleanup(); request.mockReset(); });

function openTeams() {
    render(<QueryClientProvider client={new QueryClient()}><Teams /></QueryClientProvider>);
    expect(request).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Teams"));
}

it("uses persistent IDs to add and remove a member and reloads the directory", async () => {
    const directory = (members: number[]) => ({data: {teams: [{id: 42, name: "QA", members}], users: [{id: 8, username: "alex"}]}});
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
    await screen.findByText("Only administrators can manage teams.");
    expect(screen.queryByLabelText("Team name")).toBeNull();
});
