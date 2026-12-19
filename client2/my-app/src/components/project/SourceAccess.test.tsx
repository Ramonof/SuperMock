import {cleanup, fireEvent, render, screen} from "@testing-library/react";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {afterEach, expect, it, vi} from "vitest";
import SourceAccess from "./SourceAccess";

const request = vi.hoisted(() => vi.fn());
vi.mock("@/utils/request", () => ({default: request}));
vi.mock("@/main", () => ({BASE_URL: "/api/v1"}));
afterEach(() => {cleanup(); request.mockReset();});

function openDirectory() {
    render(<QueryClientProvider client={new QueryClient()}><SourceAccess /></QueryClientProvider>);
    fireEvent.click(screen.getByText("Data source access"));
}

it("clears selection when paging and restarts searches from the first page", async () => {
    const page = (id: number) => ({data: {dataSources: [{id, projectId: 4, name: "item" + id, kind: "csv", role: "viewer"}],
        meta: {page: id, total: 21, totalPages: 2}}});
    request.mockResolvedValueOnce(page(1)).mockResolvedValueOnce(page(2))
        .mockResolvedValueOnce({data: {dataSources: [], meta: {total: 0, page: 1, totalPages: 0}}})
        .mockResolvedValueOnce(page(1));
    openDirectory();
    fireEvent.change(await screen.findByLabelText("Data source"), {target: {value: "1"}});
    screen.getByText("Read CSV");
    fireEvent.click(screen.getByText("Next"));
    await screen.findByText("Project 4 · item2 (csv)");
    expect(screen.queryByText("Read CSV")).toBeNull();
    expect(request).toHaveBeenLastCalledWith(expect.objectContaining({params: {page: 2, limit: 20, q: ""}}));
    fireEvent.change(screen.getByLabelText("Source name contains"), {target: {value: "  No&Name  "}});
    fireEvent.click(screen.getByText("Find sources"));
    await screen.findByText("No matching sources.");
    expect(request).toHaveBeenLastCalledWith(expect.objectContaining({params: {page: 1, limit: 20, q: "No&Name"}}));
    fireEvent.click(screen.getByText("Clear search"));
    await screen.findByText("Project 4 · item1 (csv)");
});

it("allows returning from a page emptied by a deletion", async () => {
    request.mockResolvedValueOnce({data: {dataSources: [], meta: {total: 21, totalPages: 2}}})
        .mockResolvedValueOnce({data: {dataSources: [], meta: {total: 20, totalPages: 1}}})
        .mockResolvedValueOnce({data: {dataSources: [], meta: {total: 0, totalPages: 0}}});
    openDirectory();
    fireEvent.click(await screen.findByText("Next"));
    await screen.findByText("This page is empty.");
    fireEvent.click(screen.getByText("Previous"));
    await screen.findByText("No data sources shared with you.");
    expect(request).toHaveBeenLastCalledWith(expect.objectContaining({params: {page: 1, limit: 20, q: ""}}));
});
