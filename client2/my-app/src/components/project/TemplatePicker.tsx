import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

type Summary = {
    slug: string;
    name: string;
    type: "REST" | "Unstructured";
    tags?: string[];
    description?: string;
    count: number;
    digest: string;
};
type Preview = Summary & {
    logo?: { contentType: string; data: string };
    routes: { method: string; url: string; status: number }[];
};
export type TemplateChoice = Pick<Summary, "slug" | "digest">;
const root = BASE_URL + "/api-templates";

export function useTemplatePreview(slug: string) {
    return useQuery<Preview>({
        queryKey: ["api-templates", "preview", slug], enabled: !!slug,
        retry: false, gcTime: 0, refetchOnWindowFocus: false,
        queryFn: async ({ signal }) => {
            const { data } = await apiClient<Preview>({ url: root + "/" + encodeURIComponent(slug) + "/preview", signal });
            if (data.slug !== slug || !data.digest) throw new Error("Unexpected template");
            return data;
        },
    });
}

type Props = {
    slug: string;
    choose: (slug: string) => void;
    preview: ReturnType<typeof useTemplatePreview>;
    disabled: boolean;
};

export default function TemplatePicker({ slug, choose, preview, disabled }: Props) {
    const [search, setSearch] = useState("");
    const catalogue = useQuery<Summary[]>({
        queryKey: ["api-templates", "list"], retry: false, gcTime: 0,
        queryFn: async ({ signal }) => (await apiClient({ url: root, params: { includeBuiltins: true }, signal })).data.templates,
    });
    const selected = preview.data;
    const query = search.trim().toLowerCase();
    const entries = (catalogue.data ?? []).filter(item =>
        [item.slug, item.name, item.description ?? "", ...(item.tags ?? [])].some(value => value.toLowerCase().includes(query)));
    const groups = [
        { label: "Workspace", items: entries.filter(item => !item.slug.startsWith("builtin.")) },
        { label: "Built-in examples", items: entries.filter(item => item.slug.startsWith("builtin.")) },
    ];
    return <section className="template-picker" aria-label="Template catalogue">
        {catalogue.isPending ? <p role="status">Loading templates…</p>
            : catalogue.isError ? <p role="alert">Could not load templates. <button type="button" onClick={() => catalogue.refetch()}>Retry</button></p>
            : !catalogue.data.length ? <p>No templates yet. Publish one with <code>templates sync</code>.</p>
            : <>
                <div className="template-picker__filters">
                    <input type="search" aria-label="Search templates" placeholder="Search by name, description or tag"
                        disabled={disabled} value={search} onChange={event => { setSearch(event.target.value); choose(""); }} />
                    <select value={slug} disabled={disabled || !entries.length} aria-label="API template"
                        onChange={event => choose(event.target.value)}>
                        <option value="">{entries.length ? "Choose a template" : "No matching templates"}</option>
                        {groups.map(group => group.items.length > 0 && <optgroup key={group.label} label={group.label}>
                            {group.items.map(item => <option key={item.slug} value={item.slug}>{item.name} ({item.slug})</option>)}
                        </optgroup>)}
                    </select>
                </div>
                {slug && (preview.isError ? <p role="alert">Could not load the preview. <button type="button"
                    onClick={() => preview.refetch()}>Retry</button></p>
                    : !selected || preview.isFetching ? <p role="status">Loading preview…</p>
                    : <div className="template-picker__details">
                        <div className="template-picker__summary">
                            {selected.logo && <img alt="" width={40} height={40}
                                src={`data:${selected.logo.contentType};base64,${selected.logo.data}`} />}
                            <div><strong>{selected.name}</strong>
                                <p>{selected.type} · {selected.count} {selected.count === 1 ? "stub" : "stubs"}</p>
                            </div>
                        </div>
                        {selected.description && <p>{selected.description}</p>}
                        {selected.tags?.length ? <div className="template-picker__tags">
                            {selected.tags.map((tag, i) => <span key={i}>{tag}</span>)}
                        </div> : null}
                        {!!selected.routes.length && <ul aria-label="Example routes">
                            {selected.routes.map((route, i) => <li key={i}><b>{route.method}</b>
                                <code>{route.url}</code><span>{route.status || "Fault"}</span></li>)}
                        </ul>}
                        {selected.count > selected.routes.length && <p>And {selected.count - selected.routes.length} more</p>}
                    </div>)}
            </>}
    </section>;
}
