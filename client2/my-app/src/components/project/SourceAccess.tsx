import { download } from '../tools/ToolDialog'
import { useRef, useState } from "react";
import { useShortcut } from "@/components/generic/Shortcuts";
import { useQuery } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Role = "viewer" | "editor" | "admin";
type Entry = {id: number; projectId: number; name: string; kind: "csv" | "database"; role: Role};
type Subject = {id: number; kind: "team" | "user"; name: string; role?: Role};
type Metadata = {
    version: number; lastUpdatedTime?: string; rowCount?: number; driver?: string;
    columnsMetadata?: Array<{name: string; type: {name: string; format?: string; locale?: string}}>;
};
const root = BASE_URL + "/data-sources";

function SourceEditor({entry, refresh}: {entry: Entry; refresh: () => Promise<unknown>}) {
    const url = root + "/" + entry.id;
    const [name, setName] = useState(entry.name);
    const [filter, setFilter] = useState("");
    const [preview, setPreview] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const canShare = entry.role === "admin";
    const metadata = useQuery<Metadata>({
        queryKey: ["sourceMetadata", entry.id], retry: false, gcTime: 0,
        queryFn: async ({signal}) => (await apiClient({url: url + "/metadata", signal})).data.dataSource,
    });
    const info = metadata.data;
    const subjects = useQuery<Subject[]>({
        queryKey: ["sourceRoles", entry.id], enabled: canShare, retry: false, gcTime: 0,
        queryFn: async () => (await apiClient({url: url + "/roles"})).data,
    });
    async function run(method: string, path = "", data?: unknown) {
        setBusy(true); setError(""); setPreview("");
        try {
            const response = await apiClient({url: url + path, method, data, responseType: path === "/data" ? "blob" : method === "GET" && !path && entry.kind === "csv" ? "text" : undefined});
            if (path === "/data") {
                download(entry.name + ".csv", response.data);
            } else if (method === "GET") {
                setPreview(path ? JSON.stringify(response.data.dataSource.rows, null, 2) : response.data);
            } else {
                await refresh();
                if (path) await subjects.refetch();
                if (method === "PUT" && !path) await metadata.refetch();
            }
        } catch {
            setError("Operation failed. Check your access and source settings.");
            await refresh();
        } finally { setBusy(false); }
    }
    return <fieldset disabled={busy}>
        <legend>{entry.name} · {entry.role}</legend>
        {metadata.isError ? <p role="alert">Could not load source details.</p> : info && <>
            <p>Version {info.version}{info.lastUpdatedTime && " · Updated " + new Date(info.lastUpdatedTime).toLocaleString()}
                {info.driver && " · " + info.driver}{info.rowCount !== undefined && " · Rows " + info.rowCount}</p>
            {info.columnsMetadata && <details><summary>Columns ({info.columnsMetadata.length})</summary>
                <ul>{info.columnsMetadata.map(c => <li key={c.name}>{c.name} · {c.type.name} {c.type.format}{c.type.locale && " · " + c.type.locale}</li>)}</ul>
            </details>}
        </>}
        <button onClick={() => void run("GET", "/metadata?data-view=preview")}>Preview 10 rows</button>
        {entry.kind === "csv" && <button onClick={() => void run("GET")}>Read CSV</button>}
        {(entry.kind === "csv" || canShare) && <button type="button" onClick={() => void run("GET", "/data")}>Download CSV</button>}
        {preview && <><button onClick={() => setPreview("")}>Hide data</button>
            <pre style={{maxHeight: 300, overflow: "auto"}}>{preview}</pre></>}
        {entry.role !== "viewer" && <>
            <form onSubmit={e => {e.preventDefault(); void run("PUT", "", {name});}}>
                <label>Source name <input required pattern="[A-Za-z0-9][A-Za-z0-9_.\-]{0,127}" value={name}
                    onChange={e => setName(e.target.value)}/></label>
                <button disabled={name === entry.name}>Rename source</button>
            </form>
            {entry.kind === "csv" && <label>Replace CSV file <input type="file" accept=".csv,text/csv" onChange={async e => {
                const file = e.target.files?.[0];
                e.target.value = "";
                if (!file || !window.confirm("Replace the contents of " + entry.name + "?")) return;
                if (file.size > 2 * 1024 * 1024) {setError("CSV files must be at most 2 MiB."); return;}
                try {await run("PUT", "", {contents: await file.text()});}
                catch {setError("Could not read file.");}
            }}/></label>}
        </>}
        {canShare && <>
            <h3>Share with users and teams</h3>
            <p>The highest direct or team role applies. Project access is managed separately.</p>
            <label>Find user or team <input type="search" value={filter} onChange={e => setFilter(e.target.value)}/></label>
            {subjects.isError ? <p role="alert">Could not load roles.</p> : subjects.data?.filter(s =>
                s.name.toLowerCase().includes(filter.toLowerCase())).map(s =>
                <div key={s.kind + s.id}><label>{s.kind} · {s.name} <select value={s.role ?? ""} onChange={e => {
                    const role = e.target.value;
                    void run(role ? "PUT" : "DELETE", "/roles/" + s.kind + "/" + s.id, role ? {role} : undefined);
                }}>
                    <option value="">No direct role</option>
                    <option value="viewer">Viewer</option>
                    <option value="editor">Editor</option>
                    <option value="admin">Admin</option>
                </select></label></div>)}
            <button onClick={() => {
                if (window.confirm("Delete " + entry.name + " and all its shares?")) void run("DELETE");
            }}>Delete source</button>
        </>}
        {error && <p role="alert">{error}</p>}
    </fieldset>;
}

type SourcePage = {dataSources: Entry[]; meta: {page: number; total: number; totalPages: number}};

function Directory() {
    const [selected, setSelected] = useState("");
    const [search, setSearch] = useState("");
    const [q, setQuery] = useState("");
    const [page, setPage] = useState(1);
    const sources = useQuery<SourcePage>({
        queryKey: ["sourceDirectory", q, page], retry: false, gcTime: 0,
        queryFn: async ({signal}) => (await apiClient({url: root, params: {page, limit: 20, q}, signal})).data,
    });
    function navigate(number: number, query = q) {
        setSelected("");
        setQuery(query);
        setPage(number);
    }
    const data = sources.data;
    const entry = data?.dataSources.find(e => String(e.id) === selected);
    return <section className="request-log" aria-label="Data source access">
        <form onSubmit={e => {e.preventDefault(); navigate(1, search.trim());}}>
            <label>Source name contains <input type="search" maxLength={128} value={search}
                onChange={e => setSearch(e.target.value)}/></label>
            <button>Find sources</button>
            {q && <button type="button" onClick={() => {setSearch(""); navigate(1, "");}}>Clear search</button>}
        </form>
        {sources.isError ? <p role="alert">Could not load source access. <button onClick={() => void sources.refetch()}>Retry</button></p>
            : !data ? <p>Loading sources…</p> : <>
                {data.dataSources.length ? <label>Data source <select value={entry ? selected : ""} onChange={e => setSelected(e.target.value)}>
                    <option value="">Choose a source</option>
                    {data.dataSources.map(e => <option key={e.id} value={e.id}>Project {e.projectId} · {e.name} ({e.kind})</option>)}
                </select></label> : <p>{page > 1 ? "This page is empty." : q ? "No matching sources." : "No data sources shared with you."}</p>}
                <nav aria-label="Source pages">
                    <button disabled={page === 1} onClick={() => navigate(Math.min(page - 1, Math.max(1, data.meta.totalPages)))}>Previous</button>
                    <span aria-live="polite"> {data.meta.total} sources{data.dataSources.length > 0 && ` · Page ${page} of ${data.meta.totalPages}`} </span>
                    <button disabled={page >= data.meta.totalPages} onClick={() => navigate(page + 1)}>Next</button>
                </nav>
                {entry && <SourceEditor key={[entry.id,entry.name,entry.role].join(":")} entry={entry} refresh={sources.refetch}/>}
            </>}
    </section>;
}

export default function SourceAccess({ initiallyOpen = false }: { initiallyOpen?: boolean }) {
    const [open, setOpen] = useState(initiallyOpen);
    const button = useRef<HTMLButtonElement>(null);
    useShortcut("D", "Go to data sources", () => {
        setOpen(true);
        button.current?.focus({ preventScroll: true });
        button.current?.scrollIntoView({ block: "center" });
    });
    return <>
        <button id="data-sources" ref={button} aria-expanded={open} onClick={() => setOpen(!open)}>Data source access</button>
        {open && <Directory />}
    </>;
}
