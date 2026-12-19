import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Team = {id: number; name: string; members: number[]};
type Directory = {teams: Team[]; users: {id: number; username: string}[]};

export default function Teams() {
    const url = BASE_URL + "/teams";
    const [open, setOpen] = useState(false);
    const [name, setName] = useState("");
    const [editing, setEditing] = useState<number>();
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const directory = useQuery<Directory>({
        queryKey: ["teams"], enabled: open, retry: false, gcTime: 0,
        queryFn: async () => (await apiClient({url})).data,
    });
    const clear = () => { setEditing(undefined); setName(""); };
    async function change(method: string, path: string, data?: {name: string}) {
        setError(""); setBusy(true);
        try {
            await apiClient({url: url + path, method, data});
            if (data || path === "/" + editing) clear();
            await directory.refetch();
        } catch (cause) {
            setError(isAxiosError(cause) && typeof cause.response?.data === "string"
                ? cause.response.data : "Could not update teams.");
        } finally { setBusy(false); }
    }
    return <>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>Teams</button>
        {open && <section className="request-log" aria-label="Teams">
            {directory.isError ? <p role="alert">{isAxiosError(directory.error) && directory.error.response?.status === 403
                ? "Only administrators can manage teams." : "Could not load teams."}</p>
            : !directory.data ? <p>Loading teams…</p>
            : <fieldset disabled={busy}>
                <legend>Manage teams</legend>
                <form onSubmit={e => {
                    e.preventDefault();
                    void change(editing ? "PUT" : "POST", editing ? "/" + editing : "", {name: name.trim()});
                }}>
                    <label>Team name <input required maxLength={80} value={name} onChange={e => setName(e.target.value)}/></label>
                    <button disabled={!name.trim()}>{editing ? "Save name" : "Create team"}</button>
                    {editing && <button type="button" onClick={clear}>Cancel</button>}
                </form>
                {error && <p role="alert">{error}</p>}
                {directory.data.teams.map(team => <details key={team.id}>
                    <summary>{team.name} ({team.members.length})</summary>
                    <button onClick={() => {setName(team.name); setEditing(team.id);}}>Rename {team.name}</button>
                    <button onClick={() => {
                        if (window.confirm("Delete team " + team.name + " and revoke all team grants?")) void change("DELETE", "/" + team.id);
                    }}>Delete {team.name}</button>
                    <fieldset>
                        <legend>Members of {team.name}</legend>
                        {directory.data?.users.length === 0 && <p>No local users available.</p>}
                        {directory.data?.users.map(user => <label key={user.id}>
                            <input type="checkbox" checked={team.members.includes(user.id)}
                                onChange={e => void change(e.target.checked ? "PUT" : "DELETE", `/${team.id}/members/${user.id}`)}/>
                            {user.username}
                        </label>)}
                    </fieldset>
                </details>)}
            </fieldset>}
        </section>}
    </>;
}
