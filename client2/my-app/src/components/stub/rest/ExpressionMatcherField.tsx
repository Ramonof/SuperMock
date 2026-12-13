type Props = {conditions: string; onChange: (value: string) => void};

export default function ExpressionMatcherField({conditions, onChange}: Props) {
    let rules: Record<string, unknown> | undefined;
    try {
        const value = JSON.parse(conditions.trim() || "{}");
        if (value && typeof value === "object" && !Array.isArray(value)) rules = value;
    } catch {
        // Keep incomplete edits in the request conditions JSON.
    }
    return <label>Request match expression
        <textarea disabled={!rules} value={typeof rules?.expression === "string" ? rules.expression : ""}
            placeholder="{{eq request.method 'POST'}}" onChange={event => {
                if (!rules) return;
                const next = {...rules};
                if (event.target.value) next.expression = event.target.value;
                else delete next.expression;
                onChange(Object.keys(next).length ? JSON.stringify(next, null, 2) : "");
            }} />
    </label>;
}
