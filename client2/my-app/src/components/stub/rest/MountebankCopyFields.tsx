import { Button, Checkbox, HStack, Input, Select, Stack, Text, Textarea } from "@chakra-ui/react";

import { useId } from "react";
import { useCSVSourceCatalog } from "./csvSourceCatalog";

type Rule = {
    lookup: boolean;
    csvSource: string;
    keyColumn: string;
    keyIndex: string;
    source: string;
    field: string;
    into: string;
    method: string;
    selector: string;
    ignoreCase: boolean;
    multiline: boolean;
    namespaces: string;
};
type Draft = { type: string; body: string; statusCode: string; rules: Rule[] };
type StoredRule = {
    lookup?: { source: string; keyColumn: string; index?: number };
    from: string | Record<string, string>;
    into: string;
    using: {
        method: string;
        selector: string;
        options?: { ignoreCase?: boolean; multiline?: boolean };
        ns?: Record<string, string>;
    };
};

function initialRule(): Rule {
    return { lookup: false, csvSource: "", keyColumn: "", keyIndex: "0", source: "body", field: "", into: "ID", method: "jsonpath", selector: "$.id",
        ignoreCase: false, multiline: false, namespaces: "" };
}

export function readCopyDraft(value?: string): Draft {
    if (!value) return { type: "text", body: "", statusCode: "", rules: [initialRule()] };
    const { type, body, statusCode = "", copy } = JSON.parse(value);
    const rules = copy.map(({ from, into, using, lookup }: StoredRule) => {
        const [source, field] = typeof from === "string" ? [from, ""] : Object.entries(from)[0];
        return {
            source, field, into, method: using.method, selector: using.selector,
            lookup: !!lookup, csvSource: lookup?.source ?? "", keyColumn: lookup?.keyColumn ?? "",
            keyIndex: String(lookup?.index ?? 0),
            ignoreCase: !!using.options?.ignoreCase, multiline: !!using.options?.multiline,
            namespaces: using.ns ? JSON.stringify(using.ns) : "",
        };
    });
    return { type, body, statusCode, rules };
}

function named(source: string) {
    return ["headers", "query", "form"].includes(source);
}

function parseNamespaces(raw: string, number: number) {
    const error = new Error(`Rule ${number} requires a JSON object mapping namespace prefixes to URIs.`);
    let ns;
    try { ns = JSON.parse(raw); } catch { throw error; }
    if (!ns || typeof ns !== "object" || Array.isArray(ns) ||
        Object.entries(ns).some(([k, v]) => !k.trim() || typeof v !== "string" || !v.trim())) throw error;
    return ns;
}

export function serializeCopy({ type, body, statusCode, rules }: Draft) {
    const copy = rules.map(({ source, field, into, method, selector, ignoreCase, multiline, namespaces, lookup, csvSource, keyColumn, keyIndex }, i) => {
        if (!into || !selector || (named(source) && !field)) throw new Error(`Complete copy rule ${i + 1}.`);
        const using: StoredRule["using"] = { method, selector };
        if (method === "regex" && (ignoreCase || multiline)) {
            using.options = { ignoreCase: ignoreCase || undefined, multiline: multiline || undefined };
        }
        if (method === "xpath" && namespaces.trim()) using.ns = parseNamespaces(namespaces, i + 1);
        const stored: StoredRule = { from: named(source) ? { [source]: field } : source, into, using };
        if (lookup) {
            if (!/^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/.test(csvSource)) throw new Error(`Enter a project CSV source name for rule ${i + 1}.`);
            if (!keyColumn.trim() || [...keyColumn].length > 128) throw new Error(`Enter a key column for rule ${i + 1}.`);
            const index = Number(keyIndex);
            if (!/^[0-9]+$/.test(keyIndex) || index > 65535) throw new Error(`Key index for rule ${i + 1} must be an integer from 0 to 65535.`);
            stored.lookup = { source: csvSource, keyColumn, index: index || undefined };
        }
        return stored;
    });
    if (statusCode && !rules.some(rule => statusCode.includes(rule.into))) {
        throw new Error("The status code must contain a copy token.");
    }
    return JSON.stringify({ type, body, statusCode: statusCode || undefined, copy });
}

export default function MountebankCopyFields({ draft, project, onChange }: { draft: Draft; project: string; onChange: (next: Draft) => void }) {
    const { rules } = draft;
    const hasLookup = rules.some(rule => rule.lookup);
    const sourcesId = useId();
    const { local } = useCSVSourceCatalog(project, hasLookup);
    const update = (fields: Partial<Draft>) => onChange({ ...draft, ...fields });
    function move(i: number, j: number) {
        const next = [...rules];
        [next[i], next[j]] = [next[j], next[i]];
        update({ rules: next });
    }
    return <Stack spacing={3}>
        <label>Body format
            <Select value={draft.type} onChange={e => update({ type: e.target.value })}>
                <option value="text">Text</option>
                <option value="json">JSON</option>
                <option value="base64">Base64</option>
            </Select>
        </label>
        <label>Copy response body
            <Textarea value={draft.body} onChange={e => update({ body: e.target.value })} placeholder="Item ID" />
        </label>
        <label>Status code token (optional)
            <Input value={draft.statusCode} onChange={e => update({ statusCode: e.target.value })} placeholder="Leave blank for a fixed status" />
        </label>
        <Text fontSize="sm">Rules run in order. Use a token such as ID in the body or header values, or ID[1] for the first regex group.</Text>
        {hasLookup && <datalist id={sourcesId}>
            {local.data?.map(s => <option key={s.name} value={s.name}>{s.name}</option>)}
        </datalist>}
        {rules.map((rule, i) => {
            const n = i + 1;
            const edit = (patch: Partial<Rule>) => update({ rules: rules.map((r, j) => i === j ? { ...r, ...patch } : r) });
            return <Stack key={i} borderWidth="1px" borderRadius="md" p={3}>
                <HStack wrap="wrap">
                    <Text fontWeight="bold" flex={1}>Rule {n}</Text>
                    <Button size="sm" type="button" aria-label={`Move rule ${n} up`} isDisabled={!i} onClick={() => move(i, i - 1)}>Up</Button>
                    <Button size="sm" type="button" aria-label={`Move rule ${n} down`} isDisabled={n === rules.length} onClick={() => move(i, i + 1)}>Down</Button>
                    <Button size="sm" type="button" aria-label={`Remove rule ${n}`} isDisabled={rules.length === 1}
                        onClick={() => update({ rules: rules.filter((_, j) => i !== j) })}>Remove</Button>
                </HStack>
                <label>Behavior
                    <Select aria-label={`Behavior ${n}`} value={rule.lookup ? "lookup" : "copy"} onChange={e => edit({lookup: e.target.value === "lookup"})}>
                        <option value="copy">Copy value</option>
                        <option value="lookup">Look up CSV row</option>
                    </Select>
                </label>
                {rule.lookup && <>
                    <label>Project CSV source
                        <Input aria-label={`CSV source ${n}`} list={sourcesId} value={rule.csvSource} placeholder="stock.csv" onChange={e => edit({csvSource: e.target.value})}/>
                    </label>
                    {local.isError && <Text role="alert">Could not load CSV sources. Enter the source name manually.</Text>}
                    {rule.csvSource && local.data && !local.data.some(s => s.name === rule.csvSource) &&
                        <Text fontSize="sm">This CSV source is missing. Upload it to this project before using the rule.</Text>}
                    <HStack align="start">
                        <label>Key column
                            <Input aria-label={`Key column ${n}`} placeholder="ID" value={rule.keyColumn} onChange={e => edit({keyColumn: e.target.value})}/>
                        </label>
                        <label>Key index
                            <Input aria-label={`Key index ${n}`} inputMode="numeric" value={rule.keyIndex} onChange={e => edit({keyIndex: e.target.value})}/>
                        </label>
                    </HStack>
                    <Text fontSize="sm">Use the exact CSV column name. Index 0 selects the first result or the full regex match. Use {rule.into || "ROW"}[Name] to insert the Name column.</Text>
                </>}
                <label>Token<Input aria-label={`Token ${n}`} value={rule.into} onChange={e => edit({ into: e.target.value })} /></label>
                <label>Source
                    <Select aria-label={`Source ${n}`} value={rule.source} onChange={e => edit({ source: e.target.value })}>
                        {["body", "method", "path", "headers", "query", "form", "ip", "requestFrom"].map(s => <option key={s} value={s}>{s}</option>)}
                    </Select>
                </label>
                {named(rule.source) && <label>Field name
                    <Input aria-label={`Field name ${n}`} value={rule.field} onChange={e => edit({ field: e.target.value })} />
                </label>}
                <label>Selector method
                    <Select aria-label={`Selector method ${n}`} value={rule.method} onChange={e => edit({ method: e.target.value })}>
                        <option value="jsonpath">JSONPath</option>
                        <option value="xpath">XPath</option>
                        <option value="regex">Regular expression</option>
                    </Select>
                </label>
                <label>Selector<Input aria-label={`Selector ${n}`} value={rule.selector} onChange={e => edit({ selector: e.target.value })} /></label>
                {rule.method === "regex" && <HStack>
                    <Checkbox isChecked={rule.ignoreCase} onChange={e => edit({ ignoreCase: e.target.checked })}>Ignore case</Checkbox>
                    <Checkbox isChecked={rule.multiline} onChange={e => edit({ multiline: e.target.checked })}>Multiline</Checkbox>
                </HStack>}
                {rule.method === "xpath" && <label>Namespaces (JSON)
                    <Textarea aria-label={`Namespaces ${n}`} value={rule.namespaces} onChange={e => edit({ namespaces: e.target.value })} placeholder='{"b":"urn:books"}' />
                </label>}
            </Stack>;
        })}
        <Button type="button" isDisabled={rules.length >= 32} onClick={() => update({ rules: [...rules, initialRule()] })}>Add copy rule</Button>
    </Stack>;
}
