import { ChakraProvider } from "@chakra-ui/react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import WebhookFields from "./WebhookFields";

afterEach(cleanup);

it("preserves other conditions and callback settings when editing and removing a webhook", () => {
    const save = vi.fn();
    const match = {headers: {"X-Id": {equalTo: "42"}}, scenarioName: "checkout"};
    const hook = {method: "POST", url: "https://example.test/webhook", headers: {Accept: "text/plain"},
        delay: {type: "fixed", milliseconds: 40}};
    render(<ChakraProvider><WebhookFields conditions={JSON.stringify({...match, webhooks: [hook]})} onChange={save} /></ChakraProvider>);
    fireEvent.change(screen.getByLabelText("Webhook body"), {target: {value: "{{originalRequest.body}}"}});
    expect(JSON.parse(save.mock.calls[0][0])).toEqual({...match, webhooks: [{...hook, body: "{{originalRequest.body}}"}]});
    fireEvent.click(screen.getByText("Remove webhook 1"));
    expect(JSON.parse(save.mock.calls[1][0])).toEqual(match);
});

it("leaves malformed conditions untouched and reports invalid nested webhook fields", () => {
    const save = vi.fn();
    const view = render(<WebhookFields conditions="{" onChange={save} />);
    expect(view.container.textContent).toBe("");
    for (const invalid of [{headers: {Accept: 2}}, {delay: {type: "uniform", lower: 1}}, {delay: "fixed"}, {body: []}]) {
        const webhooks = [{method: "PUT", url: "https://example.test", ...invalid}];
        view.rerender(<WebhookFields conditions={JSON.stringify({webhooks})} onChange={save} />);
        expect(screen.getByRole("alert").textContent).toContain("webhooks array");
    }
    expect(save).not.toHaveBeenCalled();
});
