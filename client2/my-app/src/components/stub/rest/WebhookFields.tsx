import { Help } from './WorkspaceHelp'
import { CodeField } from "./CodeField";
import { Button } from "@chakra-ui/react";
import { DistributionParameters, newDistribution, type DelayDistribution } from "./ResponseDelayFields";

type Webhook = {
    method: string;
    url: string;
    headers?: Record<string, string>;
    body?: string;
    delay?: DelayDistribution;
};

function isObject(value: unknown): value is Record<string, unknown> {
    return value !== null && typeof value === "object" && !Array.isArray(value);
}

function isDelay(value: unknown): value is DelayDistribution {
    if (!isObject(value)) return false;
    switch (value.type) {
        case "none": return true;
        case "fixed": return typeof value.milliseconds === "number";
        case "uniform": return typeof value.lower === "number" && typeof value.upper === "number";
        case "lognormal": return typeof value.median === "number" && typeof value.sigma === "number" &&
            (value.maxValue === undefined || typeof value.maxValue === "number");
        default: return false;
    }
}

function isWebhook(value: unknown): value is Webhook {
    return isObject(value) && typeof value.url === "string" && typeof value.method === "string" &&
        (value.body === undefined || typeof value.body === "string") &&
        (value.headers === undefined || (isObject(value.headers) && Object.values(value.headers).every(v => typeof v === "string"))) &&
        (value.delay === undefined || isDelay(value.delay));
}

export default function WebhookFields({conditions, onChange}: {
    conditions: string;
    onChange: (value: string) => void;
}) {
    let value: unknown;
    try { value = JSON.parse(conditions); } catch { return null; }
    if (!isObject(value)) return null;
    const parsed = value;
    const rawHooks = parsed.webhooks ?? [];
    if (!Array.isArray(rawHooks) || !rawHooks.every(isWebhook)) {
        return <p role="alert">Check the webhooks array in Request conditions.</p>;
    }
    const hooks: Webhook[] = rawHooks;
    function save(webhooks: Webhook[]) {
        onChange(JSON.stringify({...parsed, webhooks: webhooks.length ? webhooks : undefined}, null, 2));
    }
    function update(index: number, patch: Partial<Webhook>) {
        save(hooks.map((hook, i) => i === index ? {...hook, ...patch} : hook));
    }
    return <fieldset>
        <legend>Webhooks <Help topic="webhooks" /></legend>
        {hooks.map((hook, index) => {
            const headers = Object.entries(hook.headers ?? {});
            const setHeaders = (entries: [string, string][]) => update(index, {headers: Object.fromEntries(entries)});
            return <fieldset key={index}>
                <legend>Webhook {index + 1}</legend>
                <label>Webhook method <input required value={hook.method} onChange={e => update(index, {method: e.target.value})}/></label>
                <label>Webhook URL <input required value={hook.url} placeholder="https://callbacks.example.test/events" onChange={e => update(index, {url: e.target.value})}/></label>
                {headers.map(([key, value], n) => <div key={n}>
                    <label>Header name <input required value={key} onChange={e => {
                        const name = e.target.value;
                        if (headers.some(([old], j) => j !== n && old.toLowerCase() === name.toLowerCase())) return;
                        setHeaders(headers.map((entry, j) => j === n ? [name, value] : entry));
                    }}/></label>
                    <label>Header value <input value={value} onChange={e => setHeaders(headers.map((entry, j) => j === n ? [key, e.target.value] : entry))}/></label>
                    <Button type="button" onClick={() => setHeaders(headers.filter((_, j) => j !== n))}>Remove header {key}</Button>
                </div>)}
                <Button type="button" disabled={headers.length >= 64} onClick={() => {
                    let name = "X-Header";
                    for (let i = 2; headers.some(([old]) => old.toLowerCase() === name.toLowerCase()); i++) name = "X-Header-" + i;
                    setHeaders([...headers, [name, ""]]);
                }}>Add webhook header</Button>
                <CodeField label="Webhook body" templates value={hook.body ?? ""} placeholder="{{originalRequest.body}}" onChange={body => update(index, {body})} />
                <label>Webhook delay <select value={hook.delay?.type ?? "none"} onChange={e =>
                    update(index, {delay: e.target.value === "none" ? undefined : newDistribution(e.target.value)})}>
                    <option value="none">No delay</option><option value="fixed">Fixed</option>
                    <option value="uniform">Uniform</option><option value="lognormal">Log-normal</option>
                </select></label>
                {hook.delay && <DistributionParameters d={hook.delay} setDistribution={delay => update(index, {delay})}/>}
                <Button type="button" onClick={() => save(hooks.filter((_, i) => i !== index))}>Remove webhook {index + 1}</Button>
            </fieldset>;
        })}
        <Button type="button" disabled={hooks.length >= 16} onClick={() => save([...hooks, {method: "POST", url: ""}])}>Add webhook</Button>
    </fieldset>;
}
