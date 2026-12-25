import { useEffect, useId, useRef, useState } from "react";
import { operationSelection, type OperationTarget } from "./operationSelection";
import { Box, Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import type { EditorView } from "@uiw/react-codemirror";
import ContractDocument from "./ContractDocument";
import { Help } from "./WorkspaceHelp";
import OpenAPIGitPanel from "./OpenAPIGitPanel";

type ValidationMode = "none" | "hard" | "soft" | "hard-spec";

type SavedContract = { enabled: boolean; validateResponses: boolean; generateStubs: boolean; generateDocument: boolean; generateDefaults: boolean; publicDocumentation: boolean; portalSecurity?: "NONE" | "OIDC"; mode: "off" | ValidationMode; document: string; revision: string };
type Draft = { revision: string; mode: ValidationMode; validateResponses: boolean; generateStubs: boolean; generateDocument: boolean; generateDefaults: boolean; publicDocumentation: boolean; portalSecurity?: "NONE" | "OIDC"; document: string | File };

export type ContractTab = "Document" | "Settings";
type ContractProps = { project: string; target?: OperationTarget; tab?: ContractTab; onTab?: (next: ContractTab) => void };

export default function OpenAPIContractPanel({ project, target, tab, onTab }: ContractProps) {
    const editor = useRef<HTMLTextAreaElement>(null);
    const [code, setCode] = useState<EditorView>();
    const handled = useRef<OperationTarget | undefined>(undefined);
    const [navigationError, setNavigationError] = useState("");
    const documentId = useId();
    const [draft, setDraft] = useState<Draft>();
    const [editingText, setEditingText] = useState(!!tab);
    const [inputKey, setInputKey] = useState(0);
    const [loadingFile, setLoadingFile] = useState(false);
    const queryClient = useQueryClient();
    const queryKey = ["openapiContract", project, "editor"];
    const url = BASE_URL + `/projects/${project}/openapi-contract`;
    const contract = useQuery<SavedContract>({
        queryKey, queryFn: async () => (await apiClient({ url, params: { view: "editor" } })).data,
    });
    const saved = contract.data;
    const current: Draft | undefined = draft ?? (saved && {
        revision: saved.revision, mode: saved.mode === "off" ? "hard" : saved.mode,
        validateResponses: saved.validateResponses, generateStubs: saved.generateStubs, generateDocument: saved.generateDocument, generateDefaults: saved.generateDefaults, publicDocumentation: saved.publicDocumentation, portalSecurity: saved.portalSecurity, document: saved.document,
    });
    useEffect(() => {
        if (!target || target.project !== project || handled.current === target || contract.isFetching ||
            contract.isError || !saved || !current) return;
        function warn(message: string) {
            handled.current = target;
            setNavigationError(message);
        }
        if (current.document !== saved.document || current.revision !== saved.revision) {
            warn("Your draft is unchanged. Save or discard it before jumping to a saved operation.");
            return;
        }
        if (saved.revision !== target.revision) {
            warn("The saved contract changed. Select the operation again in the refreshed tree.");
            void queryClient.invalidateQueries({ queryKey: ["openapiContract", project, "operations"] });
            return;
        }
        if (tab) {
            if (!code || tab !== "Document") return;
            const selection = operationSelection(code.state.doc.toString(), target.operation);
            handled.current = target;
            setNavigationError(selection ? "" : "Search the document for this operation.");
            code.focus();
            if (selection) code.dispatch({selection: {anchor: selection.start, head: selection.end}, scrollIntoView:true});
            return;
        }
        if (!editor.current) {
            setDraft(current);
            setEditingText(true);
            return;
        }
        const field = editor.current;
        const selection = operationSelection(field.value, target.operation);
        handled.current = target;
        setNavigationError(selection ? "" : "The method has no direct source location. Search the document for its declaration.");
        field.focus();
        if (selection) field.setSelectionRange(selection.start, selection.end);
        field.scrollIntoView?.({block: "center"});
    }, [target, code, tab, project, contract.isFetching, contract.isError, saved, current, editingText, queryClient]);

    function edit(update: Partial<Draft>) {
        if (current) setDraft({...current, ...update});
    }
    function reset() {
        setNavigationError("");
        setDraft(undefined);
        setInputKey(key => key + 1);
    }
    const change = useMutation({
        mutationFn: async ({value, remove}: {value: Draft; remove?: boolean}) => {
            const revision = value.revision;
            if (remove) {
                await apiClient({ url, method: "DELETE", params: {revision} });
            } else {
                await apiClient({ url, method: "PUT", params: { revision, generateStubs: value.generateStubs, generateDocument: value.generateDocument, generateDefaults: value.generateDefaults, publicDocumentation: value.publicDocumentation, portalSecurity: value.portalSecurity, mode: value.mode, scope: value.validateResponses ? "requests-and-responses" : "requests" },
                    headers: { "Content-Type": "application/yaml" }, data: value.document });
            }
        },
        onSuccess: async () => {
            await Promise.all([
                queryClient.invalidateQueries({ queryKey: ["openapiContract", project] }),
                queryClient.invalidateQueries({ queryKey: ["getRestStubs"] }),
            ]);
            reset();
        },
    });
    const failure = isAxiosError(change.error) ? change.error.response : undefined;
    const conflict = failure?.status === 409 && failure.data?.code !== "generated_stub_conflict";
    return <Box className="request-log" aria-label="OpenAPI request validation">
        {navigationError && <Text role="alert">{navigationError}</Text>}
        {contract.isLoading && <Text>Loading contract…</Text>}
        {contract.isError && <Text role="alert">Could not load the project contract.</Text>}
        {contract.isSuccess && <Text>{!contract.data.enabled ? "Request validation is off." : contract.data.mode === "none"
            ? "Validation is off. The OpenAPI document is saved." : contract.data.mode === "soft"
            ? "Contract violations are logged as warnings." : contract.data.mode === "hard-spec"
            ? "Contract violations return errors defined in the OpenAPI document." : contract.data.validateResponses
            ? "Requests and stub responses must match the project contract." : "Requests must match the project contract."}</Text>}
        <fieldset disabled={!current || change.isPending || loadingFile}>
            {tab && <div role="tablist" aria-label="OpenAPI description" className="workspace-tabs">
                {(["Document", "Settings"] as const).map(name =>
                    <button type="button" key={name} role="tab" aria-selected={tab === name}
                        onClick={() => onTab?.(name)}>{name}</button>)}
            </div>}
            <div hidden={tab === "Settings"} className="contract-document">
            {tab && <p>Paste an OpenAPI 3.0 or 3.1 document in YAML or JSON. Use Settings to publish documentation, validate traffic or generate stubs.</p>}
            {tab ? current && <ContractDocument value={typeof current.document === "string" ? current.document : ""}
                disabled={change.isPending || loadingFile} ready={setCode} onChange={document => edit({document})} /> : editingText ? <>
                <label htmlFor={documentId}>OpenAPI document</label>
                <textarea ref={editor} id={documentId} rows={14} spellCheck={false}
                    value={typeof current?.document === "string" ? current.document : ""}
                    onChange={e => edit({document: e.target.value})}/>
                <Button onClick={() => {reset(); setEditingText(false); change.reset();}}>{draft ? 'Discard draft and close' : 'Close document editor'}</Button>
            </> : <>
                <label>OpenAPI 3.0 or 3.1 contract <input key={inputKey} type="file" accept=".json,.yaml,.yml"
                    onChange={e => edit({document: e.target.files?.[0] ?? saved?.document ?? ""})}/></label>
                <Button disabled={current?.document instanceof File} onClick={() => {
                    edit({}); setEditingText(true);
                }}>Edit saved document</Button>
            </>}
            {tab && <label>Load file <input type="file" key={inputKey} accept=".json,.yaml,.yml" onChange={async e => {
                const file = e.target.files?.[0];
                e.target.value = "";
                if (!file || (draft && !window.confirm("Replace your draft with this file?"))) return;
                try {
                    setLoadingFile(true);
                    const document = await file.text();
                    setNavigationError("");
                    edit({document});
                } catch { setNavigationError("Could not read this file."); }
                finally { setLoadingFile(false); }
            }} /></label>}
            </div>
            <div hidden={tab === "Document"} className="contract-options">
            {tab && <h3>Documentation <Help topic="contract" /></h3>}
            <label><input type="checkbox" checked={current?.publicDocumentation ?? false}
                onChange={e => edit({publicDocumentation: e.target.checked})}/> Enable API documentation</label>
            {current?.publicDocumentation && saved?.portalSecurity && <label>Documentation access
                <select value={current.portalSecurity} onChange={e => edit({portalSecurity: e.target.value as Draft["portalSecurity"]})}>
                    <option value="NONE">Anyone with the link</option>
                    <option value="OIDC">Project readers signed in with SSO</option>
                </select>
            </label>}
            {current?.publicDocumentation && (current.portalSecurity === "OIDC" ? <Text fontSize="sm">
                Readers need a linked SSO account and project access. Without SSO the portal stays locked.
            </Text> : <Text fontSize="sm">
                Anyone with the link can read operations, descriptions, schemas and examples, including future updates.
                Review them for sensitive data before saving.
            </Text>)}
            {saved?.publicDocumentation && (saved.portalSecurity === "OIDC"
                ? <a href={`/portal/${project}`} target="_blank" rel="noopener noreferrer">Open SSO documentation ↗</a>
                : <a href={BASE_URL + `/public/openapi/${project}`} target="_blank" rel="noopener noreferrer">Open public documentation ↗</a>)}
            {tab && <h3>Validation</h3>}
            <label>Validation mode <select aria-label="Validation mode" value={current?.mode ?? "hard"} onChange={e => edit({mode: e.target.value as ValidationMode})}>
                <option value="none">Keep document without validation</option>
                <option value="hard">Reject violations</option>
                <option value="hard-spec">Reject with contract error response</option>
                <option value="soft">Log warnings</option>
            </select></label>
            <label><input type="checkbox" checked={current?.validateResponses ?? false}
                onChange={e => edit({validateResponses: e.target.checked})}/> Also validate stub responses</label>
            {tab && <h3>Generation</h3>}
            <label><input type="checkbox" checked={current?.generateStubs ?? false}
                onChange={e => edit({generateStubs: e.target.checked})}/> Update generated stubs when saving this contract</label>
            <label><input type="checkbox" checked={current?.generateDefaults ?? false} disabled={!current?.generateStubs}
                onChange={e => edit({generateDefaults: e.target.checked})}/> Generate a fallback stub for each operation with a 2xx response</label>
            <label><input type="checkbox" checked={current?.generateDocument ?? false}
                onChange={e => edit({generateDocument: e.target.checked})}/> Update this contract when saving REST stubs</label>
            {current?.generateDocument && <Text fontSize="sm">
                Saving a static stub rewrites this document as JSON. YAML comments and formatting will be lost.
            </Text>}
            </div>
            {tab && <Button disabled={contract.isFetching} onClick={async () => {
                if (draft && !window.confirm("Discard document and settings changes and reload?")) return;
                const updated = await contract.refetch();
                if (updated.isSuccess) {reset(); change.reset();}
            }}>Refresh</Button>}
            <Button disabled={!draft || !draft.document || conflict} onClick={() => draft && change.mutate({value: draft})}>
                {editingText ? "Save document" : "Apply contract"}
            </Button>
            {saved?.enabled && <Button disabled={conflict} onClick={() => current && (!tab || window.confirm("Delete the saved contract and disable validation?")) && change.mutate({value: current, remove: true})}>Delete saved contract</Button>}
        </fieldset>
        {conflict && <Button disabled={contract.isFetching} onClick={async () => {
            const updated = await contract.refetch();
            if (updated.isSuccess) {reset(); change.reset();}
        }}>Discard draft and reload saved version</Button>}
        {tab && change.isSuccess && !draft && <Text role="status">{change.variables.remove ? "Contract deleted." : "OpenAPI document and settings saved."}</Text>}
        {change.isError && <Text role="alert">{typeof failure?.data === "string"
            ? failure.data.trim() : failure?.data?.message ?? "Could not update the contract."}</Text>}
        <div hidden={tab === "Document"}>
        {tab && <h3>Synchronize with a Git repository <Help topic="git" /></h3>}
        <OpenAPIGitPanel expanded={tab === "Settings"} key={project} project={project} revision={saved?.revision}
            hasDraft={!!draft || change.isPending || loadingFile} published={!!saved?.publicDocumentation}/>
        </div>
    </Box>;
}
