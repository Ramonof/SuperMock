import { Button, Checkbox, Input, Stack, Text } from "@chakra-ui/react";

type Config = {
    proxyBaseUrl: string;
    proxyUrlPrefixToRemove?: string;
    additionalProxyRequestHeaders?: Record<string, string>;
    removeProxyRequestHeaders?: string[];
    templated?: boolean;
    rewriteOriginHostname?: boolean;
};

export function readProxyDraft(raw?: string) {
    const config: Config = raw ? JSON.parse(raw) : {proxyBaseUrl: ""};
    return {
        base: config.proxyBaseUrl,
        prefix: config.proxyUrlPrefixToRemove ?? "",
        headers: Object.entries(config.additionalProxyRequestHeaders ?? {}).map(([name, value]) => ({name, value})),
        remove: config.removeProxyRequestHeaders?.join(", ") ?? "",
        templated: !!config.templated,
        rewrite: !!config.rewriteOriginHostname,
    };
}

type Draft = ReturnType<typeof readProxyDraft>;

export function serializeProxy(draft: Draft) {
    const config: Config = {proxyBaseUrl: draft.base.trim()};
    if (!config.proxyBaseUrl) throw new Error("Enter a proxy base URL.");
    if (draft.prefix.trim()) config.proxyUrlPrefixToRemove = draft.prefix.trim();
    const remove = draft.remove.split(",").map(name => name.trim()).filter(Boolean);
    if (remove.length) config.removeProxyRequestHeaders = remove;
    if (draft.headers.length) {
        const names = draft.headers.map(h => h.name.trim().toLowerCase());
        if (names.includes("") || new Set(names).size !== names.length) {
            throw new Error("Give each proxy request header a unique name.");
        }
        config.additionalProxyRequestHeaders = Object.fromEntries(draft.headers.map(h => [h.name.trim(), h.value]));
    }
    if (draft.templated) config.templated = true;
    if (draft.rewrite) config.rewriteOriginHostname = true;
    return JSON.stringify(config);
}

export default function ProxyResponseFields({draft, onChange}: {draft: Draft; onChange: (next: Draft) => void}) {
    const update = (patch: Partial<Draft>) => onChange({...draft, ...patch});
    return <Stack as="fieldset" gap={3} minW={0}>
        <Text fontSize="sm">Forward matching requests to a service allowed for this project. The service supplies the status and body.</Text>
        <label>Proxy base URL
            <Input required placeholder="https://stock.example.org/v2" value={draft.base} onChange={e => update({base: e.target.value})} />
        </label>
        <label>Path prefix to remove
            <Input placeholder="/shop" value={draft.prefix} onChange={e => update({prefix: e.target.value})} />
        </label>
        <label>Request headers to remove
            <Input placeholder="X-Internal, X-Client-Id" value={draft.remove} onChange={e => update({remove: e.target.value})} />
        </label>
        <Text fontSize="sm">Added headers replace existing values and appear in exports. Keep secrets out of the stub.</Text>
        {draft.headers.map((header, i) => <Stack key={i} direction={{base: "column", md: "row"}}>
            <Input required aria-label={"Header name " + (i + 1)} placeholder="X-Channel" value={header.name}
                onChange={e => update({headers: draft.headers.map((h, j) => j === i ? {...h, name: e.target.value} : h)})} />
            <Input aria-label={"Header value " + (i + 1)} placeholder="demo" value={header.value}
                onChange={e => update({headers: draft.headers.map((h, j) => j === i ? {...h, value: e.target.value} : h)})} />
            <Button type="button" flexShrink={0} aria-label={"Remove header " + (i + 1)}
                onClick={() => update({headers: draft.headers.filter((_, j) => i !== j)})}>Remove</Button>
        </Stack>)}
        <Button alignSelf="start" size="sm" type="button" onClick={() => update({headers: [...draft.headers, {name: "", value: ""}]})}>
            Add request header
        </Button>
        <Checkbox isChecked={draft.templated} onChange={e => update({templated: e.target.checked})}>
            Use templates in the URL and headers
        </Checkbox>
        <Checkbox isChecked={draft.rewrite} onChange={e => update({rewrite: e.target.checked})}>
            Rewrite upstream links to this mock
        </Checkbox>
    </Stack>;
}
