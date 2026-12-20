import { useEffect, useMemo, useState, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { useRecordingBodyPattern } from "./useRecordingBodyPattern";
import { useRecordingHeaders } from "./useRecordingHeaders";
import { downloadSnapshot } from "./recordingDownload";

type Entry = {
    request_id: string;
    response_uuid?: string;
    method: string;
    path: string;
    status: number;
    grpc_code?: number;
};

function retained(entry: Entry) {
    return entry.grpc_code === undefined && entry.status >= 200 && entry.status < 600 && entry.response_uuid;
}

type Props = {
    project: string;
    entries?: Entry[];
    children: (selector: (entry: Entry) => ReactNode) => ReactNode;
};

export default function JournalSnapshot({project, entries, children}: Props) {
    const client = useQueryClient();
    const available = useMemo(() => new Set(entries?.flatMap(entry => {
        const uuid = retained(entry);
        return uuid ? [uuid] : [];
    })), [entries]);
    const [selection, setSelection] = useState<string[]>([]);
    const [repeats, setRepeats] = useState(true);
    const headers = useRecordingHeaders(true);
    const body = useRecordingBodyPattern(true);
    const selected = selection.filter(id => available.has(id));
    useEffect(() => {
        setSelection(previous => previous.some(id => !available.has(id))
            ? previous.filter(id => available.has(id)) : previous);
    }, [available]);

    const snapshot = useMutation({
        gcTime: 0,
        mutationFn: async ({persist, ids, repeatsAsScenarios}: {persist: boolean; ids: string[]; repeatsAsScenarios: boolean}) => {
            // An omitted ID filter can refer to the entire project journal.
            if (!ids.length) throw new Error("Select a recorded response.");
            const {data} = await apiClient({
                url: BASE_URL + `/mock-apis/${project}/recordings/snapshot`, method: "POST",
                data: {persist, filters: {ids, allowNonProxied: true}, repeatsAsScenarios, ...headers.value, ...body.value,
                    ...(persist && {outputFormat: "IDS"})},
            });
            return data;
        },
        onSuccess: (data, {persist}) => {
            if (persist && data.ids.length) {
                client.invalidateQueries({queryKey: ["getRestStubs", project]});
                client.invalidateQueries({queryKey: ["restScenarios", project]});
            }
        },
    });
    const pending = snapshot.isPending;
    const submit = (persist: boolean) => {
        if (!selected.length || pending || headers.error) return;
        if (persist && !window.confirm(`Add stubs from ${selected.length} selected responses to this project?`)) return;
        snapshot.mutate({persist, ids: selected, repeatsAsScenarios: repeats}, {
            // React Query omits this callback after leaving the current project or filter.
            onSuccess: data => {
                if (!persist) downloadSnapshot(`project-${project}-snapshot.json`, data);
                else setSelection([]);
            },
        });
    };
    const select = (ids: string[]) => {
        setSelection(ids);
        snapshot.reset();
    };
    const count = snapshot.isSuccess ? (snapshot.variables.persist ? snapshot.data.ids : snapshot.data.mappings).length : 0;
    return <>
        {available.size > 0 && <fieldset className="journal-snapshot" disabled={pending}>
            <legend>Snapshot from recorded responses</legend>
            <button type="button" onClick={() => select(selected.length === available.size ? [] : [...available])}>
                {selected.length === available.size ? "Clear selection" : "Select all visible responses"}
            </button>
            <label><input type="checkbox" checked={repeats} onChange={event => {
                setRepeats(event.target.checked);
                snapshot.reset();
            }} /> Replay repeats in order</label>
            <details className="recording-options">
                <summary>Snapshot matching</summary>
                <p>Only recorded request fields are available. Missing headers do not create matchers.</p>
                {headers.fields(pending, snapshot.reset)}
                {body.fields(pending, snapshot.reset)}
            </details>
            <button type="button" disabled={!selected.length || pending || !!headers.error} onClick={() => submit(false)}>Download selected ({selected.length})</button>
            <button type="button" disabled={!selected.length || pending || !!headers.error} onClick={() => submit(true)}>Save selected to project</button>
            {pending && <p role="status">Preparing snapshot…</p>}
            {snapshot.isError && <p role="alert">{isAxiosError(snapshot.error) && snapshot.error.response?.status === 413
                ? "Snapshot too large. Select fewer responses."
                : "Could not create the snapshot. Check project access and try again."}</p>}
            {snapshot.isSuccess && <p role="status">{count
                ? `${snapshot.variables.persist ? "Saved" : "Downloaded"} ${count} ${count === 1 ? "mapping" : "mappings"}.`
                : "No selected responses remain. Refresh the request log."}</p>}
        </fieldset>}
        {children(entry => {
            const id = retained(entry);
            if (!id || !available.has(id)) return null;
            return <label className="snapshot-row"><input type="checkbox" disabled={pending} checked={selected.includes(id)}
                aria-label={`Select response ${entry.request_id} · ${entry.method} ${entry.path}`}
                onChange={event => select(event.target.checked ? [...selected, id] : selected.filter(value => value !== id))} /> Include in snapshot</label>;
        })}
    </>;
}
