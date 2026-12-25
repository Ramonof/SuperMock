import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import { useAuth } from "@/context/auth";
import AccessDirectory from '../tools/AccessDirectory'
import ToolDialog from '../tools/ToolDialog'
import apiClient from "@/utils/request";
import Invitations from "./Invitations";
import OIDCLinkEditor from "./OIDCLinkEditor";

type UserPage = {
    users: {id: string; username: string; emailAddress: string; role: "admin" | "user"}[];
    meta: {page: number; total: number; totalPages: number};
};

const url = BASE_URL + "/users";
const organisation = BASE_URL + "/organisations/self";

function Accounts() {
    const {user: current} = useAuth();
    const client = useQueryClient();
    const [filter, setFilter] = useState("");
    const [q, setQuery] = useState("");
    const [page, setPage] = useState(1);
    const [busy, setBusy] = useState(false);
    const [message, setMessage] = useState("");
    const [error, setError] = useState("");
    const directory = useQuery<UserPage>({
        queryKey: ["users", "organisation", q, page], retry: false, gcTime: 0,
        queryFn: async ({signal}) => (await apiClient({url: organisation + "/users", params: {q, page, limit: 20}, signal})).data,
    });
    const refresh = () => Promise.all(["users", "teams", "projectRoles", "sourceRoles", "gitKeyRoles", "invitations"].map(key =>
        client.invalidateQueries({queryKey: [key]})));

    async function refreshAfterRemoval() {
        if (directory.data?.users.length === 1 && page > 1) setPage(page - 1);
        await refresh();
    }

    async function changeRole(account: UserPage["users"][number]) {
        if (busy) return;
        const self = Number(account.id) === current?.id;
        const grant = account.role === "user";
        const question = grant
            ? "Give " + account.username + " administrator access to all projects and accounts, including through existing API tokens?"
            : (self ? "Give up your own administrator access?" : "Remove administrator access from " + account.username + "?")
                + " Pending invitations sent by this account will be revoked. Project grants will be kept.";
        if (!window.confirm(question)) return;
        setBusy(true); setError(""); setMessage("");
        try {
            await apiClient({method: "PUT", url: organisation + "/members/" + account.id + "/role",
                data: {role: grant ? "organisation_admin" : "organisation_member"}});
            if (self) {
                // Revalidate the existing session and discard any cached administrator data.
                window.location.replace("/projects");
                return;
            }
            setMessage(account.username + (grant ? " is now an administrator." : " is now a member."));
            await refresh();
        } catch (cause) {
            const status = isAxiosError(cause) ? cause.response?.status : undefined;
            if (status === 409) setError("Make another member an administrator before removing the last administrator.");
            else if (status === 404) setError("This account is no longer in this organisation.");
            else setError("Could not change this role. Check your administrator access.");
            if (status === 404 || status === 409) await refresh();
        } finally { setBusy(false); }
    }

    async function remove(account: UserPage["users"][number], action: "remove" | "delete") {
        if (busy || account.role !== "user") return;
        const permanent = action === "delete";
        const prompt = permanent
            ? "Permanently delete the account “" + account.username + "”? This cannot be undone. Projects stay in this organisation."
            : "Remove “" + account.username + "” from this organisation? They keep their login and get an empty personal workspace. Projects stay here. Current sessions and API tokens will stop working.";
        if (!window.confirm(prompt)) return;
        setBusy(true);
        setError(""); setMessage("");
        try {
            await apiClient({method: "DELETE", url: (permanent ? url + "/" : organisation + "/members/") + account.id});
            setMessage(permanent ? "Deleted " + account.username + "." : "Removed " + account.username + " from this organisation.");
            await refreshAfterRemoval();
        } catch (cause) {
            if (isAxiosError(cause) && cause.response?.status === 404) {
                setError("This account is no longer in this organisation.");
                await refreshAfterRemoval();
            } else {
                setError(permanent ? "Could not delete the account. Check your access and try again." : "Could not remove the member. Check your access and try again.");
            }
        } finally { setBusy(false); }
    }

    async function create(form: HTMLFormElement) {
        if (busy) return;
        const fields = new FormData(form);
        const username = String(fields.get("username")).trim();
        const password = String(fields.get("password"));
        const role = String(fields.get("role"));
        const bytes = (s: string) => new TextEncoder().encode(s).length;
        setMessage(""); setError("");
        if (!username || bytes(username) > 80 || bytes(password) < 12 || bytes(password) > 72) {
            setError("Use a username of up to 80 bytes and a password of 12 to 72 bytes.");
            return;
        }
        if (role === "admin" && !window.confirm("Give " + username + " administrator access to all projects and accounts?")) return;
        setBusy(true);
        try {
            await apiClient({method: "POST", url, data: {username, password, role}});
            form.reset();
            setMessage("Created " + username + ".");
            setFilter(username); setQuery(username); setPage(1);
            await refresh();
        } catch (cause) {
            setError(isAxiosError(cause) && cause.response?.status === 409
                ? "This username is already in use." : "Could not create the account. Check your access and try again.");
        } finally { setBusy(false); }
    }
    if (directory.isError) return <p role="alert">Could not load users. Check your administrator access.</p>;
    return <section aria-label="Workspace users" className="request-log">
        <Invitations/>
        <fieldset disabled={busy || !directory.data}>
            <legend>Create a local account</legend>
            <form onSubmit={e => {e.preventDefault(); void create(e.currentTarget);}}>
                <label>New username <input name="username" autoComplete="off" required maxLength={80}/></label>
                <label>New password <input name="password" type="password" autoComplete="new-password" required maxLength={72}/></label>
                <label>Workspace role <select name="role" defaultValue="user">
                    <option value="user">User</option><option value="admin">Administrator</option>
                </select></label>
                <p>Passwords must be 12 to 72 bytes. Administrators can manage every project and account.</p>
                <button>Create account</button>
            </form>
        </fieldset>
        {error && <p role="alert">{error}</p>}
        {message && <p role="status">{message}</p>}
        <form onSubmit={e => {e.preventDefault(); setPage(1); setQuery(filter.trim());}}>
            <label>Username or shared email contains <input type="search" maxLength={254} value={filter} onChange={e => setFilter(e.target.value)}/></label>
            <button disabled={busy}>Find users</button>
        </form>
        {!directory.data ? <p>Loading users…</p> : <>
            <p>{directory.data.meta.total} accounts · Page {page} of {Math.max(directory.data.meta.totalPages, 1)}</p>
            <ul>{directory.data.users.map(user => <li key={user.id}>
                <span>{user.username} · {user.role}</span>{" "}
                {user.emailAddress && <span>{user.emailAddress} </span>}
                <button type="button" disabled={busy} onClick={() => void changeRole(user)}
                    aria-label={(user.role === "user" ? "Make administrator " : "Make member ") + user.username}>
                    {user.role === "user" ? "Make administrator" : "Make member"}
                </button>{" "}
                <ToolDialog title={'Access for '+user.username}><AccessDirectory account={user.id} /></ToolDialog>
                <OIDCLinkEditor account={{id: Number(user.id), user: user.username, role: user.role}} />{" "}
                {user.role === "user" && <>
                    <button type="button" disabled={busy} aria-label={"Remove from organisation " + user.username}
                        onClick={() => void remove(user, "remove")}>Remove from organisation</button>{" "}
                    <button type="button" disabled={busy} aria-label={"Delete account " + user.username}
                        onClick={() => void remove(user, "delete")}>Delete account</button>
                </>}
            </li>)}</ul>
            <button disabled={busy || page <= 1} onClick={() => setPage(page - 1)}>Previous users</button>
            <button disabled={busy || page >= directory.data.meta.totalPages} onClick={() => setPage(page + 1)}>Next users</button>
        </>}
    </section>;
}

export default function Users() {
    const {user} = useAuth();
    const [open, setOpen] = useState(false);
    if (user?.role !== "admin") return null;
    return <>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>Users</button>
        {open && <Accounts/>}
    </>;
}
