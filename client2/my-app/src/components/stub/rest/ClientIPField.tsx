import JournalField from "./JournalField";

type Props = {conditions: string; onChange: (value: string) => void};

function readConditions(source: string): Record<string, unknown> | undefined {
    try {
        const rules = JSON.parse(source.trim() || "{}");
        if (rules && typeof rules === "object" && !Array.isArray(rules)) return rules;
    } catch {
        // Leave incomplete JSON untouched until the user finishes editing.
    }
}

export default function ClientIPField({conditions, onChange}: Props) {
    const rules = readConditions(conditions);
    const matcher = rules?.clientIp;
    let mode = "";
    let value = "";
    if (matcher !== undefined) {
        const entries = matcher && typeof matcher === "object" ? Object.entries(matcher) : [];
        if (entries.length !== 1 || !["equalTo", "matches", "doesNotMatch"].includes(entries[0][0]) || typeof entries[0][1] !== "string") {
            return <p>Edit the client IP rule in Request conditions to keep its advanced options.</p>;
        }
        [mode, value] = entries[0];
    }
    function update(operator: string, text: string) {
        if (!rules) return;
        const next = {...rules};
        if (operator) next.clientIp = {[operator]: text};
        else delete next.clientIp;
        onChange(JSON.stringify(next, null, 2));
    }
    return <ClientIPMatch mode={mode} value={value} update={update} disabled={!rules} />;
}

type MatchProps = {
    mode: string;
    value: string;
    update: (operator: string, text: string) => void;
    disabled?: boolean;
    recorded?: boolean;
};

export function ClientIPMatch({mode, value, update, disabled, recorded}: MatchProps) {
    const exact = mode === "equalTo";
    const selector = <select disabled={disabled} value={mode} onChange={event => update(event.target.value, value)}>
        <option value="">Any address</option>
        <option value="equalTo">Exact address</option>
        <option value="matches">Matches regex</option>
        <option value="doesNotMatch">Does not match regex</option>
    </select>;
    const address = <input required value={value} placeholder={exact ? "192.0.2.7" : "2001:db8:.*"}
        onChange={event => update(mode, event.target.value)} />;
    if (recorded) return <>
        <JournalField label="Recorded client IP match" hint="Match an exact IP address or use a regular expression to include or exclude addresses.">
            {selector}
        </JournalField>
        {mode && <JournalField label={exact ? "Recorded client IP address" : "Recorded client IP pattern"}
            hint="Only requests with a recorded client IP can match, including when using a negative pattern.">
            {address}
        </JournalField>}
    </>;
    return <>
        <label>Client IP match {selector}</label>
        {mode && <>
            <label>Client IP {exact ? "address" : "pattern"} {address}</label>
            <small>Uses the direct connection address. Behind a proxy this is the proxy’s IP address.</small>
        </>}
    </>;
}
