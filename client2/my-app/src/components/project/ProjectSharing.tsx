import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import MockAuthentication from "./MockAuthentication";

type Role = "read" | "write" | "admin";
type Recipient = {kind: "workspace" | "user" | "team"; id: number; name: string; role?: Role};
type Access = {role: Role; subjects: Recipient[]};
const labels = {read: "Read", write: "Write", admin: "Admin"};

function AccessList({project, hideAuth}: {project: string; hideAuth?: boolean}) {
    const url = BASE_URL + "/projects/" + project + "/roles";
    const client = useQueryClient();
    const [filter, setFilter] = useState("");
    const [busy, setBusy] = useState(false);
    const [message, setMessage] = useState("");
    const query = useQuery<Access>({
        queryKey: ["projectRoles", project], retry: false, gcTime: 0,
        queryFn: async ({signal}) => (await apiClient({url, signal})).data,
    });
    async function change(recipient: Recipient, role: string) {
        if (recipient.kind === "workspace" && role &&
            !window.confirm("Give " + role + " access to everyone, including future accounts?")) return;
        if (recipient.role === "admin" && !window.confirm("Remove admin rights from " + recipient.name + "? You may lose access.")) return;
        const path = recipient.kind === "workspace" ? "/workspace" : "/" + recipient.kind + "/" + recipient.id;
        setBusy(true);
        setMessage("");
        try {
            await apiClient({url: url + path, method: role ? "PUT" : "DELETE", data: role ? {role} : undefined});
            await client.invalidateQueries({queryKey: ["projects"]});
        } catch {
            setMessage("Could not change access. Check your permissions and try again.");
        } finally {
            await query.refetch();
            setBusy(false);
        }
    }
    if (query.isError) return <p role="alert">Could not load project access. Check your permissions.</p>;
    if (!query.data) return <p>Loading project access…</p>;
    const editable = query.data.role === "admin";
    const recipients = query.data.subjects.filter(r => r.name.toLowerCase().includes(filter.trim().toLowerCase()));
    return <fieldset disabled={busy}>
        <legend>Your access · {labels[query.data.role]}</legend>
        <p>The highest role applies across personal, team and workspace grants. Workspace admins always have access.</p>
        {editable && <p>Read lets people view this project. Write also lets them edit stubs and settings. Admin lets them share the project.</p>}
        {editable && !hideAuth && <MockAuthentication project={project}/>}
        <label>Find recipient <input type="search" value={filter} onChange={e => setFilter(e.target.value)}/></label>
        {message && <p role="alert">{message}</p>}
        {!recipients.length && <p>{filter ? "No matching recipients." : "No explicit grants."}</p>}
        {recipients.map(r => {
            const name = r.kind === "workspace" ? r.name : r.kind + " · " + r.name;
            return <div key={r.kind + r.id}>
                {editable ? <label>{name} <select value={r.role ?? ""} onChange={e => void change(r, e.target.value)}>
                    <option value="">No direct role</option>
                    {Object.entries(labels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                </select></label> : <p>{name} · {r.role && labels[r.role]}</p>}
            </div>;
        })}
    </fieldset>;
}

export default function ProjectSharing({project, hideAuth}: {project: string; hideAuth?: boolean}) {
    const [open, setOpen] = useState(false);
    return <>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>Project access</button>
        {open && <section className="request-log" aria-label="Project access">
            <AccessList hideAuth={hideAuth} key={project} project={project}/>
        </section>}
    </>;
}
