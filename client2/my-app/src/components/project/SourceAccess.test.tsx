import {cleanup, fireEvent, render, screen} from "@testing-library/react";
import {QueryClient, QueryClientProvider} from "@tanstack/react-query";
import {afterEach, expect, it, vi} from "vitest";
import { ShortcutButton, ShortcutProvider } from "../generic/Shortcuts";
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
    request.mockResolvedValueOnce(page(1)).mockResolvedValueOnce({data: {dataSource: {version: 1}}}).mockResolvedValueOnce(page(2))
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


it("loads metadata without row data and requests the preview explicitly", async () => {
    request.mockResolvedValueOnce({data: {dataSources: [{id: 9, projectId: 4, name: "items", kind: "csv", role: "viewer"}],
        meta: {page: 1, total: 1, totalPages: 1}}})
        .mockResolvedValueOnce({data: {dataSource: {version: 7, rowCount: 20, columnsMetadata: [
            {name: "qty", type: {name: "INTEGER"}},
            {name: "due", type: {name: "DATE", format: "d MMMM yyyy", locale: "ru-RU"}},
        ]}}})
        .mockResolvedValueOnce({data: {dataSource: {rows: [{qty: 42}]}}});
    openDirectory();
    fireEvent.change(await screen.findByLabelText("Data source"), {target: {value: "9"}});
    await screen.findByText("Version 7 · Rows 20");
    expect(screen.getByText("due · DATE d MMMM yyyy · ru-RU")).toBeTruthy();
    expect(request).toHaveBeenLastCalledWith(expect.objectContaining({url: "/api/v1/data-sources/9/metadata"}));
    expect(screen.queryByText(/42/)).toBeNull();
    fireEvent.click(screen.getByText("Preview 10 rows"));
    await screen.findByText(/"qty": 42/);
    expect(request).toHaveBeenLastCalledWith(expect.objectContaining({url: "/api/v1/data-sources/9/metadata?data-view=preview"}));
    fireEvent.click(screen.getByText("Hide data"));
    expect(screen.queryByText(/42/)).toBeNull();
});

it("opens the source directory from the keyboard and keeps the current search", async () => {
    request.mockResolvedValue({data: {dataSources: [], meta: {total: 0, totalPages: 0}}});
    const navigate = vi.fn();
    render(<QueryClientProvider client={new QueryClient()}><ShortcutProvider>
        <ShortcutButton projects={vi.fn()} sources={navigate}/><SourceAccess/>
    </ShortcutProvider></QueryClientProvider>);
    const button = screen.getByRole("button", {name: "Data source access"});
    button.scrollIntoView = vi.fn();
    fireEvent.keyDown(document.body, {key: "D", shiftKey: true});
    expect(document.activeElement).toBe(button);
    const input = await screen.findByRole("searchbox");
    fireEvent.change(input, {target: {value: "warehouse"}});
    fireEvent.keyDown(button, {key: "D", shiftKey: true});
    expect(screen.getByDisplayValue("warehouse")).toBe(input);
    expect(navigate).not.toHaveBeenCalled();
    expect(button.scrollIntoView).toHaveBeenCalledTimes(2);
});

it.each([["viewer", false], ["editor", false], ["admin", true]] as const)("restricts database CSV downloads for %s", async(role, allowed) => {
    request.mockImplementation(async ({url}: {url: string}) => {
        if (url.endsWith("/metadata")) return {data: {dataSource: {version: 1}}};
        if (url.endsWith("/roles")) return {data: []};
        if (url.endsWith("/data")) throw new Error("export unavailable");
        return {data: {dataSources: [{id: 2, projectId: 4, name: "store", kind: "database", role}],
            meta: {page: 1, total: 1, totalPages: 1}}};
    });
    openDirectory();
    fireEvent.change(await screen.findByLabelText("Data source"), {target: {value: "2"}});
    await screen.findByText(/Version 1/);
    expect(!!screen.queryByText("Download CSV")).toBe(allowed);
    if (allowed) {
        fireEvent.click(screen.getByText("Download CSV"));
        await screen.findByText(/Operation failed/);
        expect(request).toHaveBeenCalledWith(expect.objectContaining({url: "/api/v1/data-sources/2/data", responseType:"blob"}));
    }
});
