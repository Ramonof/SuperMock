import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import OpenAPIGitPanel from "./OpenAPIGitPanel";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => { cleanup(); request.mockReset(); });

const settings = {repository:"git@host:api", branch:"main", file:"api.yaml", publicKey:"ssh-ed25519 test", revision:"git-1"};
function panel(hasDraft = false) {
    const client = new QueryClient();
    client.setQueryData(["openapiGit", "7"], settings);
    render(<QueryClientProvider client={client}>
        <OpenAPIGitPanel project="7" revision="12" hasDraft={hasDraft} published={true}/>
    </QueryClientProvider>);
}

it("protects a contract draft from pull and push", () => {
    panel(true);
    for (const action of ["Pull OpenAPI", "Push OpenAPI"]) {
        const button = screen.getByText(action) as HTMLButtonElement;
        expect(button.disabled).toBe(true);
    }
    expect(request).not.toHaveBeenCalled();
});

it("requires an explicit decision on a conflict and never reuses a cancelled confirmation", async () => {
    const conflict = {isAxiosError:true, response:{status:409, data:{code:"git_conflict", token:"first"}}};
    request.mockRejectedValueOnce(conflict).mockRejectedValueOnce({
        ...conflict, response:{status:409, data:{code:"git_conflict", token:"second"}},
    }).mockResolvedValueOnce({status:204});
    panel();
    fireEvent.click(screen.getByText("Push OpenAPI"));
    fireEvent.click(await screen.findByText("Cancel sync"));
    expect(request).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByText("Push OpenAPI"));
    fireEvent.click(await screen.findByText("Commit replacement"));
    await waitFor(() => expect(request).toHaveBeenCalledTimes(3));
    expect(request.mock.calls[1][0].params.confirmation).toBeUndefined();
    expect(request.mock.calls[2][0].params).toEqual({action:"push", confirmation:"second", revision:"git-1", contractRevision:"12"});
    await screen.findByText("Contract pushed to Git.");
});
