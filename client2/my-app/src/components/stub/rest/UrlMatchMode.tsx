import { Select } from "@chakra-ui/react";
import type { RestStub } from "./RestStubList";

export type UrlMode = "path" | "equalTo";

export function UrlMatchMode({ mode, onChange }: { mode: UrlMode; onChange: (mode: UrlMode) => void }) {
    return <label>URL match
        <Select value={mode} onChange={event => onChange(event.target.value as UrlMode)}>
            <option value="path">Path or path template (* for any URL)</option>
            <option value="equalTo">Exact path and query</option>
        </Select>
    </label>;
}

export function readUrlMatch(stub: RestStub) {
    const { url, ...conditions } = stub.request_conditions ?? {};
    if (url && typeof url === "object" && "equalTo" in url && typeof url.equalTo === "string") {
        return { mode: "equalTo" as const, value: url.equalTo, conditions };
    }
    return { mode: "path" as const, value: stub.path, conditions };
}

export function writeUrlMatch(mode: UrlMode, value: string, conditionsText: string) {
    const conditions = JSON.parse(conditionsText);
    if (!conditions || typeof conditions !== "object" || Array.isArray(conditions)) {
        throw new Error("Request conditions must be a JSON object.");
    }
    if ("url" in conditions) throw new Error("Use the URL match field to configure the URL.");
    if (mode === "path") return { path: value, request_conditions: conditions };
    return { path: "*", request_conditions: { ...conditions, url: { [mode]: value } } };
}
