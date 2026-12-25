import { CodeField } from "./CodeField";
import { Button, Checkbox, HStack, Input, Select, Stack, Text } from "@chakra-ui/react";
import { useEffect, useRef } from "react";

type Entry = { path: string; data: string; text: string | null };
type Draft = {
    name: string;
    entries: Entry[];
    selected: number;
    literal: boolean;
    busy?: boolean;
    unreadable?: boolean;
    error?: string;
};

const limit = 20 * 1024 * 1024;
const blank = (): Entry => ({path: "", text: "", data: ""});

function entry(path: string, data: string): Entry {
    const binary = atob(data);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < bytes.length; i++) bytes[i] = binary.charCodeAt(i);
    let text = null;
    if (!bytes.includes(0)) {
        try {
            text = new TextDecoder("utf-8", {fatal: true, ignoreBOM: true}).decode(bytes);
        } catch {
            // Non-UTF8 responses are kept byte for byte.
        }
    }
    return {path, data, text};
}

function encode(text: string) {
    const bytes = new TextEncoder().encode(text);
    let binary = "";
    for (let i = 0; i < bytes.length; i += 8192) {
        binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
    }
    return btoa(binary);
}

export function readFileDraft(raw?: string): Draft {
    const empty = {name: "", entries: [blank()], selected: 0, literal: false};
    if (raw === undefined) return empty;
    try {
        const file = JSON.parse(raw);
        const entries = Object.entries<string>(file.files).map(([path, data]) => entry(path, data));
        if (entries.length && typeof file.bodyFileName === "string") {
            return {name: file.bodyFileName, entries, selected: 0, literal: file.disableBodyFileTemplating === true};
        }
    } catch {
        // Block saving a blank replacement for an unreadable file set.
    }
    return {...empty, unreadable: true, error: "Cannot read the saved response files. Reload the rule before saving."};
}

function relative(path: string) {
    return path.split("/").every(part => part && part !== "." && part !== ".." && !/[\\:\0]/.test(part));
}

export function fileProblem(draft: Draft) {
    if (draft.error) return draft.error;
    if (draft.busy) return "Reading file…";
    if (!relative(draft.name.replace(/\{\{\{?[^{}]+\}\}\}?/g, "*")) ||
        draft.entries.some(({path}) => !relative(path) || path.includes("{{"))) {
        return "Enter relative paths without empty segments, backslashes or parent directories.";
    }
    if (new Set(draft.entries.map(e => e.path)).size !== draft.entries.length) return "File paths must be unique.";
    if (!draft.literal && draft.entries.some(e => e.text === null || e.text.includes("\0"))) {
        return "Binary responses require sending file contents unchanged.";
    }
    const encoder = new TextEncoder();
    const total = draft.entries.reduce((size, {path, data}) => {
        const padding = data.endsWith("==") ? 2 : data.endsWith("=") ? 1 : 0;
        return size + data.length * 0.75 - padding + encoder.encode(path).length;
    }, 0);
    if (total > limit) {
        return "Response files exceed 20 MiB.";
    }
    return "";
}

export function serializeFiles(draft: Draft) {
    const problem = fileProblem(draft);
    if (problem) throw new Error(problem);
    return JSON.stringify({
        bodyFileName: draft.name,
        files: Object.fromEntries(draft.entries.map(e => [e.path, e.data])),
        disableBodyFileTemplating: draft.literal || undefined,
    });
}

export default function FileResponseFields({draft, onChange}: {draft: Draft; onChange: (next: Draft) => void}) {
    const {selected, entries, busy} = draft;
    const current = entries[selected];
    const problem = fileProblem(draft);
    const reader = useRef<FileReader | null>(null);
    useEffect(() => () => { reader.current?.abort(); }, []);
    const update = (patch: Partial<Draft>) => onChange({...draft, ...patch});
    const replace = (value: Entry) => update({
        entries: entries.map((e,i) => i === selected ? value : e), busy: false, error: undefined
    });
    const load = (file: File) => {
        if (file.size > limit) {
            update({error: "Choose a file smaller than 20 MiB."});
            return;
        }
        const r = new FileReader();
        reader.current = r;
        update({busy: true});
        r.onerror = () => update({busy: false, error: "Cannot read the selected file."});
        r.onload = () => replace(entry(current.path || file.name, String(r.result).split(",")[1]));
        r.readAsDataURL(file);
    };

    if (draft.unreadable) return <Text role="alert">{draft.error}</Text>;
    return <Stack spacing={2} as="fieldset" disabled={busy}>
        <Text as="legend">Response files</Text>
        <Text fontSize="sm">Use a relative path such as {"pages/{{request.query.lang}}.txt"}. Requests can only select files listed here.</Text>
        <Text fontSize="sm">File path template</Text>
        <Input aria-label="File path template" placeholder="pages/{{request.query.lang}}.txt" value={draft.name}
            onChange={e => update({name: e.target.value})} />
        <HStack wrap="wrap">
            <Select aria-label="Selected file" flex="1" minW="10rem" value={selected}
                onChange={e => update({selected: Number(e.target.value)})}>
                {entries.map(({path}, i) => <option key={i} value={i}>{path || "New file"}</option>)}
            </Select>
            <Button size="sm" type="button" isDisabled={entries.length >= 4096}
                onClick={() => update({entries: [...entries, blank()], selected: entries.length})}>Add file</Button>
            <Button type="button" size="sm" variant="outline" isDisabled={entries.length === 1}
                onClick={() => update({entries: entries.filter((_,i) => i !== selected), selected: Math.max(0,selected-1)})}>Remove file</Button>
        </HStack>
        <Text fontSize="sm">Relative file path</Text>
        <Input aria-label="Relative file path" placeholder="pages/en.txt" value={current.path}
            onChange={e => replace({...current, path: e.target.value})} />
        <Text fontSize="sm">Load a file to replace the selected contents. Anyone who can read this rule can access all its files.</Text>
        <input aria-label="Load file" type="file" onChange={e => {
            const file = e.target.files?.[0];
            e.target.value = "";
            if (file) load(file);
        }} />
        {current.text === null ? <Text>Binary file. Load another file to replace it.</Text> :
            <CodeField label="File contents" large templates placeholder="File contents" value={current.text}
                onChange={text => replace({...current, text, data: encode(text)})} />}
        <Checkbox isChecked={draft.literal} onChange={e => update({literal: e.target.checked})}>Send file contents unchanged</Checkbox>
        {problem && <Text role={busy ? "status" : "alert"} fontSize="sm">{problem}</Text>}
    </Stack>;
}
