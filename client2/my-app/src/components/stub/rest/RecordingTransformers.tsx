type Settings = {transformers?: string[]; transformerParameters?: Record<string, unknown>};

function includesNull(value: unknown): boolean {
    return value === null || (typeof value === "object" && Object.values(value).some(includesNull));
}

export function recordingTransformers(names: string, parameters: string): {value?: Settings; error?: string} {
    const list = names.trim() ? names.split(",").map(name => name.trim()) : [];
    if (list.some(name => !name || name.includes("\0")) || new Set(list).size !== list.length) {
        return {error: "Enter distinct transformer names separated by commas."};
    }
    if (new TextEncoder().encode(names + parameters).length > 65536) return {error: "Recording options must fit in 64 KiB."};
    const value: Settings = list.length ? {transformers: list} : {};
    if (parameters.trim()) {
        try {
            const parsed = JSON.parse(parameters);
            if (typeof parsed !== "object" || Array.isArray(parsed) || includesNull(parsed)) {
                return {error: "Use a JSON object without null values."};
            }
            value.transformerParameters = parsed;
        } catch {
            return {error: "Enter valid JSON for transformer parameters."};
        }
    }
    return {value};
}

type Props = {
    names: string;
    parameters: string;
    disabled: boolean;
    error?: string;
    onChange: (names: string, parameters: string) => void;
};

export default function RecordingTransformers({names, parameters, disabled, error, onChange}: Props) {
    return <>
        <details className="recording-options">
            <summary>Recording transformers</summary>
            <p>Only server-installed transformers run. Unknown names are skipped. Avoid secrets in parameters.</p>
            <label>Transformer names
                <input value={names} placeholder="modify-response-header" disabled={disabled} spellCheck={false}
                    onChange={e => onChange(e.target.value, parameters)} />
            </label>
            <label>Transformer parameters (JSON)
                <textarea rows={3} value={parameters} placeholder={'{"headerValue":"123"}'} disabled={disabled} spellCheck={false}
                    onChange={e => onChange(names, e.target.value)} />
            </label>
        </details>
        {error && <p role="alert">{error}</p>}
    </>;
}
