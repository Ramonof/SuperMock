import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import OpenAPIContractPanel from "./OpenAPIContractPanel";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("./OpenAPIGitPanel", () => ({default: () => null}));
afterEach(() => { cleanup(); request.mockReset(); });

function panel(portalSecurity?: string) {
    const client = new QueryClient({defaultOptions: {queries: {staleTime: Infinity}}});
    client.setQueryData(["openapiContract", "7", "editor"], {
        enabled: true, document: "openapi: 3.0.3", revision: "9", mode: "soft",
        publicDocumentation: true, portalSecurity, validateResponses: false,
        generateDefaults: false, generateStubs: false, generateDocument: false,
    });
    render(<QueryClientProvider client={client}><OpenAPIContractPanel project="7" /></QueryClientProvider>);
}

it("does not offer SSO when the server cannot enforce portal security", () => {
    panel();
    expect(screen.queryByLabelText("Documentation access")).toBeNull();
    expect(screen.getByText(/Anyone with the link can read/)).toBeTruthy();
});

it("retains SSO when saving unrelated validation options", async () => {
    request.mockResolvedValueOnce({status: 204}).mockResolvedValue({data: {
        enabled: true, document: "openapi: 3.0.3", revision: "10", mode: "hard",
        publicDocumentation: true, portalSecurity: "OIDC", validateResponses: false,
        generateDefaults: false, generateStubs: false, generateDocument: false,
    }});
    panel("OIDC");
    expect(screen.getByRole("link").getAttribute("href")).toBe("/portal/7");
    fireEvent.change(screen.getByLabelText("Validation mode"), {target: {value: "hard"}});
    fireEvent.click(screen.getByText("Apply contract"));
    await waitFor(() => expect(request).toHaveBeenCalled());
    expect(request.mock.calls[0][0].params).toMatchObject({portalSecurity: "OIDC", publicDocumentation: true, mode: "hard", revision: "9"});
});

it("shows the publication warning when changing to anonymous access", () => {
    panel("OIDC");
    fireEvent.change(screen.getByLabelText("Documentation access"), {target: {value: "NONE"}});
    expect(screen.getByText(/Anyone with the link can read/)).toBeTruthy();
    expect(screen.getByRole("link").getAttribute("href")).toBe("/portal/7");
});
