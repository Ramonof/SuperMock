import { Select } from "@chakra-ui/react";
import type { RestStub } from "./RestStubList";

export type UrlMode = "path" | "equalTo" | "matches" | "pathMatches" | "pathTemplate";

export function UrlMatchMode({ mode, onChange }: { mode: UrlMode; onChange: (mode: UrlMode) => void }) {
    return <label>URL match
        <Select value={mode} onChange={event => onChange(event.target.value as UrlMode)}>
            <option value="path">Path or path template (* for any URL)</option>
            <option value="pathTemplate">Path template with parameter matchers</option>
            <option value="equalTo">Exact path and query</option>
            <option value="pathMatches">Path regex</option>
            <option value="matches">Path and query regex</option>
        </Select>
    </label>;
}

export function readUrlMatch(stub: RestStub) {
    const { url, ...conditions } = stub.request_conditions ?? {};
    if (url && typeof url === "object") {
        const rule = url as Record<string, unknown>;
        if (rule.pathTemplate && typeof rule.pathTemplate === "object" && "template" in rule.pathTemplate && typeof rule.pathTemplate.template === "string") {
            const parameters = "parameters" in rule.pathTemplate ? rule.pathTemplate.parameters : {};
            return { mode: "pathTemplate" as const, value: rule.pathTemplate.template, conditions: { ...conditions, pathParameters: parameters } };
        }
        for (const mode of ["equalTo", "pathMatches", "matches"] as const) {
            const value = rule[mode];
            if (typeof value === "string") return { mode, value, conditions };
        }
    }
    return { mode: "path" as const, value: stub.path, conditions };
}

export function writeUrlMatch(mode: UrlMode, value: string, conditionsText: string) {
    const conditions = JSON.parse(conditionsText);
    if (!conditions || typeof conditions !== "object" || Array.isArray(conditions)) {
        throw new Error("Request conditions must be a JSON object.");
    }
    if ("url" in conditions) throw new Error("Use the URL match field to configure the URL.");
    if (mode === "pathTemplate") {
        const { pathParameters, ...other } = conditions;
        if (pathParameters !== undefined && (!pathParameters || typeof pathParameters !== "object" || Array.isArray(pathParameters))) {
            throw new Error("Path parameter matchers must be a JSON object.");
        }
        return { path: value, request_conditions: { ...other, url: { pathTemplate: { template: value, parameters: pathParameters } } } };
    }
    if ("pathParameters" in conditions) throw new Error("Use path template mode or remove pathParameters.");
    if (mode === "path") return { path: value, request_conditions: conditions };
    return { path: "*", request_conditions: { ...conditions, url: { [mode]: value } } };
}
