import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Account = { id: number; user: string; role: "admin" | "user" };
type Link = { id: string; issuer: string; subject: string };

function Editor({ account }: { account: Account }) {
    const client = useQueryClient();
    const url = BASE_URL + "/users/" + account.id + "/oidc";
    const key = ["oidc-link", account.id];
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [issuer, setIssuer] = useState("");
    const [subject, setSubject] = useState("");
    const link = useQuery<Link | null>({
        queryKey: key, gcTime: 0, retry: false, refetchOnWindowFocus: false,
        queryFn: async ({signal}) => {
            try {
                return (await apiClient({url, signal})).data;
            } catch (cause) {
                if (isAxiosError(cause) && cause.response?.status === 404) return null;
                throw cause;
            }
        },
    });

    async function change(existing: Link | null) {
        if (busy) return;
        const confirmText = existing
            ? "Unlink " + account.user + " from " + existing.issuer + "? Active SSO sessions will end."
            : "Allow " + subject + " at " + issuer + " to sign in as " + account.user + " (" + account.role + ")?";
        if (!window.confirm(confirmText)) return;
        setBusy(true);
        setError("");
        try {
            if (existing) {
                await apiClient({url, method: "DELETE", params: {id: existing.id}});
                client.setQueryData(key, null);
            } else {
                const result = await apiClient({url, method: "PUT", data: {issuer, subject}});
                client.setQueryData(key, result.data);
            }
            setIssuer(""); setSubject("");
        } catch (cause) {
            const status = isAxiosError(cause) ? cause.response?.status : undefined;
            setError(status === 409 ? "The account or external identity is already linked."
                : status === 404 ? "Account or link no longer exists. Check the current details."
                : "Could not update the SSO link. Check the issuer, subject and your access.");
            if (status === 404 || status === 409) await link.refetch();
        } finally { setBusy(false); }
    }

    if (link.isError) return <p role="alert">Could not load the SSO link. <button type="button"
        onClick={() => void link.refetch()}>Retry</button></p>;
    if (link.data === undefined) return <p role="status">Loading SSO link…</p>;
    const current = link.data;
    return <fieldset className="oidc-link" disabled={busy}>
        <legend>Single sign-on for {account.user}</legend>
        {current ? <>
            <p>Issuer · {current.issuer}</p>
            <p>Subject · {current.subject}</p>
            <button type="button" onClick={() => void change(current)}>Unlink SSO</button>
        </> : <form onSubmit={e => { e.preventDefault(); void change(null); }}>
            <p>Copy the exact issuer and subject from the identity provider for this application.</p>
            <label>OIDC issuer <input type="url" pattern="https://.+" required autoComplete="off"
                value={issuer} onChange={e => setIssuer(e.target.value)} placeholder="https://login.example.org/tenant" /></label>
            <label>OIDC subject <input required maxLength={255} autoComplete="off"
                value={subject} onChange={e => setSubject(e.target.value)} /></label>
            <button type="submit" disabled={!issuer.trim() || !subject.trim()}>Link SSO</button>
        </form>}
        {error && <p role="alert">{error}</p>}
    </fieldset>;
}

export default function OIDCLinkEditor({ account }: { account: Account }) {
    const [open, setOpen] = useState(false);
    return <>
        <button type="button" aria-expanded={open} aria-label={"Manage SSO for " + account.user}
            onClick={() => setOpen(!open)}>SSO</button>
        {open && <Editor account={account} />}
    </>;
}
