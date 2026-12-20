import { jsonLanguage } from "@codemirror/lang-json";

type Node = ReturnType<typeof jsonLanguage.parser.parse>["topNode"];
export type Imposter = {label: string; data?: string; allowCORS?: boolean};

const history = new Set(["requests", "numberofrequests", "_links"]);
const stubHistory = new Set(["matches", "_links"]);

// Retain JSON source slices. Parsing and re-serializing response bodies in
// JavaScript would round large integers and silently collapse duplicate keys.
export function readImposters(source: string): Imposter[] {
    const raw = (node: Node) => source.slice(node.from, node.to);
    const fields = (node: Node) => {
        if (node.name !== "Object") throw new Error("Expected a Mountebank object.");
        const entries = new Map<string, Node>();
        const names = new Set<string>();
        for (const prop of node.getChildren("Property")) {
            const key = JSON.parse(raw(prop.firstChild!)) as string;
            // Go's struct decoder also accepts case variants of JSON keys.
            if (names.has(key.toLowerCase())) throw new Error("Duplicate field in the Mountebank file.");
            names.add(key.toLowerCase());
            entries.set(key, prop.lastChild!);
        }
        return entries;
    };
    const clean = (entries: Map<string, Node>, skip: Set<string>, stubs?: string) => {
        const keep: string[] = [];
        for (const [key, value] of entries) {
            if (skip.has(key.toLowerCase())) continue;
            const text = key === "stubs" && stubs !== undefined ? stubs : raw(value);
            keep.push(JSON.stringify(key) + ":" + text);
        }
        return "{" + keep.join(",") + "}";
    };
    const array = (node: Node, size: number) => {
        const children = node.getChildren("Object");
        if (node.name !== "Array" || children.length !== size) throw new Error("Expected an array of Mountebank objects.");
        return children;
    };
    const doc = JSON.parse(source);
    const tree = jsonLanguage.parser.parse(source);
    const root = tree.topNode.firstChild!;
    const envelope = fields(root);
    const many = envelope.get("imposters");
    if (many && (envelope.has("stubs") || envelope.has("protocol"))) throw new Error("Ambiguous Mountebank file.");
    const items = many ? array(many, doc.imposters?.length) : [root];
    const result = items.map((node, index): Imposter => {
        const item = many ? doc.imposters[index] : doc;
        const name = typeof item.name === "string" ? item.name : "";
        const port = Number.isInteger(item.port) ? " · " + item.port : "";
        const protocol = typeof item.protocol === "string" ? item.protocol : "unknown";
        const label = `${index + 1}. ${name || "Imposter"} · ${protocol}${port}`;
        if (!["http", "https"].includes(protocol) || !Array.isArray(item.stubs)) return {label};
        const entries = fields(node);
        const stubs = array(entries.get("stubs")!, item.stubs.length)
            .map(stub => clean(fields(stub), stubHistory));
        return {label: label + ` · ${stubs.length} stubs`, data: clean(entries, history, "[" + stubs.join(",") + "]"),
            allowCORS: item.allowCORS === true};
    });
    if (!result.some(item => item.data)) throw new Error("Select a file containing HTTP or HTTPS imposters with a stubs array.");
    return result;
}
