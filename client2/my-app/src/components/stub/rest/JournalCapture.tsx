import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";

type Settings = { recordBodies: boolean; recordResponses?: boolean; recordWebhookTraffic?: boolean; recordExpressionOutput?: boolean; includeBinaryBodies?: boolean; recordUrl?: boolean; recordOrigin?: boolean; recordClientIp?: boolean; headerNames?: string[]; queryNames?: string[]; cookieNames?: string[] };

export function JournalCaptureSettings({project}: {project: string}) {
    const client = useQueryClient();
    const key = ["journalSettings", project];
    const url = BASE_URL + `/projects/${project}/journal-settings`;
    const settings = useQuery<Settings>({queryKey: key, queryFn: async () => (await apiClient({url})).data});
    const [pending, setPending] = useState<Partial<Settings>>();
    const [headers, setHeaders] = useState<string>();
    const [cookies, setCookies] = useState<string>();
    const [query, setQuery] = useState<string>();
    const save = useMutation({
        mutationFn: async (update: Partial<Settings>): Promise<Settings> =>
            (await apiClient({url, method: "PUT", data: update})).data,
        onSuccess: (data, update) => {
            client.setQueryData(key, data);
            if (update.headerNames !== undefined) setHeaders(undefined);
            if (update.cookieNames !== undefined) setCookies(undefined);
            if (update.queryNames !== undefined) setQuery(undefined);
        },
        onSettled: () => setPending(undefined),
    });
    return <div>
        <label><input type="checkbox" checked={pending?.recordBodies ?? settings.data?.recordBodies ?? false}
            disabled={!settings.data || save.isPending || pending !== undefined} onChange={e => {
                setPending({recordBodies: e.target.checked});
                save.mutate({recordBodies: e.target.checked});
            }} />
            Record text request bodies (up to 1 MiB)</label>
        <label><input type="checkbox" checked={pending?.recordResponses ?? settings.data?.recordResponses ?? false}
            disabled={!settings.data || save.isPending || pending !== undefined} onChange={e => {
                const update = {recordResponses: e.target.checked};
                setPending(update);
                save.mutate(update);
            }} />Record HTTP responses (up to 1 MiB)</label>
        <small>Response bodies may contain sensitive data. Anyone who can read this journal can view them. Turning this off keeps previously recorded responses until the entries are deleted.</small>
        <label><input type="checkbox" checked={pending?.recordExpressionOutput ?? settings.data?.recordExpressionOutput ?? false}
            disabled={!settings.data || save.isPending || pending !== undefined} onChange={e => {
                setPending({recordExpressionOutput: e.target.checked});
                save.mutate({recordExpressionOutput: e.target.checked});
            }} />Record non-boolean request expression output</label>
        <label><input type="checkbox" checked={pending?.recordWebhookTraffic ?? settings.data?.recordWebhookTraffic ?? false}
            disabled={!settings.data || save.isPending || pending !== undefined} onChange={e => {
                setPending({recordWebhookTraffic: e.target.checked});
                save.mutate({recordWebhookTraffic: e.target.checked});
            }} />Record webhook requests and responses (up to 64 KiB per body)</label>
        <label><input type="checkbox" checked={pending?.includeBinaryBodies ?? settings.data?.includeBinaryBodies ?? false}
            disabled={!(settings.data?.recordBodies || settings.data?.recordResponses || settings.data?.recordWebhookTraffic) || save.isPending || pending !== undefined} onChange={e => {
                setPending({includeBinaryBodies: e.target.checked});
                save.mutate({includeBinaryBodies: e.target.checked});
            }} />Include binary request and response bodies</label>
        <label><input type="checkbox" checked={pending?.recordUrl ?? settings.data?.recordUrl ?? false}
            disabled={!settings.data || save.isPending || pending !== undefined} onChange={e => {
                setPending({recordUrl: e.target.checked});
                save.mutate({recordUrl: e.target.checked});
            }} />Record request URL including query string</label>
        <label><input type="checkbox" checked={pending?.recordOrigin ?? settings.data?.recordOrigin ?? false}
            disabled={!settings.data || save.isPending || pending !== undefined} onChange={e => {
                setPending({recordOrigin: e.target.checked});
                save.mutate({recordOrigin: e.target.checked});
            }} />Record scheme, host and port</label>
        <label><input type="checkbox" checked={pending?.recordClientIp ?? settings.data?.recordClientIp ?? false}
            disabled={!settings.data || save.isPending || pending !== undefined} onChange={e => {
                const update = {recordClientIp: e.target.checked};
                setPending(update);
                save.mutate(update);
            }} />Record client IP addresses</label>
        <small>Stores the direct connection address for new HTTP requests. Behind a proxy this is the proxy’s IP address.</small>
        <details>
            <summary>Choose request fields to record</summary>
            <fieldset disabled={!settings.data || save.isPending}>
                <label>Header names (one per line)<textarea value={headers ?? settings.data?.headerNames?.join("\n") ?? ""} onChange={e => setHeaders(e.target.value)} /></label>
                <label>Query parameter names (one per line)<textarea value={query ?? settings.data?.queryNames?.join("\n") ?? ""} onChange={e => setQuery(e.target.value)} /></label>
                <label>Cookie names (one per line)<textarea value={cookies ?? settings.data?.cookieNames?.join("\n") ?? ""} onChange={e => setCookies(e.target.value)} /></label>
                <button type="button" disabled={headers === undefined && query === undefined && cookies === undefined} onClick={() => save.mutate({
                    cookieNames: cookies?.split("\n").map(name => name.trim()).filter(Boolean),
                    headerNames: headers?.split("\n").map(name => name.trim()).filter(Boolean),
                    queryNames: query?.split("\n").filter(Boolean),
                })}>Save recorded fields</button>
            </fieldset>
        </details>
        {(settings.isError || save.isError) && <span role="alert">Could not access journal recording settings.</span>}
    </div>;
}

type ExpressionDiagnostics = {
    outputs: {stubId: number; text: string; truncated?: boolean}[];
    omitted?: number;
};

function CopyBody({body}: {body: string}) {
    const [label, setLabel] = useState("Copy body");
    return <button type="button" onClick={async () => {
        try { await navigator.clipboard.writeText(body); setLabel("Copied"); }
        catch { setLabel("Select body to copy"); }
    }}>{label}</button>;
}

export function RecordedRequestData({project, id, hasFields, expanded}: {expanded?: boolean; project: string; id: string; hasFields?: boolean}) {
    const [open, setOpen] = useState(!!expanded);
    const query = useQuery<{request_body?: string; request_body_base64?: string; request_fields?: {clientIp?: string; expressionDiagnostics?: ExpressionDiagnostics; url?: string; scheme?: string; host?: string; port?: number; headers?: Record<string,string[]>; queryParameters?: Record<string,string[]>; cookies?: Record<string,string[]>}}>({
        queryKey: ["restRequestLogs", project, "entry", id],
        enabled: open,
        queryFn: async () => (await apiClient({url: BASE_URL + `/projects/${project}/stub-requests/${id}`})).data,
    });
    const {clientIp, expressionDiagnostics, ...fields} = query.data?.request_fields ?? {};
    return <details open={open} onToggle={event => setOpen(event.currentTarget.open)}>
        <summary>{hasFields ? "Recorded request data" : "Request body"}</summary>
        {open && (query.isPending ? "Loading request…" : query.isError ? <span role="alert">Could not load request data.</span> :
            <div style={{overflowWrap: "anywhere"}}>
                {clientIp && <div>Client IP <code>{clientIp}</code></div>}
                {expressionDiagnostics && <section aria-label="Request expression output">
                    <strong>Request expression output</strong>
                    <ol>{expressionDiagnostics.outputs.map(item => <li key={item.stubId}>
                        <span>Stub {item.stubId}</span>
                        <pre style={{whiteSpace: "pre-wrap"}}>{item.text || "(empty output)"}</pre>
                        {item.truncated && <span>Output truncated.</span>}
                    </li>)}</ol>
                    {!!expressionDiagnostics.omitted && <p>Additional outputs omitted: {expressionDiagnostics.omitted}</p>}
                </section>}
                {Object.keys(fields).length > 0 && <pre style={{whiteSpace: "pre-wrap"}}>{JSON.stringify(fields, null, 2)}</pre>}
                {query.data.request_body_base64 !== undefined && <div>Binary body (Base64)<pre style={{whiteSpace: "pre-wrap"}}>{query.data.request_body_base64}</pre></div>}
                {query.data.request_body !== undefined && <><CopyBody body={query.data.request_body} /><pre style={{whiteSpace: "pre-wrap"}}>{query.data.request_body}</pre></>}
            </div>)}
    </details>;
}

type WebhookMessage = {url?: string; headers?: Record<string, string[]>; headersOmitted?: boolean; body?: string; bodyEncoding?: string; bodyOmitted?: string};

function Message({title, message}: {title: string; message: WebhookMessage}) {
    return <section aria-label={title}>
        <strong>{title}</strong>
        {message.url && <div>{message.url}</div>}
        {message.headers && <dl>{Object.entries(message.headers).map(([name, values]) =>
            <div key={name}><dt>{name}</dt><dd>{values.join(", ")}</dd></div>)}</dl>}
        {message.headersOmitted && <div>Some header values were omitted.</div>}
        {message.bodyOmitted ? <div>Body omitted ({message.bodyOmitted})</div> :
            <><div>{message.bodyEncoding === "base64" ? "Body (Base64)" : "Body"}</div>
            <pre style={{whiteSpace: "pre-wrap"}}>{message.body || "(empty)"}</pre></>}
    </section>;
}

export function RecordedWebhookMessages({project, id, index}: {project: string; id: string; index: number}) {
    const [open, setOpen] = useState(false);
    const query = useQuery<{webhook_messages?: Record<string, {request: WebhookMessage; response?: WebhookMessage}>}>({
        queryKey: ["restRequestLogs", project, "webhookMessages", id], enabled: open, gcTime: 0,
        queryFn: async () => (await apiClient({url: BASE_URL + `/projects/${project}/stub-requests/${id}`})).data,
    });
    const exchange = query.data?.webhook_messages?.[index];
    return <details onToggle={e => setOpen(e.currentTarget.open)} style={{overflowWrap: "anywhere"}}>
        <summary>Recorded webhook messages</summary>
        {open && (query.isPending ? "Loading messages…" : query.isError || !exchange ?
            <span role="alert">Could not load webhook messages.</span> :
            <><Message title="Outgoing request" message={exchange.request} />
            {exchange.response && <Message title="Received response" message={exchange.response} />}</>)}
    </details>;
}

type ResponseProps = {project: string; uuid: string};
type RecordedReply = {
    status: number;
    headers?: Record<string, string | string[]>;
    body?: string;
    base64Body?: string;
};

function ResponseContent({project, uuid}: ResponseProps) {
    const query = useQuery<{responseDefinition: RecordedReply}>({
        queryKey: ["restRequestLogs", project, "response", uuid],
        gcTime: 0,
        retry: false,
        queryFn: async ({signal}) => (await apiClient({url: BASE_URL + `/projects/${project}/requests/${uuid}`, signal})).data,
    });
    if (query.isPending) return <span>Loading response…</span>;
    if (query.isError) return <span role="alert">Could not load the recorded response.</span>;
    const reply = query.data.responseDefinition;
    const body = reply.base64Body ?? reply.body;
    return <section aria-label="HTTP response" style={{overflowWrap: "anywhere"}}>
        <strong>HTTP {reply.status}</strong>
        {reply.headers && <dl>{Object.entries(reply.headers).map(([name, values]) =>
            <div key={name}><dt>{name}</dt><dd>{[values].flat().join(", ")}</dd></div>)}</dl>}
        <div>{reply.base64Body !== undefined ? "Response body (Base64)" : "Response body"}</div>
        {body !== undefined && <CopyBody body={body} />}
        <pre style={{whiteSpace: "pre-wrap"}}>{body === undefined ? "Body not recorded" : body || "(empty)"}</pre>
    </section>;
}

export function RecordedResponse(props: ResponseProps & {expanded?: boolean}) {
    const [open, setOpen] = useState(!!props.expanded);
    return <details open={open} onToggle={event => setOpen(event.currentTarget.open)}>
        <summary>Recorded response</summary>
        {open && <ResponseContent {...props} />}
    </details>;
}
