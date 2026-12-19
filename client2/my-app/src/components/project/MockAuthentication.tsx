import { useEffect, useState, type FormEvent } from "react";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Policy = {type: "none"} | {type: "basic"; username: string};

function Editor({project}: {project: string}) {
    const url = BASE_URL + "/projects/" + project + "/settings/mock-auth";
    const [current, setCurrent] = useState<Policy>();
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
        const password = form.elements.namedItem("password") as HTMLInputElement;
        const username = (form.elements.namedItem("username") as HTMLInputElement).value;
        const data = {type: "basic", username, password: password.value};
        password.value = "";
        if (!username.trim() || username.includes(":") || new TextEncoder().encode(username).length > 255) {
            setError("Enter a username without a colon, up to 255 bytes.");
            return;
        }
        if (new TextEncoder().encode(data.password).length > 72) {
            setError("Password must be at most 72 bytes.");
            return;
        }
        setBusy(true);
        setError("");
        try {
            const result = await apiClient({url, method: "PUT", data});
            setCurrent(result.data);
            setSaved(true);
        } catch {
            setError("Could not save HTTP mock authentication. Check your permissions and try again.");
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
        } catch {
            setError("Could not disable HTTP mock authentication.");
        } finally {
            setBusy(false);
        }
    }
    if (!current) return error ? <p role="alert">{error}</p> : <p>Loading HTTP mock authentication…</p>;
    return <fieldset disabled={busy}>
        <legend>HTTP mock authentication</legend>
        <p role="status">{current.type === "basic" ? "HTTP Basic enabled for " + current.username : "Anyone with the URL can call these HTTP mocks."}</p>
        <p>Use HTTPS. The Authorization header is removed before matching, logging and recording.</p>
        <form key={current.type} onSubmit={save}>
            <label>Mock username <input name="username" required autoComplete="off" defaultValue={current.type === "basic" ? current.username : ""}/></label>
            <label>New mock password <input type="password" name="password" required autoComplete="new-password"/></label>
            <button type="submit">{current.type === "basic" ? "Replace credentials" : "Enable HTTP Basic"}</button>
            {current.type === "basic" && <button type="button" onClick={() => void disable()}>Disable authentication</button>}
        </form>
        {saved && <p role="status">Credentials saved.</p>}
        {error && <p role="alert">{error}</p>}
    </fieldset>;
}

export default function MockAuthentication({project}: {project: string}) {
    const [open, setOpen] = useState(false);
    return <div>
        <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>HTTP mock authentication</button>
        {open && <Editor key={project} project={project}/>}
    </div>;
}
