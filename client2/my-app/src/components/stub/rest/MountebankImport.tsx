import { Button } from "@chakra-ui/react";
import { useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { useEffect, useRef, useState } from "react";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { readImposters, type Imposter } from "./mountebankDocument";

export default function MountebankImport({project}: {project: string}) {
    const client = useQueryClient();
    const file = useRef<HTMLInputElement>(null);
    const active = useRef(true);
    useEffect(() => {
        active.current = true;
        return () => { active.current = false; };
    }, []);
    const [busy, setBusy] = useState(false);
    const [items, setItems] = useState<Imposter[]>([]);
    const [selection, setSelection] = useState("");
    const [error, setError] = useState("");
    const [message, setMessage] = useState("");
    const chosen = selection === "" ? undefined : items[Number(selection)];

    function clear() {
        setItems([]);
        setSelection("");
        setError("");
        setMessage("");
    }

    async function upload(data: string) {
        if (!active.current) return;
        setBusy(true);
        setError("");
        try {
            const result = await apiClient<{imported: number}>({
                url: BASE_URL + `/projects/${project}/mountebank`, method: "POST",
                headers: {"Content-Type": "application/json"}, data,
            });
            client.invalidateQueries({queryKey: ["getRestStubs", project]});
            client.invalidateQueries({queryKey: ["restScenarios", project]});
            clear();
            const count = result.data.imported;
            setMessage(`Imported ${count} Mountebank ${count === 1 ? "stub" : "stubs"}.`);
        } catch (err) {
            const detail = isAxiosError(err) && typeof err.response?.data === "string" ? err.response.data.trim() : "";
            setError(detail || "Mountebank import failed. Check the selected service and try again.");
        } finally {
            setBusy(false);
        }
    }

    async function read(input: File) {
        clear();
        if (input.size > 5 * 1024 * 1024) {
            setError("Mountebank files must fit in 5 MiB.");
            return;
        }
        setBusy(true);
        try {
            const source = await input.text();
            if (!active.current) return;
            const next = readImposters(source);
            setItems(next);
            if (next.length === 1 && next[0].data) {
                setSelection("0");
                await upload(next[0].data);
            }
        } catch (err) {
            setError(err instanceof Error && !(err instanceof SyntaxError) ? err.message : "Select a valid Mountebank JSON file.");
        } finally {
            setBusy(false);
        }
    }

    return <>
        <Button type="button" isDisabled={busy} onClick={() => file.current?.click()}>Import Mountebank</Button>
        <input ref={file} hidden type="file" disabled={busy} aria-label="Mountebank JSON file" accept=".json,application/json"
            onChange={event => {
                const input = event.target.files?.[0];
                event.target.value = "";
                if (input) void read(input);
            }} />
        {items.length > 0 && <fieldset className="mb-import" disabled={busy}>
            <label>Service to import
                <select value={selection} onChange={event => { setSelection(event.target.value); setError(""); }}>
                    <option value="">Select an HTTP or HTTPS service</option>
                    {items.map((item, i) => <option key={i} value={i} disabled={!item.data}>{item.label}</option>)}
                </select>
            </label>
            <span>Only the selected configuration is uploaded. Request history stays on this device.</span>
            {chosen?.allowCORS && <span>This service responds to CORS preflight requests.</span>}
            <Button type="button" isDisabled={busy || !chosen?.data}
                onClick={() => chosen?.data && upload(chosen.data)}>Import selected service</Button>
            <Button type="button" isDisabled={busy} onClick={clear}>Cancel</Button>
        </fieldset>}
        {busy && <span role="status">Preparing Mountebank import…</span>}
        {error && <span role="alert">{error}</span>}
        {message && <span role="status">{message}</span>}
    </>;
}
