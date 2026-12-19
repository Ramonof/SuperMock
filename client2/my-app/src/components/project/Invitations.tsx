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

function InvitationPanel() {
    const client = useQueryClient();
    const [filter, setFilter] = useState("");
    const [q, setQuery] = useState("");
    const [page, setPage] = useState(1);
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
        if (role === "organisation_admin" && !window.confirm("Give " + recipientEmailAddress + " administrator access to all projects and accounts?")) return;
        setBusy(true); setMessage(""); setError("");
        try {
            // Keep the token in component state only. Never put it in the directory cache.
            const {data} = await apiClient({url, method: "POST", data: {invitation: {recipientEmailAddress, role}}});
            if (data.delivery === "email") {
                setMessage("Invitation sent to " + recipientEmailAddress + ".");
            } else if (typeof data.invitationToken === "string" && /^[\w-]{43}$/.test(data.invitationToken)) {
                setLink({id: data.invitation.id, address: recipientEmailAddress,
                    href: window.location.origin + "/login#invite=" + data.invitationToken});
            } else {
                setError("Invitation created without a link. Check pending invitations.");
            }
            form.reset();
            setFilter(""); setPage(1); setQuery("");
            await refresh();
        } catch (cause) {
            const status = isAxiosError(cause) ? cause.response?.status : undefined;
            if (status === 409) setError("An invitation is already pending for this address.");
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
                {" · Expires "}<time dateTime={inv.expiresAt}>{new Date(inv.expiresAt).toLocaleString()}</time>{" "}
                <button type="button" aria-label={"Revoke invitation for " + inv.recipientEmailAddress}
                    onClick={() => void revoke(inv)}>Revoke</button>
            </li>)}</ul>
            <button type="button" disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous invitations</button>
            <button type="button" disabled={page >= pending.data.meta.totalPages} onClick={() => setPage(page + 1)}>Next invitations</button>
        </>}
    </fieldset>;
}
