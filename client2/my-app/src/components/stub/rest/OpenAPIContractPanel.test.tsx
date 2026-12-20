import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import OpenAPIContractPanel from "./OpenAPIContractPanel";
import { operationSelection, type OperationTarget } from "./operationSelection";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
vi.mock("./OpenAPIGitPanel", () => ({default: () => null}));
afterEach(() => { cleanup(); request.mockReset(); });

function panel(portalSecurity?: string, target?: OperationTarget, document = "openapi: 3.0.3") {
    const client = new QueryClient({defaultOptions: {queries: {staleTime: Infinity}}});
    client.setQueryData(["openapiContract", "7", "editor"], {
        enabled: true, document, revision: "9", mode: "soft",
        publicDocumentation: true, portalSecurity, validateResponses: false,
        generateDefaults: false, generateStubs: false, generateDocument: false,
    });
    const view = (next?: OperationTarget) => <QueryClientProvider client={client}>
        <OpenAPIContractPanel project="7" target={next} />
    </QueryClientProvider>;
    const result = render(view(target));
    return (next: OperationTarget) => result.rerender(view(next));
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

const jump = { project: "7", revision: "9", operation: {
    method: "POST", path: "/orders", responses: ["201"], line: 3, column: 5,
} };

it("selects the declared method after CRLF normalization without writing the document", async () => {
    panel(undefined, jump, "paths:\r\n  /orders:\r\n    post: {}");
    const editor = await screen.findByLabelText("OpenAPI document") as HTMLTextAreaElement;
    expect(document.activeElement).toBe(editor);
    expect(editor.value.slice(editor.selectionStart, editor.selectionEnd)).toBe("post");
    expect(request).not.toHaveBeenCalled();
});

it("converts Unicode columns in one-line JSON to textarea offsets and checks the method", () => {
    const prefix = '{"🌿":1,"/orders":{';
    const text = prefix + '"post":{}}}';
    const operation = {...jump.operation, line: 1, column: Array.from(prefix).length + 1};
    expect(operationSelection(text, operation)).toEqual({start: prefix.length + 1, end: prefix.length + 5});
    expect(operationSelection(text, {...operation, method: "PUT"})).toBeUndefined();
    expect(operationSelection(text, {...operation, line: 2})).toBeUndefined();
});

it("preserves the current unsaved document and refuses coordinates from a different revision", async () => {
    const select = panel();
    select({...jump, revision:"8"});
    expect((await screen.findByRole("alert")).textContent).toContain("contract changed");
    expect(screen.queryByLabelText("OpenAPI document")).toBeNull();
    fireEvent.click(screen.getByText("Edit saved document"));
    const editor = screen.getByLabelText("OpenAPI document") as HTMLTextAreaElement;
    fireEvent.change(editor, {target: {value: "keep this draft"}});
    select(jump);
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("draft is unchanged"));
    expect(editor.value).toBe("keep this draft");
    expect(request).not.toHaveBeenCalled();
});
