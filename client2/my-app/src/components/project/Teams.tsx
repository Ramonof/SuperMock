import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Team = {id: number; name: string; members: number[]; administrators: number[]; canManage: boolean};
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
    async function change(method: string, path: string, data?: {name: string} | {member: {memberId: string; permissionFriendlyId: string}}) {
        if (busy) return;
        setError(""); setBusy(true);
        try {
            await apiClient({url: url + path, method, data});
            if (data && "name" in data || path === "/" + editing) clear();
            await directory.refetch();
        } catch (cause) {
            if (isAxiosError(cause) && [403, 404].includes(cause.response?.status ?? 0)) {
                clear();
                await directory.refetch();
            }
            setError(isAxiosError(cause) && typeof cause.response?.data === "string"
                ? cause.response.data : "Could not update teams.");
        } finally { setBusy(false); }
    }
    return <>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>Teams</button>
        {open && <section className="request-log" aria-label="Teams">
            {directory.isError ? <p role="alert">{isAxiosError(directory.error) && directory.error.response?.status === 403
                ? "You no longer have access to the team directory." : "Could not load teams."}</p>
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
                    {!team.canManage ? <ul aria-label={"Members of " + team.name}>
                        {directory.data?.users.filter(user => team.members.includes(user.id)).map(user =>
                            <li key={user.id}>{user.username} · {team.administrators.includes(user.id) ? "Administrator" : "Member"}</li>)}
                        {!team.members.length && <li>No members</li>}
                    </ul> : <>
                    <button onClick={() => {setName(team.name); setEditing(team.id);}}>Rename {team.name}</button>
                    <button onClick={() => {
                        if (window.confirm("Delete team " + team.name + " and revoke all team grants?")) void change("DELETE", "/" + team.id);
                    }}>Delete {team.name}</button>
                    <fieldset>
                        <legend>Members of {team.name}</legend>
                        {directory.data?.users.length === 0 && <p>No local users available.</p>}
                        {directory.data?.users.map(user => <div key={user.id}>
                            <label>
                                <input type="checkbox" checked={team.members.includes(user.id)}
                                    onChange={e => {
                                        if (!e.target.checked && team.administrators.includes(user.id)
                                            && !window.confirm("Remove " + user.username + " as an administrator and member of " + team.name + "?")) return;
                                        void change(e.target.checked ? "PUT" : "DELETE", "/" + team.id + "/members/" + user.id);
                                    }}/>
                                {user.username}
                            </label>
                            {team.members.includes(user.id) && <select aria-label={"Team role for " + user.username + " in " + team.name}
                                value={team.administrators.includes(user.id) ? "team_admin" : "team_member"}
                                onChange={e => {
                                    const permissionFriendlyId = e.target.value;
                                    const action = permissionFriendlyId === "team_admin" ? "Give " : "Remove ";
                                    if (!window.confirm(action + user.username + " administrator rights in " + team.name + "?")) return;
                                    void change("POST", "/" + team.id + "/members", {
                                        member: {memberId: String(user.id), permissionFriendlyId},
                                    });
                                }}>
                                <option value="team_member">Member</option>
                                <option value="team_admin">Administrator</option>
                            </select>}
                        </div>)}
                    </fieldset>
                    </>}
                </details>)}
            </fieldset>}
        </section>}
    </>;
}
