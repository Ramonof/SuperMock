"""Run against a disposable SuperMock stack with the indicated E2E settings."""
import json
import os
import re
import unittest
import uuid

from playwright.sync_api import expect, sync_playwright


class RestWorkflow(unittest.TestCase):
    def test_first_stub_and_request_log(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        project = f"browser-test-{uuid.uuid4().hex}"
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(
                channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome")
            )

            page = browser.new_page()
            try:
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                page.get_by_label("Project name").fill(project)
                page.get_by_label("Create project").click()
                page.get_by_role("link").filter(has_text=project).click()
                page.get_by_role("link").filter(has_text="REST API").click()
                expect(page.get_by_text("No request stubs yet")).to_be_visible()
                project_id = re.search(r"/project/(\d+)/", page.url).group(1)
                page.get_by_role("link", name="Add stub").click()
                page.get_by_label("Stub name").fill("Hello")
                page.get_by_label("Request path").fill("/hello")
                page.get_by_label("Response body", exact=True).fill('{"hello":"world"}')
                page.locator('form.stub-form button[type="submit"]').click()
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))

                mock = browser.new_page()
                response = mock.goto(f"{api}/projects/{project_id}/hello")
                self.assertEqual(response.status, 200)
                self.assertEqual(response.json(), {"hello": "world"})
                mock.close()

                page.goto(f"{ui}/project/{project_id}/rest/stubs")
                page.get_by_role("button", name="Show request log").click()
                expect(page.locator(".request-log p")).to_contain_text(re.compile(r"GET /hello\s*·\s*200\s+(?:·\s*)?matched\b"))
                missing = page.request.get(f"{api}/projects/{project_id}/missing")
                self.assertEqual(missing.status, 404)
                page.get_by_label("Show requests").select_option("false")
                expect(page.locator(".request-log p")).to_contain_text("GET /missing")
                page.get_by_label("Show requests").select_option("true")
                expect(page.locator(".request-log p")).to_contain_text("GET /hello")
                journal = f"{api}/api/v1/projects/{project_id}/stub-requests"
                token = page.evaluate("localStorage.getItem('auth-token')")
                auth = {"Authorization": f"Bearer {token}"}
                for filters, count in [
                    ({"limit": "1"}, 2),
                    ({"method": "get", "path": "/hello", "status": "200", "matched": "true"}, 1),
                    ({"path": "/hello", "matched": "false"}, 0),
                ]:
                    result = page.request.get(journal, params={"view": "count", **filters}, headers=auth)
                    self.assertEqual(result.status, 200)
                    self.assertEqual(result.json(), {"count": count})

                refused = page.request.delete(journal, params={"matched": "true"}, headers=auth)
                self.assertEqual(refused.status, 400)
                other = page.request.post(f"{api}/api/v1/projects", data={"name": project + "-other"}, headers=auth)
                self.assertTrue(other.ok)
                other_id = other.json()["id"]
                self.assertEqual(page.request.get(f"{api}/projects/{other_id}/other").status, 404)
                page.once("dialog", lambda dialog: dialog.dismiss())
                page.get_by_role("button", name="Clear request log").click()
                expect(page.locator(".request-log p")).to_contain_text("GET /hello")
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Clear request log").click()
                expect(page.get_by_text("No requests match this filter.")).to_be_visible()
                self.assertEqual(page.request.get(journal, params={"view": "count"}, headers=auth).json(), {"count": 0})
                self.assertEqual(page.request.delete(journal, headers=auth).status, 204)
                other_log = page.request.get(f"{api}/api/v1/projects/{other_id}/stub-requests", headers=auth)
                self.assertEqual([entry["path"] for entry in other_log.json()], ["/other"])

                with page.expect_download() as event:
                    page.get_by_role("button", name="Export WireMock").click()
                with open(event.value.path(), encoding="utf-8") as file:
                    exported = json.load(file)
                mapping, = exported["mappings"]
                self.assertEqual(mapping["request"]["urlPath"], "/hello")
                self.assertEqual(mapping["response"]["jsonBody"], {"hello": "world"})
                mapping["name"] = "Imported hello"
                mapping["request"]["urlPath"] = "/imported"
                upload = page.locator("label").filter(has_text="Import WireMock").locator('input[type="file"]')
                upload.set_input_files({
                    "name": "wiremock.json", "mimeType": "application/json",
                    "buffer": json.dumps(exported).encode(),
                })
                expect(page.get_by_text("Imported hello", exact=True)).to_be_visible()
                imported = browser.new_page()
                response = imported.goto(f"{api}/projects/{project_id}/imported")
                self.assertEqual(response.status, 200)
                self.assertEqual(response.json(), {"hello": "world"})

                template = {
                    "name": "Greeting template",
                    "request": {"method": "GET", "urlPathTemplate": "/greet/{name}"},
                    "response": {"body": "Hello {{request.path.[1]}}!",
                                 "headers": {"X-Greeting": "{{request.path.[1]}}"},
                                 "transformers": ["response-template"]},
                }
                upload.set_input_files({
                    "name": "template.json", "mimeType": "application/json",
                    "buffer": json.dumps(template).encode(),
                })
                expect(page.get_by_text("Greeting template", exact=True)).to_be_visible()
                response = imported.goto(f"{api}/projects/{project_id}/greet/Ada")
                self.assertEqual(response.status, 200)
                self.assertEqual(response.text(), "Hello Ada!")
                self.assertEqual(response.header_value("x-greeting"), "Ada")
            finally:
                browser.close()


if __name__ == "__main__":
    unittest.main()
