import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Role = "viewer" | "editor" | "admin";
type Entry = {id: number; projectId: number; name: string; kind: "csv" | "database"; role: Role};
type Subject = {id: number; kind: "team" | "user"; name: string; role?: Role};
const root = BASE_URL + "/data-sources";

function SourceEditor({entry, refresh}: {entry: Entry; refresh: () => Promise<unknown>}) {
    const url = root + "/" + entry.id;
    const [name, setName] = useState(entry.name);
    const [filter, setFilter] = useState("");
    const [preview, setPreview] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const canShare = entry.role === "admin";
    const subjects = useQuery<Subject[]>({
        queryKey: ["sourceRoles", entry.id], enabled: canShare, retry: false, gcTime: 0,
        queryFn: async () => (await apiClient({url: url + "/roles"})).data,
    });
    async function run(method: string, path = "", data?: unknown) {
        setBusy(true); setError(""); setPreview("");
        try {
            const response = await apiClient({url: url + path, method, data, responseType: method === "GET" && entry.kind === "csv" ? "text" : undefined});
            if (method === "GET") {
                setPreview(entry.kind === "csv" ? response.data : JSON.stringify(response.data, null, 2));
            } else {
                await refresh();
                if (path) await subjects.refetch();
            }
        } catch {
            setError("Operation failed. Check your access and source settings.");
            await refresh();
        } finally { setBusy(false); }
    }
    return <fieldset disabled={busy}>
        <legend>{entry.name} · {entry.role}</legend>
        <button onClick={() => void run("GET")}>{entry.kind === "csv" ? "Read CSV" : "Preview 10 rows"}</button>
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

function Directory() {
    const [selected, setSelected] = useState("");
    const sources = useQuery<Entry[]>({queryKey: ["sourceDirectory"], retry: false, gcTime: 0,
        queryFn: async () => (await apiClient({url: root})).data});
    if (sources.isError) return <p role="alert">Could not load source access.</p>;
    if (!sources.data) return <p>Loading sources…</p>;
    if (!sources.data.length) return <p>No data sources shared with you.</p>;
    const entry = sources.data.find(e => String(e.id) === selected);
    return <section className="request-log" aria-label="Data source access">
        <label>Data source <select value={entry ? selected : ""} onChange={e => setSelected(e.target.value)}>
            <option value="">Choose a source</option>
            {sources.data.map(e => <option key={e.id} value={e.id}>Project {e.projectId} · {e.name} ({e.kind})</option>)}
        </select></label>
        {entry && <SourceEditor key={[entry.id,entry.name,entry.role].join(":")} entry={entry} refresh={sources.refetch}/>}
    </section>;
}

export default function SourceAccess() {
    const [open, setOpen] = useState(false);
    return <>
        <button aria-expanded={open} onClick={() => setOpen(!open)}>Data source access</button>
        {open && <Directory />}
    </>;
}
