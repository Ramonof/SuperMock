import { BASE_URL } from "@/main";
import apiClient from "@/utils/request";
import { Flex, Input, Button, Spinner } from "@chakra-ui/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { isAxiosError } from "axios";
import { IoMdAdd } from "react-icons/io";
import TemplatePicker, { useTemplatePreview, type TemplateChoice } from "./TemplatePicker";

const ProjectForm = ({ onCreated }: { onCreated?: () => void }) => {
	const [useTemplate, setUseTemplate] = useState(false);
	const [slug, setSlug] = useState("");
	const preview = useTemplatePreview(slug);
	const [newProject, setNewProject] = useState("");
	const [useHost, setUseHost] = useState(false);
	const [hostname, setHostname] = useState("");
	const [error, setError] = useState("");
	const label = hostname.trim().toLowerCase();
	const validHost = !useHost || /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label);
	const canSubmit = !!newProject.trim() && validHost &&
		(!useTemplate || (!!slug && preview.data?.slug === slug && !preview.isFetching && !preview.isError));

	const queryClient = useQueryClient();

	const { mutate: createProject, isPending: isCreating } = useMutation({
		mutationKey: ["createProject"],
		mutationFn: async ({ name, hostname, template }: { name: string; hostname?: string; template?: TemplateChoice }) => {
			if (template) {
				await apiClient({
					url: BASE_URL + "/api-templates/" + encodeURIComponent(template.slug) + "/projects",
					method: "POST",
					params: { name },
					data: { digest: template.digest, hostname },
				});
				return;
			}
			await apiClient({
				url: BASE_URL + (hostname ? "/mock-apis" : "/projects"),
				method: "POST",
				data: JSON.stringify(hostname ? { mockApi: { name, hostname } } : { name }),
			});
		},
		onSuccess: async () => {
			setNewProject("");
			setHostname("");
			setUseHost(false);
			setUseTemplate(false);
			setSlug("");
			// The initial list request may still contain the pre-creation snapshot.
			await queryClient.cancelQueries({ queryKey: ["projects"] });
			onCreated?.();
			await queryClient.invalidateQueries({ queryKey: ["projects"] });
		},
		onError: (reason) => {
			if (useTemplate && isAxiosError(reason) && [404, 412].includes(reason.response?.status ?? 0)) {
				setSlug("");
				setError("The template changed or was removed. Choose a template again to review the latest version.");
				void queryClient.invalidateQueries({ queryKey: ["api-templates", "list"] });
				return;
			}
			setError(isAxiosError(reason) && reason.response?.status === 409
				? "That project name or subdomain is already in use."
				: "Could not create the project. Check the name and try again.");
		},
	});

	return (
		<form className="project-create" onSubmit={event => {
			event.preventDefault();
			if (isCreating || !canSubmit) return;
			setError("");
			createProject({
				name: newProject.trim(), hostname: useHost ? label : undefined,
				template: useTemplate ? preview.data : undefined,
			});
		}}>
			<Flex gap={2} flex={1}>
				<Input
					type='text'
					aria-label="Project name"
					disabled={isCreating}
					placeholder="Name your new project"
					value={newProject}
					onChange={(e) => { setNewProject(e.target.value); setError(""); }}
				/>
				<Button
					type='submit'
					aria-label="Create project"
					disabled={isCreating || !canSubmit}
					_active={{
						transform: "scale(.97)",
					}}
				>
					{isCreating ? <Spinner size={"xs"} /> : <><IoMdAdd size={19} /> Create project</>}
				</Button>
			</Flex>
			<div className="project-create-options">
				<button className="template-toggle" type="button" disabled={isCreating}
					aria-expanded={useTemplate}
					onClick={() => { setUseTemplate(!useTemplate); setSlug(""); setError(""); }}>
					{useTemplate ? "Start with a blank project" : "Start from a template"}
				</button>
				<label className="project-host-toggle">
					<input type="checkbox" checked={useHost} disabled={isCreating}
						onChange={event => { setUseHost(event.target.checked); setError(""); }} />
					Use a custom subdomain
				</label>
			</div>
			{useTemplate && <TemplatePicker slug={slug} disabled={isCreating} preview={preview}
				choose={value => { setSlug(value); setError(""); }} />}
			{useHost && <div className="project-host-field">
				<Input aria-label="Mock subdomain" placeholder="orders" value={hostname}
					disabled={isCreating} maxLength={63} autoCapitalize="none" spellCheck={false}
					aria-invalid={!!hostname && !validHost} aria-describedby="mock-host-hint"
					onChange={event => { setHostname(event.target.value); setError(""); }} />
				<span id="mock-host-hint">Use letters A–Z, numbers and internal hyphens. Enter only the subdomain, without a dot or port.</span>
			</div>}
			{error && <p role="alert">{error}</p>}
		</form>
	);
};
export default ProjectForm;
