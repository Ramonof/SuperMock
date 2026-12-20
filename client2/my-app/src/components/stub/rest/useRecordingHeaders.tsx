import { useState } from "react";

type HeaderMode = "none" | "clear" | "selected" | "all";

function headerOptions(mode: HeaderMode, raw: string, ignoreCase: boolean) {
    if (mode === "none") return {};
    if (mode === "clear") return {value: {captureHeaders: {}}};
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

export function useRecordingHeaders(snapshot = false) {
    const [headerMode, setHeaderMode] = useState<HeaderMode>("none");
    const [selectedHeaders, setSelectedHeaders] = useState("");
    const [excludedHeaders, setExcludedHeaders] = useState("");
    const [ignoreCase, setIgnoreCase] = useState(false);
    const headers = headerOptions(headerMode, headerMode === "all" ? excludedHeaders : selectedHeaders, ignoreCase);
    return {
        ...headers,
        fields: (disabled: boolean, reset: () => void) => <>
            <label>Request headers
                <select value={headerMode} disabled={disabled}
                    onChange={e => { setHeaderMode(e.target.value as HeaderMode); reset(); }}>
                    <option value="none">{snapshot ? "Keep recorded rules" : "Ignore headers"}</option>
                    {snapshot && <option value="clear">Ignore headers</option>}
                    <option value="selected">Match selected headers</option>
                    <option value="all">Match all eligible headers</option>
                </select>
            </label>
            {headerMode === "selected" && <>
                <label>Headers to match
                    <input value={selectedHeaders} disabled={disabled} placeholder="X-Plan, Accept" aria-invalid={!!headers.error}
                        onChange={e => { setSelectedHeaders(e.target.value); reset(); }} />
                </label>
                <label><input type="checkbox" checked={ignoreCase} disabled={disabled}
                    onChange={e => { setIgnoreCase(e.target.checked); reset(); }} /> Ignore case in header values</label>
            </>}
            {headerMode === "all" && <>
                <label>Headers to exclude
                    <input value={excludedHeaders} disabled={disabled} placeholder="User-Agent, X-Trace-Id" aria-invalid={!!headers.error}
                        onChange={e => { setExcludedHeaders(e.target.value); reset(); }} />
                </label>
                <p>Custom headers can contain secrets. Exclude sensitive fields or match only selected headers.</p>
            </>}
            {headers.error && <p role="alert">{headers.error}</p>}
        </>,
    };
}
