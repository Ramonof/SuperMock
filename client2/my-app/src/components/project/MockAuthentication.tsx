import { useEffect, useState, type FormEvent } from "react";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Policy = {type: "none"} | {type: "basic"; username: string} | {type: "header"; header: string}
    | {type: "oidc"; header: string; issuer: string; audiences?: string[]};

export function MockSecurity({project}: {project: string}) {
    const url = BASE_URL + "/projects/" + project + "/settings/mock-auth";
    const [current, setCurrent] = useState<Policy>();
    const [choice, setChoice] = useState("");
    const [busy, setBusy] = useState(false);
    const [saved, setSaved] = useState(false);
    const [error, setError] = useState("");
    useEffect(() => {
        const controller = new AbortController();
        apiClient({url, signal: controller.signal}).then(({data}) => {
            if (!controller.signal.aborted) setCurrent(data);
        }).catch(() => {
            if (!controller.signal.aborted) setError("Could not load HTTP mock authentication. Reopen to retry.");
        });
        return () => controller.abort();
    }, [url]);

    async function save(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        setSaved(false);
        const form = event.currentTarget;
        const input = (name: string) => form.elements.namedItem(name) as HTMLInputElement;
        const secret = input("secret")?.value;
        if (input("secret")) input("secret").value = "";
        let data;
        if (input("methodType").value === "oidc") {
            data = {
                type: "oidc", issuer: input("issuer").value.trim(), header: input("header").value.trim(),
                audiences: input("audiences").value.split("\n").map(a => a.trim()).filter(Boolean),
            };
        } else if (input("methodType").value === "header") {
            const header = input("header").value.trim();
            const predicate = input("predicate").value;
            data = {type: "header", header, matcher: {[predicate]: secret}};
        } else {
            const username = input("username").value;
            if (!username.trim() || username.includes(":") || new TextEncoder().encode(username).length > 255) {
                setError("Enter a username without a colon, up to 255 bytes.");
                return;
            }
            if (new TextEncoder().encode(secret).length > 72) {
                setError("Password must be at most 72 bytes.");
                return;
            }
            data = {type: "basic", username, password: secret};
        }
        setBusy(true);
        setError("");
        try {
            const result = await apiClient({url, method: "PUT", data});
            setCurrent(result.data);
            setSaved(true);
        } catch {
            setError("Could not save HTTP mock authentication. Check the rule, permissions and server settings.");
        } finally {
            setBusy(false);
        }
    }
    async function disable() {
        if (!window.confirm("Allow anyone with the URL to call this project’s HTTP mocks?")) return;
        setBusy(true);
        setError("");
        try {
            await apiClient({url, method: "DELETE"});
            setCurrent({type: "none"});
            setSaved(false);
            setChoice("");
        } catch {
            setError("Could not disable HTTP mock authentication.");
        } finally {
            setBusy(false);
        }
    }
    if (!current) return error ? <p role="alert">{error}</p> : <p>Loading HTTP mock authentication…</p>;
    const mode = choice || (current.type === "none" ? "basic" : current.type);
    const status = current.type === "basic" ? "HTTP Basic enabled for " + current.username :
        current.type === "oidc" ? "OpenID Connect enabled for " + current.issuer + " via " + current.header :
        current.type === "header" ? "Header match enabled for " + current.header : "Anyone with the URL can call these HTTP mocks.";
    return <fieldset disabled={busy}>
        <legend>HTTP mock authentication</legend>
        <p role="status">{status}</p>
        <p>Use HTTPS. The credential header is removed before matching, logging and recording.</p>
        <form key={current.type} onSubmit={save}>
            <label>Authentication method <select name="methodType" value={mode} onChange={e => {
                setChoice(e.target.value);
                setError("");
                setSaved(false);
            }}>
                <option value="basic">HTTP Basic</option>
                <option value="header">Header match</option>
                <option value="oidc">OpenID Connect</option>
            </select></label>
            {mode === "oidc" ? <div key="oidc">
                <p>Use a trusted issuer from SUPERMOCK_MOCK_OIDC_ISSUERS. Require an audience to restrict tokens to your API.</p>
                <label>Issuer URL <input type="url" name="issuer" required defaultValue={current.type === "oidc" ? current.issuer : ""}/></label>
                <label>JWT header <input name="header" required defaultValue={current.type === "oidc" ? current.header : "Authorization"}/></label>
                <label>Required audiences (one per line) <textarea name="audiences" defaultValue={current.type === "oidc" ? current.audiences?.join("\n") : ""}/></label>
            </div> : mode === "header" ? <div key="header">
                <p>Use an exact match for API keys. Other rules may accept many values. The server requires SUPERMOCK_DB_CONNECTION_KEY.</p>
                <label>Credential header <input name="header" required defaultValue={current.type === "header" ? current.header : "X-Api-Key"}/></label>
                <label>Header condition <select name="predicate">
                    <option value="equalTo">Equals</option>
                    <option value="matches">Matches regular expression</option>
                    <option value="contains">Contains</option>
                    <option value="doesNotMatch">Does not match regular expression</option>
                    <option value="doesNotContain">Does not contain</option>
                </select></label>
                <label>Expected header value <input type="password" name="secret" required autoComplete="new-password"/></label>
            </div> : <div key="basic">
                <label>Mock username <input name="username" required autoComplete="off" defaultValue={current.type === "basic" ? current.username : ""}/></label>
                <label>New mock password <input type="password" name="secret" required autoComplete="new-password"/></label>
            </div>}
            <button type="submit">{current.type !== "none" ? (mode === "oidc" ? "Save OpenID Connect" : "Replace credentials") :
                mode === "oidc" ? "Enable OpenID Connect" : mode === "header" ? "Enable header match" : "Enable HTTP Basic"}</button>
            {current.type !== "none" && <button type="button" onClick={() => void disable()}>Disable authentication</button>}
        </form>
        {saved && <p role="status">{current.type === "oidc" ? "OpenID Connect settings saved." : "Credentials saved."}</p>}
        {error && <p role="alert">{error}</p>}
    </fieldset>;
}

export default function MockAuthentication({project}: {project: string}) {
    const [open, setOpen] = useState(false);
    return <div>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>HTTP mock authentication</button>
        {open && <MockSecurity key={project} project={project}/>}
    </div>;
}
