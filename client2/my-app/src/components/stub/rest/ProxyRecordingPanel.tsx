import { useEffect, useMemo, useRef, useState } from "react";
import { isAxiosError } from "axios";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { downloadRecordingFile, downloadSnapshot } from "./recordingDownload";
import RecordingTransformers, { recordingTransformers } from "./RecordingTransformers";

const policies = {
    "": "Report conflicts (default)",
    ignore: "Keep the first response",
    overwrite: "Replace the saved response",
    create_new: "Keep all responses, newest first",
    create_scenarios: "Replay responses in order",
};
type Policy = keyof typeof policies;
type Session = { deferred?: {persist: boolean; repeatsAsScenarios: boolean}; id?: string; target?: string; duplicatePolicy?: Policy; ruleCount?: number };

type HeaderMode = "none" | "selected" | "all";

function headerOptions(mode: HeaderMode, raw: string, ignoreCase: boolean) {
    if (mode === "none") return {};
    const names = raw.trim() ? raw.split(",").map(name => name.trim()) : [];
    if (names.some(name => !/^[a-zA-Z0-9!#$%&'*+.^_`|~-]{1,255}$/.test(name))) {
        return {error: "Enter valid header names separated by commas."};
    }
    if (new Set(names.map(name => name.toLowerCase())).size !== names.length) {
        return {error: "List each header only once, regardless of case."};
    }
    if (mode === "all") return {value: {captureAllHeaders: true, ...(names.length > 0 && {excludeHeaders: names})}};
    if (!names.length) return {error: "Enter at least one header to match."};
    return {value: {captureHeaders: Object.fromEntries(names.map(name => [name, ignoreCase ? {caseInsensitive: true} : {}]))}};
}

type RecordedMapping = {response?: {bodyFileName?: string; transformerParameters?: {supermockBodyFiles?: Record<string, string>}}};

function externalFiles(mappings: RecordedMapping[] = []) {
    return mappings.flatMap(({response}) => {
        const name = response?.bodyFileName;
        return name && /^recorded-[0-9a-f-]{36}\.(txt|bin)$/.test(name) && !response?.transformerParameters?.supermockBodyFiles?.[name] ? [name] : [];
    });
}

// A request can finish after the panel closes or the operator changes projects.
function usePanelActive() {
    const active = useRef(true);
    useEffect(() => {
        active.current = true;
        return () => { active.current = false; };
    }, []);
    return active;
}

function RecordingFiles({project, names}: {project: string; names: string[]}) {
    const active = usePanelActive();
    const download = useMutation({
        mutationFn: async (name: string) => {
            const {data} = await apiClient({url: BASE_URL + `/mock-apis/${project}/files/${encodeURIComponent(name)}`, responseType: "blob"});
            if (!active.current) return;
            downloadRecordingFile(name, data);
        }
    });
    return <details className="recording-options">
        <summary>Response files ({names.length})</summary>
        <p>Save these files in __files beside the downloaded mappings. Deleting a mapping also deletes its file.</p>
        {names.map(name => <button key={name} type="button" disabled={download.isPending}
            onClick={() => download.mutate(name)}>Download {name}</button>)}
        {download.isError && <p role="alert">Could not download the response file. Check access and try again.</p>}
    </details>;
}

function validThreshold(raw: string) {
    const value = raw.trim();
    if (!value) return true;
    const match = /^([0-9]+(?:\.[0-9]+)?)\s*(b|kb|mb|gb)?$/i.exec(value);
    if (!match || value.length > 64) return false;
    const power = ["b", "kb", "mb", "gb"].indexOf(match[2]?.toLowerCase() ?? "b");
    return Number(match[1]) * 1024 ** power < 2 ** 63;
}

const example = '[{"template":{"request":{"headers":{"X-Plan":{"equalTo":"{{ recordedValue }}"}}}}}]';

function parseRules(raw: string): { value?: unknown[]; error?: string } {
    if (!raw.trim()) return {};
    if (new TextEncoder().encode(raw).length > 65536) return { error: "Rules must fit in 64 KiB." };
    try {
        const value: unknown = JSON.parse(raw);
        if (Array.isArray(value) && value.length > 0 && value.length <= 128 &&
            value.every(rule => rule?.template?.request && typeof rule.template.request === "object" && !Array.isArray(rule.template.request))) {
            return { value };
        }
        return { error: "Enter 1 to 128 rules, each with a template.request object." };
    } catch {
        return { error: "Enter a valid JSON array of recording rules." };
    }
}

export default function ProxyRecordingPanel({ project }: { project: string }) {
    const active = usePanelActive();
    const client = useQueryClient();
    const key = ["proxyRecording", project];
    const url = BASE_URL + `/projects/${project}/recording`;
    const recordingURL = BASE_URL + `/mock-apis/${project}/recordings`;
    const [deferred, setDeferred] = useState(false);
    const [persist, setPersist] = useState(true);
    const [repeats, setRepeats] = useState(true);
    const [headerMode, setHeaderMode] = useState<HeaderMode>("none");
    const [selectedHeaders, setSelectedHeaders] = useState("");
    const [excludedHeaders, setExcludedHeaders] = useState("");
    const [ignoreCase, setIgnoreCase] = useState(false);
    const headers = headerOptions(headerMode, headerMode === "all" ? excludedHeaders : selectedHeaders, ignoreCase);
    const [transformerNames, setTransformerNames] = useState("");
    const [transformerParameters, setTransformerParameters] = useState("");
    const [disabledSession, setDisabledSession] = useState<string>();
    const transformers = useMemo(() => recordingTransformers(transformerNames, transformerParameters), [transformerNames, transformerParameters]);
    const [textSize, setTextSize] = useState("");
    const [binarySize, setBinarySize] = useState("");
    const invalidSize = !validThreshold(textSize) || !validThreshold(binarySize);
    const [result, setResult] = useState<{id: string; count: number; href: string; ids: boolean; files: string[]}>();
    useEffect(() => () => { if (result) URL.revokeObjectURL(result.href); }, [result]);
    const [target, setTarget] = useState("");
    const [policy, setPolicy] = useState<Policy>("");
    const [rawRules, setRules] = useState("");
    const rules = useMemo(() => parseRules(rawRules), [rawRules]);
    const current = useQuery<Session>({ queryKey: key, queryFn: async () => (await apiClient({ url })).data });
    const snapshot = useMutation({
        mutationFn: async (sessionId: string) => {
            const {data, headers} = await apiClient({url: recordingURL + "/snapshot", method: "POST",
                data: {persist: false, filters: {sessionId}}});
            if (!active.current || client.getQueryData<Session>(key)?.id !== sessionId) return;
            setDisabledSession(headers?.["x-supermock-recording-transformers"] === "disabled" ? sessionId : undefined);
            return downloadSnapshot(`recording-${sessionId}-snapshot.json`, data);
        },
        onError: error => {
            if (isAxiosError(error) && error.response?.status === 409) client.invalidateQueries({queryKey: key});
        },
    });
    const change = useMutation({
        mutationFn: async (session: Session & { discard?: boolean }): Promise<Session> => {
            if (session.id && session.deferred) {
                if (session.discard) {
                    await apiClient({ url, method: "DELETE", params: {id: session.id, discard: true} });
                } else {
                    const {data, headers: responseHeaders} = await apiClient({url: recordingURL + "/stop", method: "POST", params: {sessionId: session.id}});
                    if (!active.current) return {};
                    setDisabledSession(responseHeaders?.["x-supermock-recording-transformers"] === "disabled" ? session.id : undefined);
                    const blob = new Blob([JSON.stringify(data)], {type: "application/json"});
                    setResult({id: session.id, count: (data.mappings ?? data.ids).length, ids: !!data.ids, files: externalFiles(data.mappings), href: URL.createObjectURL(blob)});
                }
                return {};
            }
            if (!session.id && deferred) {
                const started = await apiClient({url: recordingURL + "/start", method: "POST",
                    data: {targetBaseUrl: target.trim(), persist, repeatsAsScenarios: repeats, ...headers.value, ...transformers.value,
                        ...((textSize.trim() || binarySize.trim()) && {extractBodyCriteria: {
                            ...(textSize.trim() && {textSizeThreshold: textSize.trim()}),
                            ...(binarySize.trim() && {binarySizeThreshold: binarySize.trim()}),
                        }}),
                    }});
                setTransformerNames("");
                setTransformerParameters("");
                const running = (await apiClient({url})).data;
                setDisabledSession(started.headers?.["x-supermock-recording-transformers"] === "disabled" ? running.id : undefined);
                return running;
            }
            return (await apiClient(session.id
            ? { url, method: "DELETE", params: { id: session.id } }
            : { url, method: "POST", data: {
                target: target.trim(), ...(policy && { duplicatePolicy: policy }),
                ...(rules.value && { stubTemplateTransformationRules: rules.value }),
            } })).data;
        },
        onSuccess: session => {
            if (session.id) { setRules(""); setResult(undefined); }
            client.setQueryData(key, session);
            client.invalidateQueries({ queryKey: ["getRestStubs", project] });
        },
        onError: () => client.invalidateQueries({ queryKey: key }),
    });
    const detail = isAxiosError(change.error) && typeof change.error.response?.data === "string"
        ? change.error.response.data.trim() : "Could not change recording session.";
    return <section aria-label="Traffic recording" className="request-log">
        {disabledSession && disabledSession === (current.data?.id ?? result?.id) &&
            <p role="alert">Recording transformers are disabled on this server. The requested transformations will not be applied.</p>}
        {result && <p role="status"><a download={`recording-${result.id}.json`} href={result.href}>
            Download recording ({result.count} {result.ids ? "IDs" : "mappings"})</a> · Save this file before leaving or starting another recording.</p>}
        {!!result?.files.length && <RecordingFiles key={result.id} project={project} names={result.files} />}
        {current.data?.id ? <>
            <p>Recording to {current.data.target}</p>
            {!!current.data.ruleCount && <p>Active recording rules · {current.data.ruleCount}</p>}
            {current.data.deferred ? <>
                <p>{current.data.deferred.persist ? "Mappings will be saved when recording stops." : "Download only. Mappings will not be added to this project."}</p>
                <p>{current.data.deferred.repeatsAsScenarios ? "Replay responses in order" : "Keep the first response"}</p>
                <button type="button" disabled={change.isPending || snapshot.isPending}
                    onClick={() => current.data?.id && snapshot.mutate(current.data.id)}>
                    {snapshot.isPending ? "Preparing snapshot…" : "Download snapshot"}
                </button>
                {snapshot.variables === current.data.id && <>
                    {snapshot.isSuccess && <p role="status">{snapshot.data
                        ? `Snapshot downloaded (${snapshot.data} mappings). Recording continues.`
                        : "No mappings yet. Send a request through the recorder and try again."}</p>}
                    {snapshot.isError && <p role="alert">Could not download the snapshot. Check the recording session and try again.</p>}
                </>}
                <button type="button" disabled={change.isPending || snapshot.isPending} onClick={() => {
                    if (current.data && window.confirm("Discard all pending mappings and stop recording?"))
                        change.mutate({...current.data, discard: true});
                }}>Discard recording</button>
            </> : <p>Duplicate requests · {policies[current.data.duplicatePolicy ?? ""]}</p>}
        </> : <>
            <div className="recording-options">
                <label>Target API base URL
                    <input type="url" value={target} onChange={e => setTarget(e.target.value)}
                        disabled={change.isPending} placeholder="https://api.example.com" />
                </label>
                <label><input type="checkbox" checked={deferred} disabled={change.isPending}
                    onChange={e => { setDeferred(e.target.checked); change.reset(); }} /> Collect mappings until stopped</label>
                {deferred ? <>
                    <label><input type="checkbox" checked={persist} disabled={change.isPending}
                        onChange={e => setPersist(e.target.checked)} /> Save mappings to project</label>
                    <label><input type="checkbox" checked={repeats} disabled={change.isPending}
                        onChange={e => setRepeats(e.target.checked)} /> Replay repeated requests in order</label>
                    <label>Request headers
                        <select value={headerMode} disabled={change.isPending}
                            onChange={e => { setHeaderMode(e.target.value as HeaderMode); change.reset(); }}>
                            <option value="none">Ignore headers</option>
                            <option value="selected">Match selected headers</option>
                            <option value="all">Match all eligible headers</option>
                        </select>
                    </label>
                    {headerMode === "selected" && <>
                        <label>Headers to match
                            <input value={selectedHeaders} disabled={change.isPending} placeholder="X-Plan, Accept" aria-invalid={!!headers.error}
                                onChange={e => { setSelectedHeaders(e.target.value); change.reset(); }} />
                        </label>
                        <label><input type="checkbox" checked={ignoreCase} disabled={change.isPending}
                            onChange={e => setIgnoreCase(e.target.checked)} /> Ignore case in header values</label>
                    </>}
                    {headerMode === "all" && <>
                        <label>Headers to exclude
                            <input value={excludedHeaders} disabled={change.isPending} placeholder="User-Agent, X-Trace-Id" aria-invalid={!!headers.error}
                                onChange={e => { setExcludedHeaders(e.target.value); change.reset(); }} />
                        </label>
                        <p>Custom headers can contain secrets. Exclude sensitive fields or match only selected headers.</p>
                    </>}
                    {headers.error && <p role="alert">{headers.error}</p>}
                </> : <label>Duplicate requests
                    <select value={policy} onChange={e => setPolicy(e.target.value as Policy)} disabled={change.isPending}>
                        {Object.entries(policies).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                    </select>
                </label>}
            </div>
            {deferred && <details className="recording-options">
                <summary>Response file thresholds</summary>
                <p>Leave a field blank to keep that type inline. Use 0 to extract every non-empty body.
                    Text counts UTF-16 units. Binary data counts bytes.</p>
                <div className="recording-options">
                    <label>Extract text above
                        <input value={textSize} placeholder="2 KB" disabled={change.isPending} aria-invalid={!validThreshold(textSize)}
                            onChange={e => { setTextSize(e.target.value); change.reset(); }} />
                    </label>
                    <label>Extract binary above
                        <input value={binarySize} placeholder="1 MB" disabled={change.isPending} aria-invalid={!validThreshold(binarySize)}
                            onChange={e => { setBinarySize(e.target.value); change.reset(); }} />
                    </label>
                </div>
                {(textSize.trim() || binarySize.trim()) && <p>{persist ? "Download response files separately after stopping." :
                    "The download includes response files encoded in Base64."}</p>}
            </details>}
            {deferred && invalidSize && <p role="alert">Use a non-negative size, such as 512, 1.5 KB, 2 MB or 1 GB.</p>}
            {deferred && <RecordingTransformers names={transformerNames} parameters={transformerParameters}
                disabled={change.isPending} error={transformers.error}
                onChange={(names, parameters) => { setTransformerNames(names); setTransformerParameters(parameters); change.reset(); }} />}
            {!deferred && <><details className="recording-options">
                <summary>Request matching rules</summary>
                <p>Optional JSON array. Use {"{{ recordedValue }}"} to match a recorded value. Only capture non-sensitive fields.</p>
                <label>Recording rules (JSON)
                    <textarea rows={5} value={rawRules} placeholder={example} disabled={change.isPending}
                        spellCheck={false} aria-invalid={!!rules.error}
                        onChange={event => { setRules(event.target.value); change.reset(); }} />
                </label>
                {!rawRules && <button type="button" disabled={change.isPending}
                    onClick={() => setRules(example)}>Use X-Plan example</button>}
                {rules.error && <p role="alert">{rules.error}</p>}
            </details>
            {policy === "overwrite" && <p>Matching static responses will be replaced, including manually created ones.</p>}
            {policy === "create_scenarios" && <p>Each request pattern gets its own sequence. The last response repeats.</p>}</>}
        </>}
        <button type="button" disabled={!current.data || change.isPending || snapshot.isPending || (!current.data.id && (!target.trim() || (deferred ? !!headers.error || invalidSize || !!transformers.error : !!rules.error)))}
            onClick={() => current.data && change.mutate(current.data)}>{current.data?.deferred ? (current.data.deferred.persist ? "Stop and save" : "Stop and prepare download") :
                current.data?.id ? "Stop recording" : "Start recording"}</button>
        {current.isError && <p role="alert">Could not load recording session.</p>}
        {change.isError && <p role="alert">{detail}</p>}
    </section>;
}
