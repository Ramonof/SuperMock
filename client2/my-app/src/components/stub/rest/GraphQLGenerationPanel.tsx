import { useState, type FormEvent } from "react";
import { Button, Text } from "@chakra-ui/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { isAxiosError } from "axios";
import apiClient from "@/utils/request";

type TextRule = { fixed?: string; pattern?: string; minLength?: number; maxLength?: number };
type Range = { min?: number; max?: number };
type Settings = { string?: TextRule; id?: TextRule; int?: Range; float?: Range & {scale?: number}; boolean?: boolean; listSize?: number };
function TextFields({ name, rule }: {name: string; rule?: TextRule}) {
    const [mode, setMode] = useState(rule?.fixed != null ? "fixed" : rule?.pattern != null ? "pattern" : rule ? "length" : "random");
    return <fieldset><legend>{name}</legend>
        <label>{name} generation <select name={name} value={mode} onChange={e => setMode(e.target.value)}>
            <option value="random">Random</option><option value="fixed">Fixed value</option>
            <option value="pattern">Regular expression</option><option value="length">Length range</option>
        </select></label>
        {mode === "fixed" && <label>Fixed {name} <input key="fixed" name={name + "Fixed"} defaultValue={rule?.fixed} /></label>}
        {mode === "pattern" && <label>{name} pattern <input key="pattern" name={name + "Pattern"} defaultValue={rule?.pattern} /></label>}
        {mode === "length" && <>
            <label>Minimum {name} length <input type="number" min="0" max="65536" name={name + "Min"} defaultValue={rule?.minLength} /></label>
            <label>Maximum {name} length <input type="number" min="0" max="65536" name={name + "Max"} defaultValue={rule?.maxLength} /></label>
        </>}
    </fieldset>;
}

export default function GraphQLGenerationPanel({url, onSaved}: {url: string; onSaved: () => void}) {
    const key = ["graphqlGeneration", url];
    const client = useQueryClient();
    const [saved, setSaved] = useState(0);
    const params = { view: "generation" };
    const query = useQuery<Settings>({queryKey: key, queryFn: async () => (await apiClient({ url, params })).data});
    const save = useMutation({mutationFn: async (settings: Settings) => {
        await apiClient({ url, params, method: "PUT", data: settings });
        return settings;
    }, onSuccess: value => { client.setQueryData(key, value); setSaved(s => s + 1); onSaved(); }});
    function submit(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        const data = new FormData(event.currentTarget);
        const number = (key: string) => data.get(key) ? Number(data.get(key)) : undefined;
        const textRule = (name: string): TextRule | undefined => {
            switch (data.get(name)) {
                case "fixed": return { fixed: String(data.get(name + "Fixed")) };
                case "pattern": return { pattern: String(data.get(name + "Pattern")) };
                case "length": return { minLength: number(name + "Min"), maxLength: number(name + "Max") };
                default: return undefined;
            }
        };
        const boolean = data.get("boolean");
        save.mutate({string: textRule("String"), id: textRule("ID"), int: { min: number("IntMin"), max: number("IntMax") },
            float: { min: number("FloatMin"), max: number("FloatMax"), scale: number("scale") },
            boolean: boolean === "random" ? undefined : boolean === "true", listSize: number("size")});
    }
    const settings = query.data;
    return <details><summary>Generated values</summary>
        {query.isError && <Text role="alert">Could not load generation settings.</Text>}
        {settings && <form key={saved + JSON.stringify(settings)} onSubmit={submit}>
            <fieldset disabled={save.isPending}>
                <TextFields name="String" rule={settings.string} /><TextFields name="ID" rule={settings.id} />
                {(["Int", "Float"] as const).map(type => {
                    const range = type === "Int" ? settings.int : settings.float;
                    return <fieldset key={type}><legend>{type}</legend>
                        <label>Minimum {type} <input type="number" step={type === "Int" ? 1 : "any"} name={type + "Min"} defaultValue={range?.min} /></label>
                        <label>Maximum {type} <input type="number" step={type === "Int" ? 1 : "any"} name={type + "Max"} defaultValue={range?.max} /></label>
                    </fieldset>;
                })}
                <label>Float decimal places <input type="number" min="0" max="16" name="scale" defaultValue={settings.float?.scale} placeholder="2" /></label>
                <label>Boolean generation <select name="boolean" defaultValue={settings.boolean?.toString() ?? "random"}>
                    <option value="random">Random</option><option>true</option><option>false</option>
                </select></label>
                <label>Items per list <input type="number" min="0" max="1000" name="size" defaultValue={settings.listSize} placeholder="3" /></label>
                <Button type="submit">Save generation settings</Button>
                <Button type="button" onClick={() => save.mutate({})}>Restore defaults</Button>
            </fieldset>
        </form>}
        {save.isSuccess && <Text role="status">Generation settings saved.</Text>}
        {save.isError && <Text role="alert">{isAxiosError(save.error) && typeof save.error.response?.data === "string"
            ? save.error.response.data.trim() : "Could not update generation settings."}</Text>}
    </details>;
}
