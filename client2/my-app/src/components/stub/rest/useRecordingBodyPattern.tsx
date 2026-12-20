import { useState } from "react";

export function useRecordingBodyPattern(snapshot = false) {
    const [matcher, setMatcher] = useState(snapshot ? "" : "auto");
    const [caseInsensitive, setCaseInsensitive] = useState(false);
    const [ignoreArrayOrder, setIgnoreArrayOrder] = useState(true);
    const [ignoreExtraElements, setIgnoreExtraElements] = useState(true);
    const useDefault = !matcher || (!snapshot && matcher === "auto");
    const value = useDefault ? {} : {requestBodyPattern: {
        matcher,
        ...(matcher === "equalTo" && {caseInsensitive}),
        ...(matcher === "equalToJson" && {ignoreArrayOrder, ignoreExtraElements}),
    }};
    return {
        value,
        fields: (disabled: boolean, reset: () => void) => <>
            <label>Request body matching
                <select value={matcher} disabled={disabled} onChange={event => {
                    setMatcher(event.target.value);
                    reset();
                }}>
                    {snapshot && <option value="">Keep recorded rule</option>}
                    <option value="auto">Detect from Content-Type</option>
                    <option value="equalTo">Text</option>
                    <option value="equalToJson">JSON</option>
                    <option value="equalToXml">XML</option>
                </select>
            </label>
            {matcher === "equalTo" && <label>
                <input type="checkbox" disabled={disabled} checked={caseInsensitive}
                    onChange={event => { setCaseInsensitive(event.target.checked); reset(); }} /> Ignore case in request body
            </label>}
            {matcher === "equalToJson" && <>
                <label><input type="checkbox" disabled={disabled} checked={ignoreArrayOrder}
                    onChange={event => { setIgnoreArrayOrder(event.target.checked); reset(); }} /> Ignore array order</label>
                <label><input type="checkbox" disabled={disabled} checked={ignoreExtraElements}
                    onChange={event => { setIgnoreExtraElements(event.target.checked); reset(); }} /> Allow extra JSON fields</label>
            </>}
            {snapshot && matcher && <p>Only requests with a recorded body can use this override.</p>}
        </>,
    };
}
