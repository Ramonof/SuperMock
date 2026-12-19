import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Invitation = {
    id: string;
    recipientEmailAddress: string;
    role: "organisation_member" | "organisation_admin";
    expiresAt: string;
    teamId?: number;
    teamRole?: "admin" | "member";
    projectId?: number;
    projectRole?: "admin" | "write" | "read";
};
type Pending = {invitations: Invitation[]; meta: {total: number; totalPages: number}};
const url = BASE_URL + "/organisations/self/invitations";

export default function Invitations() {
    const [open, setOpen] = useState(false);
    return <>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>Invite members</button>
        {open && <InvitationPanel/>}
    </>;
}

function ResourceAccess({kind}: {kind: "team" | "project"}) {
    const [enabled, setEnabled] = useState(false);
    const team = kind === "team";
    const items = useQuery<{id: number; name: string}[]>({
        queryKey: ["invitation-options", kind], enabled, retry: false, gcTime: 0,
        queryFn: async ({signal}) => {
            const {data} = await apiClient({url: BASE_URL + "/" + kind + "s", signal});
            return team ? data.teams : data;
        },
    });
    return <div>
        <label><input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)}/>
            {team ? "Add to a team" : "Grant project access"}
        </label>
        {enabled && <>
            <label>{team ? "Invitation team" : "Invitation project"}
                <select name={kind + "Id"} defaultValue="" required>
                    <option value="">{items.isError ? "Unavailable" : items.isPending ? "Loading…" :
                        !items.data?.length ? "None available" : "Choose a " + kind}</option>
                    {items.data?.map(item => <option key={item.id} value={item.id}>{item.name}</option>)}
                </select>
            </label>
            <label>{team ? "Invited team role" : "Invited project role"}
                <select name={kind + "Role"} defaultValue={team ? "member" : "read"}>
                    {team ? <option value="member">Member</option> : <>
                        <option value="read">Read</option><option value="write">Write</option>
                    </>}
                    <option value="admin">Administrator</option>
                </select>
            </label>
            {items.isError && <button type="button" onClick={() => void items.refetch()}>Retry loading {kind}s</button>}
        </>}
    </div>;
}

function InvitationPanel() {
    const client = useQueryClient();
    const [filter, setFilter] = useState("");
    const [q, setQuery] = useState("");
    const [page, setPage] = useState(1);
    const [formVersion, setFormVersion] = useState(0);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [message, setMessage] = useState("");
    const [link, setLink] = useState<{id: string; address: string; href: string}>();
    const pending = useQuery<Pending>({
        queryKey: ["invitations", q, page], gcTime: 0, retry: false,
        queryFn: async ({signal}) => (await apiClient({url, params: {q, page, limit: 20}, signal})).data,
    });
    const refresh = () => client.invalidateQueries({queryKey: ["invitations"]});

    async function create(form: HTMLFormElement) {
        if (busy) return;
        const fields = new FormData(form);
        const recipientEmailAddress = String(fields.get("email")).trim();
        const role = String(fields.get("role"));
        const teamId = Number(fields.get("teamId"));
        const projectId = Number(fields.get("projectId"));
        const teamRole = fields.get("teamRole");
        const projectRole = fields.get("projectRole");
        if ((teamRole && !teamId) || (projectRole && !projectId)) {
            setError("Choose a resource for each selected role.");
            return;
        }
        const scopes = [];
        if (role === "organisation_admin") scopes.push("all projects and accounts");
        if (teamRole === "admin") scopes.push("the selected team");
        if (projectRole === "admin") scopes.push("the selected project");
        if (scopes.length && !window.confirm("Give " + recipientEmailAddress + " administrator access to " + scopes.join(" and ") + "?")) return;
        const invitation = {recipientEmailAddress, role, ...(teamId && {teamId, teamRole}), ...(projectId && {projectId, projectRole})};
        setBusy(true); setMessage(""); setError("");
        try {
            // Keep the token in component state only. Never put it in the directory cache.
            const {data} = await apiClient({url, method: "POST", data: {invitation}});
            if (data.delivery === "email") {
                setMessage("Invitation sent to " + recipientEmailAddress + ".");
            } else if (typeof data.invitationToken === "string" && /^[\w-]{43}$/.test(data.invitationToken)) {
                setLink({id: data.invitation.id, address: recipientEmailAddress,
                    href: window.location.origin + "/login#invite=" + data.invitationToken});
            } else {
                setError("Invitation created without a link. Check pending invitations.");
            }
            form.reset(); setFormVersion(v => v + 1);
            setFilter(""); setPage(1); setQuery("");
            await refresh();
        } catch (cause) {
            const status = isAxiosError(cause) ? cause.response?.status : undefined;
            if (status === 404) {
                setError("The selected team or project no longer exists. Choose another.");
                await client.invalidateQueries({queryKey: ["invitation-options"]});
            } else if (status === 409) setError("An invitation is already pending for this address.");
            else if (status === 502) setError("Email delivery failed. Check the mail settings and try again.");
            else setError("Could not create the invitation. Check pending invitations and mail settings.");
            await refresh();
        } finally { setBusy(false); }
    }

    async function revoke(invitation: Invitation) {
        if (busy || !window.confirm("Revoke the invitation for " + invitation.recipientEmailAddress + "?")) return;
        setBusy(true); setMessage(""); setError("");
        try {
            await apiClient({url: url + "/" + invitation.id, method: "DELETE"});
            setMessage("Invitation revoked.");
        } catch (cause) {
            if (!isAxiosError(cause) || cause.response?.status !== 404) {
                setError("Could not revoke the invitation.");
                return;
            }
            setError("The invitation is no longer pending.");
        } finally { setBusy(false); }
        if (link?.id === invitation.id) setLink(undefined);
        if (pending.data?.invitations.length === 1 && page > 1) setPage(page - 1);
        await refresh();
    }

    return <fieldset disabled={busy}>
        <legend>Workspace invitations</legend>
        <form onSubmit={e => {e.preventDefault(); void create(e.currentTarget);}}>
            <label>Recipient email <input type="email" name="email" required maxLength={254}/></label>
            <label>Invitation role <select name="role" defaultValue="organisation_member">
                <option value="organisation_member">Member</option>
                <option value="organisation_admin">Administrator</option>
            </select></label>
            <ResourceAccess key={"team-" + formVersion} kind="team"/>
            <ResourceAccess key={"project-" + formVersion} kind="project"/>
            <button disabled={!!link}>Create invitation</button>
        </form>
        {link && <div>
            <p>Share this single-use link securely with {link.address}. It expires in seven days and cannot be shown again.</p>
            <label>Invitation link <input readOnly value={link.href} onFocus={e => e.target.select()}/></label>
            <button type="button" onClick={async () => {
                try { await navigator.clipboard.writeText(link.href); setMessage("Link copied."); }
                catch { setError("Select and copy the link manually."); }
            }}>Copy link</button>
            <button type="button" onClick={() => {setLink(undefined); setMessage(""); setError("");}}>Hide link</button>
        </div>}
        {error && <p role="alert">{error}</p>}
        {message && <p role="status">{message}</p>}
        <form onSubmit={e => {
            e.preventDefault();
            if (q === filter.trim() && page === 1) void refresh();
            setQuery(filter.trim()); setPage(1);
        }}>
            <label>Email contains <input type="search" name="filter" maxLength={254} value={filter} onChange={e => setFilter(e.target.value)}/></label>
            <button>Find invitations</button>
        </form>
        {pending.isError ? <p role="alert">Could not load invitations.</p> : !pending.data ? <p>Loading invitations…</p> : <>
            <p>{pending.data.meta.total} pending invitations · Page {page} of {Math.max(1, pending.data.meta.totalPages)}</p>
            <ul>{pending.data.invitations.map(inv => <li key={inv.id}>
                {inv.recipientEmailAddress} · {inv.role === "organisation_admin" ? "Administrator" : "Member"}
                {inv.teamId && " · Team #" + inv.teamId + " (" + inv.teamRole + ")"}
                {inv.projectId && " · Project #" + inv.projectId + " (" + inv.projectRole + ")"}
                {" · Expires "}<time dateTime={inv.expiresAt}>{new Date(inv.expiresAt).toLocaleString()}</time>{" "}
                <button type="button" aria-label={"Revoke invitation for " + inv.recipientEmailAddress}
                    onClick={() => void revoke(inv)}>Revoke</button>
            </li>)}</ul>
            <button type="button" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous invitations</button>
            <button type="button" disabled={page >= pending.data.meta.totalPages} onClick={() => setPage(page + 1)}>Next invitations</button>
        </>}
    </fieldset>;
}
