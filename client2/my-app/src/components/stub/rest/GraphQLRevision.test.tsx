import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import GraphQLSchemaPanel from "./GraphQLSchemaPanel";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => { cleanup(); request.mockReset(); });

function setup() {
    let revision = 1;
    request.mockImplementation(async ({params, method}) => {
        if (method === "PUT") {
            revision++;
            return {status: 204};
        }
        switch (params.view) {
            case "configuration": return {data: {revision: String(revision), document: "type Query { id: ID }", federated: false}};
            case "generation-configuration": return {data: {revision: String(revision), settings: {listSize: 3}}};
            case "recording": return {data: {enabled: false}};
            case "validation": return {data: {mode: "off"}};
            default: throw new Error("Unexpected query");
        }
    });
    const client = new QueryClient();
    render(<QueryClientProvider client={client}><GraphQLSchemaPanel project="7" /></QueryClientProvider>);
    return client;
}

it("uses the new generation revision after recording changes", async () => {
    const client = setup();
    await screen.findByLabelText("Items per list");
    fireEvent.click(screen.getByLabelText(/Record GraphQL queries/));
    await waitFor(() => expect(client.getQueryData(["graphqlGeneration", "/api/v1/projects/7/graphql-schema"]))
        .toMatchObject({revision: "2"}));
    fireEvent.change(screen.getByLabelText("Items per list"), {target: {value: "4"}});
    fireEvent.click(screen.getByText("Save generation settings"));
    await screen.findByText("Generation settings saved.");
    expect(request).toHaveBeenCalledWith(expect.objectContaining({
        method: "PUT", params: {view: "generation", revision: "2"}, data: expect.objectContaining({listSize: 4}),
    }));
});

it("keeps an unsaved generation draft and reports the conflict when validation changes", async () => {
    setup();
    const size = await screen.findByLabelText("Items per list") as HTMLInputElement;
    fireEvent.change(size, {target: {value: "8"}});
    fireEvent.change(screen.getByLabelText("GraphQL validation mode"), {target: {value: "hard"}});
    await screen.findByText(/saved generation settings changed/);
    expect(size.value).toBe("8");
    expect((screen.getByText("Save generation settings") as HTMLButtonElement).disabled).toBe(true);
});
