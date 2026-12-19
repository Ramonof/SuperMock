import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import { useAuth } from "@/context/auth";
import apiClient from "@/utils/request";

export type GitKey = {id: string; name: string; repository: string; publicKey: string};
type Page = {keys: GitKey[]; meta: {total: number; totalPages: number}};
type Subject = {kind: "user" | "team"; id: number; name: string; role?: "use"};
type Props = {repository: string; selected?: string; choose: (key: GitKey) => void};
const url = BASE_URL + "/git-keys";

function failure(error: unknown) {
    const message = isAxiosError(error) && error.response?.data;
    return typeof message === "string" ? message : "Could not update the SSH key. Check your permissions and try again.";
}

function KeyAccess({entry}: {entry: GitKey}) {
    const path = url + "/" + entry.id + "/roles";
    const [search, setSearch] = useState("");
    const subjects = useQuery<Subject[]>({
        queryKey: ["gitKeyRoles", entry.id], retry: false, gcTime: 0,
        queryFn: async ({signal}) => (await apiClient({url: path, signal})).data,
    });
    const access = useMutation({
        mutationFn: (item: Subject) => apiClient({
            url: path + "/" + item.kind + "/" + item.id, method: item.role ? "DELETE" : "PUT",
        }),
        onSuccess: () => subjects.refetch(),
    });
    const visible = subjects.data?.filter(s => s.name.toLowerCase().includes(search.trim().toLowerCase()));
    return <fieldset disabled={access.isPending}>
        <legend>Allow use of {entry.name}</legend>
        <p>Recipients with project write access can sync any file and branch this key can access in {entry.repository}.</p>
        <label>Find user or team <input value={search} onChange={e => setSearch(e.target.value)}/></label>
        {subjects.isLoading && <p>Loading users and teams…</p>}
        {subjects.isError && <p role="alert">Could not load key permissions.</p>}
        {visible?.length === 0 && <p>No matching users or teams.</p>}
        {visible?.map(item => <label style={{display: "block"}} key={item.kind + item.id}>
            <input type="checkbox" checked={item.role === "use"} onChange={() => access.mutate(item)}/>
            {item.kind} · {item.name}
        </label>)}
        {access.isError && <p role="alert">{failure(access.error)}</p>}
    </fieldset>;
}

function KeyEntry({entry, selected, choose, admin, refresh}: {
    entry: GitKey; selected: boolean; choose: Props["choose"]; admin: boolean; refresh: () => Promise<void>;
}) {
    const [name, setName] = useState(entry.name);
    const [sharing, setSharing] = useState(false);
    const change = useMutation({
        mutationFn: (method: "PUT" | "DELETE") => apiClient({
            url: url + "/" + entry.id, method, data: method === "PUT" ? {name: name.trim()} : undefined,
        }),
        onSuccess: refresh,
    });
    return <fieldset disabled={change.isPending}>
        <legend>{entry.name} · {entry.repository}</legend>
        <label>Public SSH key for {entry.name} <textarea rows={2} value={entry.publicKey} readOnly/></label>
        <button type="button" disabled={selected} onClick={() => choose(entry)}>
            {selected ? "Selected" : "Use key"} · {entry.name}
        </button>
        {admin && <>
            <label>Rename {entry.name} <input maxLength={100} value={name} onChange={e => setName(e.target.value)}/></label>
            <button type="button" disabled={!name.trim() || name.trim() === entry.name}
                onClick={() => change.mutate("PUT")}>Save key name</button>
            <button type="button" aria-expanded={sharing} onClick={() => setSharing(!sharing)}>Share {entry.name}</button>
            <button type="button" disabled={selected} onClick={() => {
                if (window.confirm("Delete " + entry.name + " from SuperMock? Remove its public key separately at your Git provider."))
                    change.mutate("DELETE");
            }}>Delete {entry.name}</button>
            {sharing && <KeyAccess entry={entry}/>}
        </>}
        {change.isError && <p role="alert">{failure(change.error)}</p>}
    </fieldset>;
}

export default function GitKeyDirectory({repository, selected, choose}: Props) {
    const {user} = useAuth();
    const admin = user?.role === "admin";
    const client = useQueryClient();
    const [search, setSearch] = useState("");
    const [page, setPage] = useState(1);
    const [name, setName] = useState("");
    const query = useQuery<Page>({
        queryKey: ["gitKeys", user?.id, user?.user, page, search], retry: false, gcTime: 0,
        queryFn: async ({signal}) => (await apiClient({url, signal, params: {q: search, page, limit: 5}})).data,
    });
    const refresh = () => client.invalidateQueries({queryKey: ["gitKeys"]});
    const create = useMutation({
        mutationFn: async (): Promise<GitKey> => (await apiClient({url, method: "POST", data: {name: name.trim(), repository}})).data,
        onSuccess: async entry => {
            setName(""); setSearch(entry.name); setPage(1);
            await refresh();
        },
    });
    return <fieldset disabled={create.isPending}>
        <legend>Shared SSH keys</legend>
        {admin && <>
            <label>New key name <input maxLength={100} value={name} onChange={e => setName(e.target.value)}/></label>
            <button type="button" disabled={!name.trim() || !repository.trim()} onClick={() => create.mutate()}>Create shared key</button>
            <p>{repository ? "New keys are bound to " + repository : "Enter an SSH repository above to create a key."}</p>
            {create.isError && <p role="alert">{failure(create.error)}</p>}
        </>}
        <label>Search SSH keys <input value={search} onChange={e => {setPage(1); setSearch(e.target.value);}}/></label>
        {query.isError && <p role="alert">Could not load SSH keys.</p>}
        {query.isLoading && <p>Loading SSH keys…</p>}
        {query.data && <>
            {query.data.keys.length === 0 && <p>No matching SSH keys.</p>}
            {query.data.keys.map(entry => <KeyEntry key={entry.id + entry.name} entry={entry}
                admin={admin} selected={selected === entry.id} choose={choose} refresh={refresh}/>)}
            {(page > 1 || query.data.meta.totalPages > 1) && <>
                <button type="button" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous keys</button>
                <span>Page {page} · {query.data.meta.total} keys</span>
                <button type="button" disabled={page >= query.data.meta.totalPages} onClick={() => setPage(page + 1)}>Next keys</button>
            </>}
        </>}
    </fieldset>;
}
