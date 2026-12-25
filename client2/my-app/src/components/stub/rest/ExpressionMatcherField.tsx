import { CodeField } from "./CodeField";
type Props = {conditions: string; onChange: (value: string) => void};

export default function ExpressionMatcherField({conditions, onChange}: Props) {
    let rules: Record<string, unknown> | undefined;
    try {
        const value = JSON.parse(conditions.trim() || "{}");
        if (value && typeof value === "object" && !Array.isArray(value)) rules = value;
    } catch {
        // Keep incomplete edits in the request conditions JSON.
    }
    return <CodeField label="Request match expression" templates disabled={!rules} value={typeof rules?.expression === "string" ? rules.expression : ""}
            placeholder="{{eq request.method 'POST'}}" onChange={text => {
                if (!rules) return;
                const next = {...rules};
                if (text) next.expression = text;
                else delete next.expression;
                onChange(Object.keys(next).length ? JSON.stringify(next, null, 2) : "");
            }} />;
}
