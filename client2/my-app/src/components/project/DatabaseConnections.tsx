import { databaseDrivers, databaseDriverName, type DatabaseDriver } from "@/utils/databaseDrivers";
import { useState } from "react";
import { Button, Text } from "@chakra-ui/react";
import { useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

export type DatabaseConnection = {
    id: string; name: string; driver: DatabaseDriver; host: string; port: number;
    database: string; username: string; sslMode: "verify-full" | "disable";
};

const defaults: DatabaseConnection = {id: "", name: "", driver: "postgresql", host: "", port: 5432,
    database: "", username: "", sslMode: "verify-full"};

function ConnectionEditor() {
    const url = BASE_URL + "/database-connections";
    const [search, setSearch] = useState("");
    const [q, setQuery] = useState("");
    const [page, setPage] = useState(1);
    const connections = useQuery<{databaseConnections: DatabaseConnection[]; meta: {total: number; totalPages: number}}>({
        queryKey: ["databaseConnections", q, page],
        queryFn: async ({signal}) => (await apiClient({url, params: {q, page, limit: 20}, signal})).data, retry: false, gcTime: 0});
    const [original, setOriginal] = useState<DatabaseConnection>(defaults);
    const [draft, setDraft] = useState<DatabaseConnection>(defaults);
    const [password, setPassword] = useState("");
    const [busy, setBusy] = useState(false);
    const [status, setStatus] = useState("");
    const [error, setError] = useState("");

    const edit = (connection: DatabaseConnection) => {setOriginal(connection); setDraft(connection); setPassword(""); setStatus(""); setError("");};
    const change = (fields: Partial<DatabaseConnection>) => {setDraft({...draft, ...fields}); setStatus(""); setError("");};
    const changed = (Object.keys(defaults) as (keyof DatabaseConnection)[])
        .filter(key => key !== "id" && draft[key] !== original[key]);
    const passwordRequired = !draft.id || changed.some(key => key !== "name");
    const run = async (action: "test" | "save" | "delete", id = draft.id) => {
        setBusy(true); setStatus(""); setError("");
        try {
            if (action === "delete") {
                await apiClient.delete(url + "/" + id);
                if (draft.id === id) edit(defaults);
                setStatus("Connection deleted.");
            } else {
                const {name, driver, host, port, database, username, sslMode} = draft;
                const data = {name, driver, host, port, database, username, sslMode, password};
                if (action === "test") {
                    await apiClient.post(url + "/test", data);
                    setStatus("Connection succeeded.");
                    return;
                }
                if (id) {
                    const patch = Object.fromEntries(changed.map(key => [key, draft[key]]));
                    if (password) patch.password = password;
                    await apiClient.patch(url + "/" + id, patch);
                } else await apiClient.post(url, data);
                edit(defaults);
                setStatus("Connection saved.");
            }
            await connections.refetch();
        } catch (cause) {
            setError(isAxiosError(cause) && typeof cause.response?.data === "string"
                ? cause.response.data.trim() : "Database connection operation failed.");
        } finally {setBusy(false);}
    };
    if (connections.isError) return <Text role="alert">{isAxiosError(connections.error) && connections.error.response?.status === 403
        ? "Administrator access is required to manage database connections." : "Could not load database connections."}</Text>;
    const meta = connections.data?.meta;
    const complete = !!(draft.name.trim() && draft.host.trim() && draft.database.trim() && draft.username.trim() && draft.port > 0 && draft.port < 65536);
    return <section className="request-log" aria-label="Database connections">
        <form onSubmit={e => {e.preventDefault(); setQuery(search.trim()); setPage(1);}}>
            <label>Filter connections by name <input type="search" maxLength={128} value={search}
                onChange={e => setSearch(e.target.value)}/></label>
            <Button type="submit">Find connections</Button>
            {q && <Button type="button" onClick={() => {setQuery(""); setSearch(""); setPage(1);}}>Clear search</Button>}
        </form>
        {!meta ? <Text>Loading connections…</Text> : <nav aria-label="Connection pages">
            <Button disabled={page <= 1} onClick={() => setPage(Math.min(page - 1, Math.max(1, meta.totalPages)))}>Previous</Button>
            <span aria-live="polite"> {meta.total} connections{page <= meta.totalPages && ` · Page ${page} of ${meta.totalPages}`} </span>
            <Button disabled={page >= meta.totalPages} onClick={() => setPage(page + 1)}>Next</Button>
        </nav>}
        {connections.data?.databaseConnections.map(c => <div key={c.id}>
            <strong>{c.name}</strong> · {databaseDriverName(c.driver)} · {c.host}:{c.port}/{c.database}
            <Button disabled={busy} onClick={() => edit(c)}>Edit {c.name}</Button>
            <Button disabled={busy} onClick={() => {if (window.confirm(`Delete connection ${c.name}?`)) void run("delete", c.id);}}>Delete {c.name}</Button>
        </div>)}
        <form onSubmit={e => {e.preventDefault(); void run("save");}}>
            <fieldset disabled={busy}>
                <legend>{draft.id ? "Edit database connection" : "New database connection"}</legend>
                <label>Database engine <select value={draft.driver} onChange={e => {
                    const driver = e.target.value as DatabaseDriver;
                    change({driver, port: databaseDrivers[driver].port});
                    setPassword("");
                }}>{Object.entries(databaseDrivers).map(([id, engine]) =>
                    <option key={id} value={id}>{engine.name}</option>)}</select></label>
                {(draft.driver === "sqlserver" || draft.driver === "oracle") && <Text>Use a login with SELECT permission only on the required tables and views.</Text>}
                <label>Connection name <input required value={draft.name} onChange={e => change({name:e.target.value})}/></label>
                <label>Database host <input required value={draft.host} onChange={e => change({host:e.target.value})}/></label>
                <label>Database port <input required type="number" min={1} max={65535} value={draft.port || ""} onChange={e => change({port:Number(e.target.value)})}/></label>
                <label>{draft.driver === "oracle" ? "Oracle service name" : "Database name"} <input required value={draft.database} onChange={e => change({database:e.target.value})}/></label>
                <label>Database username <input required value={draft.username} onChange={e => change({username:e.target.value})}/></label>
                <label>Database password <input type="password" autoComplete="new-password" required={passwordRequired} value={password} onChange={e => {setPassword(e.target.value); setStatus(""); setError("");}}/></label>
                {draft.id && <Text>{passwordRequired ? "Enter a password for the changed destination."
                    : "Leave the password empty to keep it when only renaming a connection."}</Text>}
                <label>Transport security <select value={draft.sslMode} onChange={e => change({sslMode: e.target.value as DatabaseConnection["sslMode"]})}>
                    <option value="verify-full">TLS with server verification</option>
                    <option value="disable">No TLS</option>
                </select></label>
                <Button type="button" disabled={!complete || !password || busy} onClick={() => void run("test")}>Test connection</Button>
                <Button type="submit" disabled={!complete || (!password && (passwordRequired || !changed.length)) || busy}>Save connection</Button>
                {draft.id && <Button type="button" onClick={() => edit(defaults)}>Cancel edit</Button>}
            </fieldset>
        </form>
        {status && <Text role="status">{status}</Text>}
        {error && <Text role="alert">{error}</Text>}
    </section>;
}

export default function DatabaseConnections() {
    const [open, setOpen] = useState(false);
    return <>
        <Button aria-expanded={open} onClick={() => setOpen(!open)}>Database connections</Button>
        {open && <ConnectionEditor />}
    </>;
}
