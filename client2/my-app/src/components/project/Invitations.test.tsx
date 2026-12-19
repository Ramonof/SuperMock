import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import Invitations from "./Invitations";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => { cleanup(); request.mockReset(); vi.restoreAllMocks(); });

const url = "/api/v1/organisations/self/invitations";
const address = "alice@example.org";
const token = "z".repeat(43);
const item = {id: "abc", recipientEmailAddress: address, role: "organisation_admin", expiresAt: "2027-01-01T00:00:00Z"};

async function open() {
    const client = new QueryClient();
    request.mockResolvedValue({data: {invitations: [], meta: {total: 0, totalPages: 0}}});
    render(<QueryClientProvider client={client}><Invitations/></QueryClientProvider>);
    expect(request).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText("Invite members"));
    await screen.findByText(/0 pending invitations/);
    fireEvent.change(screen.getByLabelText("Recipient email"), {target: {value: address}});
    return client;
}

it("confirms admin access, keeps the token out of the cache and clears the link on revoke", async () => {
    const client = await open();
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValue(true);
    fireEvent.change(screen.getByLabelText("Invitation role"), {target: {value: item.role}});
    fireEvent.click(screen.getByText("Create invitation"));
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining(address));
    expect(request).toHaveBeenCalledTimes(1);
    request.mockResolvedValueOnce({data: {invitation: item, invitationToken: token}})
        .mockResolvedValueOnce({data: {invitations: [item], meta: {total: 1, totalPages: 1}}});
    fireEvent.click(screen.getByText("Create invitation"));
    const link = await screen.findByLabelText("Invitation link") as HTMLInputElement;
    expect(link.value).toBe(window.location.origin + "/login#invite=" + token);
    expect(request).toHaveBeenCalledWith({url, method: "POST",
        data: {invitation: {recipientEmailAddress: address, role: item.role}}});
    expect(JSON.stringify(client.getQueriesData({}))).not.toContain(token);
    fireEvent.click(await screen.findByText("Revoke"));
    await screen.findByText("Invitation revoked.");
    expect(request).toHaveBeenCalledWith({url: url + "/abc", method: "DELETE"});
    expect(screen.queryByLabelText("Invitation link")).toBeNull();
});

it("filters pending invitations and resets pagination", async () => {
    await open();
    request.mockResolvedValue({data: {invitations: [item], meta: {total: 22, totalPages: 2}}});
    fireEvent.click(screen.getByText("Find invitations"));
    await screen.findByText(/Page 1 of 2/);
    fireEvent.click(screen.getByText("Next invitations"));
    await screen.findByText(/Page 2 of 2/);
    fireEvent.change(screen.getByLabelText("Email contains"), {target: {value: "  alice  "}});
    fireEvent.click(screen.getByText("Find invitations"));
    await waitFor(() => expect(request).toHaveBeenCalledWith(expect.objectContaining({url, params: {q: "alice", page: 1, limit: 20}})));
});

it("confirms delivery without displaying a shareable link in email mode", async () => {
    await open();
    request.mockResolvedValueOnce({data: {invitation: item, delivery: "email"}});
    fireEvent.click(screen.getByText("Create invitation"));
    await screen.findByText("Invitation sent to " + address + ".");
    expect(screen.queryByLabelText("Invitation link")).toBeNull();
});

it("reports mail failure and allows a retry", async () => {
    await open();
    request.mockRejectedValueOnce({isAxiosError: true, response: {status: 502}});
    fireEvent.click(screen.getByText("Create invitation"));
    await screen.findByText(/Email delivery failed/);
    expect(screen.queryByLabelText("Invitation link")).toBeNull();
    expect((screen.getByLabelText("Recipient email") as HTMLInputElement).value).toBe(address);
});

it("loads resources on demand, confirms team administration and clears grants for the next invitation", async () => {
    await open();
    request.mockResolvedValueOnce({data: {teams: [{id: 7, name: "Delivery"}]}})
        .mockResolvedValueOnce({data: [{id: 23, name: "Payments"}]});
    fireEvent.click(screen.getByLabelText("Add to a team"));
    await screen.findByText("Delivery");
    fireEvent.change(screen.getByLabelText("Invitation team"), {target: {value: "7"}});
    fireEvent.change(screen.getByLabelText("Invited team role"), {target: {value: "admin"}});
    fireEvent.click(screen.getByLabelText("Grant project access"));
    await screen.findByText("Payments");
    fireEvent.change(screen.getByLabelText("Invitation project"), {target: {value: "23"}});
    const confirm = vi.spyOn(window, "confirm").mockReturnValueOnce(false).mockReturnValue(true);
    fireEvent.click(screen.getByText("Create invitation"));
    expect(confirm).toHaveBeenCalledWith(expect.stringContaining("the selected team"));
    expect(request).toHaveBeenCalledTimes(3);
    request.mockResolvedValueOnce({data: {invitation: item, delivery: "email"}});
    fireEvent.click(screen.getByText("Create invitation"));
    expect(request).toHaveBeenCalledWith({url, method: "POST", data: {invitation: {
        recipientEmailAddress: address, role: "organisation_member", teamId: 7, teamRole: "admin",
        projectId: 23, projectRole: "read",
    }}});
    await screen.findByText("Invitation sent to " + address + ".");
    expect(screen.queryByLabelText("Invitation team")).toBeNull();
    expect(screen.queryByLabelText("Invitation project")).toBeNull();
});

it("omits a project when its selection is switched off", async () => {
    await open();
    request.mockResolvedValueOnce({data: [{id: 23, name: "Payments"}]});
    fireEvent.click(screen.getByLabelText("Grant project access"));
    await screen.findByText("Payments");
    fireEvent.change(screen.getByLabelText("Invitation project"), {target: {value: "23"}});
    fireEvent.click(screen.getByLabelText("Grant project access"));
    request.mockResolvedValueOnce({data: {invitation: item, delivery: "email"}});
    fireEvent.click(screen.getByText("Create invitation"));
    await screen.findByText("Invitation sent to " + address + ".");
    expect(request).toHaveBeenCalledWith({url, method: "POST",
        data: {invitation: {recipientEmailAddress: address, role: "organisation_member"}}});
});
