"""Run on a fresh disposable task demo. Mutation tests require a separate opt-in."""
import json
import os
import unittest
import uuid

from playwright.sync_api import expect, sync_playwright


@unittest.skipUnless(os.getenv("SUPERMOCK_E2E_LAB_ID"), "requires a seeded lab")
class DemoLab(unittest.TestCase):
    def setUp(self):
        self.api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        self.ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        self.lab = os.environ["SUPERMOCK_E2E_LAB_ID"]
        self.base = self.api + "/api/v1"
        self.mock = self.api + "/projects/" + self.lab
        self.url = self.base + "/projects/" + self.lab
        pw = sync_playwright().start()
        self.addCleanup(pw.stop)
        browser = pw.chromium.launch(channel=os.getenv("SUPERMOCK_E2E_BROWSER", "chrome"))
        self.addCleanup(browser.close)
        self.page = page = browser.new_page()
        page.set_default_timeout(8000)
        page.goto(self.ui + "/login?redirect=/projects")
        page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
        page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
        page.get_by_role("button", name="Sign in", exact=True).click()
        expect(page.get_by_label("Project name", exact=True)).to_be_visible()
        self.auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}

    def tool(self, name):
        self.page.get_by_role("button", name=name, exact=True).click()
        dialog = self.page.get_by_role("dialog", name=name, exact=True)
        expect(dialog).to_be_visible()
        return dialog

    def test_protocols(self):
        client = self.page.request
        self.assertEqual([r["sku"] for r in client.get(self.mock + "/lab/products").json()], ["A1", "B2"])
        for result in (client.get(self.mock + "/graphql", params={"query": "{products{sku}}"}),
                       client.post(self.mock + "/graphql", data={"query": "{products{sku}}" })):
            self.assertEqual(result.status, 200, result.text())
            self.assertTrue(result.json()["data"]["products"])
        rpc = client.post(self.url + "/grpc/request", headers=self.auth,
                          data={"method": "lab.Catalogue.Get", "body": {"sku": "A1"}})
        self.assertEqual(rpc.json(), {"code": 0, "body": {"sku": "A1", "title": "Tea"}})
        spec = client.get(self.base + "/public/openapi/" + self.lab)
        self.assertEqual(spec.status, 200)
        self.assertIn("/lab/products", spec.text())
        self.assertIn("lab-limit", client.get(self.url + "/rate-limits", headers=self.auth).text())
        self.assertIn("Checkout", client.get(self.url + "/scenarios", headers=self.auth).text())

    def open_editor(self):
        stubs = self.page.request.get(self.url + "/stub", headers=self.auth).json()
        stub = next(s for s in stubs if s["path"] == "/lab/products")
        self.page.goto(f"{self.ui}/project/{self.lab}/rest/stubs/{stub['id']}")
        expect(self.page.get_by_label("Request path", exact=True)).to_have_value("/lab/products")
        expect(self.page.get_by_role("link", name=stub["name"], exact=False)).to_be_visible()

    def test_editor_scroll_and_sidebar(self):
        page = self.page
        self.open_editor()
        rail = page.get_by_role("navigation", name="Project sections")
        editor = page.get_by_role("region", name="Edit response")
        listing = page.locator(".endpoint-scroll")
        save = page.get_by_role("button", name="Save", exact=True)
        priority = page.get_by_label("Priority (1 is highest)")
        original = priority.input_value()
        priority.fill("9")
        for width in (1360, 590, 390):
            page.set_viewport_size({"width": width, "height": 686})
            with self.subTest(width=width):
                self.assertTrue(page.evaluate("""() => document.documentElement.scrollWidth <= innerWidth &&
                    document.documentElement.scrollHeight <= innerHeight"""))
                self.assertLess(rail.bounding_box()["x"], editor.bounding_box()["x"])
                self.assertTrue(editor.evaluate("p => p.scrollWidth <= p.clientWidth + 1"))
                baseline = save.bounding_box()["y"]
                editor.evaluate("p => p.scrollTop = 120")
                self.assertEqual(save.bounding_box()["y"], baseline)
                self.assertGreater(editor.evaluate("p => p.scrollTop"), 0)
                if width >= 520:
                    self.assertLess(listing.bounding_box()["x"], editor.bounding_box()["x"])
                    self.assertAlmostEqual(listing.bounding_box()["y"], editor.bounding_box()["y"], delta=1)
                    self.assertTrue(listing.evaluate("p => p.scrollWidth <= p.clientWidth + 1"))
                    listing.evaluate("p => p.scrollTop = 75")
                    pos = listing.evaluate("p => p.scrollTop")
                    if width == 590:
                        self.assertGreater(pos, 0)
                    self.assertEqual(editor.evaluate("p => p.scrollTop"), 120)
                    editor.evaluate("p => p.scrollTop = 0")
                    self.assertEqual(listing.evaluate("p => p.scrollTop"), pos)
                    page.get_by_label("Hide stub list").click()
                    expect(listing).to_be_hidden()
                    page.get_by_label("Show stub list").click()
                    expect(listing).to_be_visible()
                else:
                    page.get_by_text("Browse stubs").click()
                    expect(listing).to_be_visible()
                    expect(editor).to_be_hidden()
                    page.get_by_label("Back to editor").click()
                rail.get_by_role("button", name="Settings", exact=True).click()
                expect(page.get_by_role("button", name="Project access", exact=True)).to_be_visible()
                rail.get_by_role("button", name="Version history", exact=True).click()
                expect(page.get_by_text("Refresh versions", exact=True)).to_be_visible()
                rail.get_by_role("button", name="Tools", exact=True).click()
                expect(page.get_by_text("Record traffic", exact=True)).to_be_visible()
                rail.get_by_role("button", name="Scenarios", exact=True).click()
                expect(page.get_by_label("State of Checkout")).to_be_visible()
                rail.get_by_role("button", name="Stubs", exact=True).click()
                expect(priority).to_have_value("9")
        page.get_by_role("button", name="Cancel", exact=True).click()
        expect(priority).to_have_value(original)
        page.keyboard.press("Shift+R")
        expect(page.get_by_role("region", name="Request log")).to_be_focused()
        page.keyboard.press("Shift+S")
        expect(page.get_by_role("region", name="REST stubs")).to_be_focused()

    def test_editor_beautify(self):
        page = self.page
        page.set_viewport_size({"width": 590, "height": 686})
        self.open_editor()
        conditions = page.get_by_label("Request conditions JSON")
        expect(conditions).to_be_hidden()
        page.locator("details.request-conditions > summary").click()
        expect(conditions).to_be_visible()
        self.assertGreaterEqual(conditions.evaluate("e => e.clientHeight"), 150)
        raw = {"headers": {"X-Test": {"equalTo": "very-long-" * 40}}, "items": list(range(24))}
        conditions.fill(json.dumps(raw))
        page.get_by_title("Beautify Request conditions JSON").click()
        self.assertEqual(json.loads(conditions.input_value()), raw)
        self.assertTrue(conditions.evaluate("e => e.scrollHeight <= e.clientHeight + 1 && e.scrollWidth <= e.clientWidth + 1"))
        for summary in page.locator(".stub-json-options > summary").all():
            if not summary.evaluate("s => s.parentElement.open"):
                summary.click()
        for label in ("Query match", "Response headers", "Response sequence"):
            field = page.get_by_label(label, exact=True)
            field.fill('[{"code":200}]' if label == "Response sequence" else '{"name":"{{request.path}}"}')
            page.get_by_title("Beautify " + label).click()
            self.assertIn("\n", field.input_value())
        page.get_by_role("radio", name="template", exact=True).check(force=True)
        response = page.get_by_role("textbox", name="Response body", exact=True)
        response.click()
        page.keyboard.press("Control+a")
        page.keyboard.insert_text('{"status":"{{#if (state request.path.id context=\'demo.orders\')}}confirmed{{else}}pending{{/if}}"}')
        page.get_by_title("Beautify Response body").click()
        expect(response.locator(".cm-line")).to_have_count(3)
        expect(response.locator(".syntax-template").first).to_contain_text("{{#if")
        for width in (390, 590, 1360):
            page.set_viewport_size({"width":width, "height":686})
            for selector in (".endpoint-editor", ".cm-scroller", ".endpoint-sidebar"):
                self.assertTrue(page.locator(selector).evaluate("e => e.scrollWidth <= e.clientWidth + 1"), selector)

    def test_workspace_contract(self):
        page = self.page
        self.open_editor()
        rail = page.get_by_role("navigation", name="Project sections")
        self.assertEqual(rail.locator("button span").all_text_contents()[:6],
                         ["Stubs", "Request log", "Chaos", "Settings", "OpenAPI", "Version history"])
        expect(page.get_by_role("button", name="Chaos disabled")).to_be_visible()
        page.get_by_role("button", name="GIT syncing disabled").click()
        expect(page.get_by_role("tab", name="Settings")).to_have_attribute("aria-selected", "true")
        expect(page.get_by_label("SSH repository")).to_be_visible()
        expect(page.get_by_label("Validation mode", exact=True)).to_be_visible()
        page.get_by_role("tab", name="Document").click()
        document = page.get_by_label("OpenAPI document", exact=True)
        expect(document).to_contain_text("openapi")
        document.click()
        page.keyboard.press("Control+a")
        page.keyboard.insert_text("openapi: 3.1.0")
        expect(document.locator(".syntax-key")).to_contain_text("openapi")
        page.get_by_role("tab", name="Settings").click()
        expect(document).to_be_hidden()
        rail.get_by_role("button", name="Stubs", exact=True).click()
        rail.get_by_role("button", name="OpenAPI", exact=True).click()
        expect(document).to_contain_text("openapi: 3.1.0")
        with page.expect_popup() as opened:
            page.get_by_role("link", name="Documentation for OpenAPI documents").first.click()
        expect(opened.value.get_by_role("heading", name="Контракт OpenAPI", exact=True)).to_be_visible()
        self.assertTrue(opened.value.url.endswith("/about/contract"))

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_workspace_settings(self):
        self.open_editor()
        page = self.page
        page.get_by_role("button", name="Settings", exact=True).click()
        panel = page.locator(".workspace-settings")
        expect(panel.get_by_label("Project name")).to_have_value("SuperMock Lab")
        expect(panel.get_by_label("Subdomain")).to_be_visible()
        expect(panel.get_by_label("Authentication method")).to_be_visible()
        expect(panel.get_by_label("Limit name")).to_have_value("lab-limit")
        context = panel.get_by_label("Default state context")
        expect(context).to_be_enabled()
        context.fill("{{request.headers.X-Session}}")
        panel.get_by_text("Save state context").click()
        expect(panel.get_by_text("Default state context saved.")).to_be_visible()
        page.reload()
        page.get_by_role("button", name="Settings", exact=True).click()
        expect(context).to_have_value("{{request.headers.X-Session}}")
        panel.get_by_role("button", name="Project access").click()
        expect(panel.get_by_label("Find recipient")).to_be_visible()
        expect(panel.get_by_label("Authentication method")).to_have_count(1)

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_workspace_chaos(self):
        self.open_editor()
        page = self.page
        page.get_by_role("button", name="Chaos disabled").click()
        panel = page.locator(".workspace-settings")
        panel.get_by_label("Project delay mode").select_option("uniform")
        expect(panel.get_by_label("Maximum delay (ms)")).to_be_visible()
        panel.get_by_label("Project delay mode").select_option("none")
        slider = panel.get_by_role("slider", name="Percentage of failures")
        panel.get_by_label("Affected requests (%)").fill("100")
        expect(slider).to_have_value("100")
        panel.get_by_label("Enable chaos").check()
        for name in ("Close socket", "Reset socket", "Invalid HTTP headers", "Long delay", "HTTP error status"):
            panel.get_by_role("checkbox", name=name, exact=True).uncheck()
        save = panel.get_by_text("Save chaos settings", exact=True)
        expect(save).to_be_disabled()
        panel.get_by_label("HTTP error status").check()
        panel.get_by_label("HTTP error codes").fill("503")
        save.click()
        expect(page.get_by_role("button", name="Chaos enabled")).to_be_visible()
        self.assertEqual(page.request.get(self.mock + "/lab/products").status, 503)
        panel.get_by_label("Enable chaos").uncheck()
        save.click()
        expect(page.get_by_role("button", name="Chaos disabled")).to_be_visible()
        self.assertEqual(page.request.get(self.mock + "/lab/products").status, 200)

    def test_petstore(self):
        client = self.page.request
        projects = client.get(self.base + "/projects", headers=self.auth).json()
        pid = str(next(p["id"] for p in projects if p["name"] == "Swagger Petstore"))
        base = self.api + "/projects/" + pid
        spec = client.get(self.base + "/public/openapi/" + pid)
        self.assertEqual(spec.status, 200)
        self.assertIn("Swagger Petstore", spec.text())
        self.assertEqual(client.get(base + "/pet/42").json()["name"], "Pepper")
        self.assertEqual(client.get(base + "/store/order/10").json()["petId"], 42)
        self.assertEqual(client.get(base + "/user/sam").json()["username"], "sam")
        examples = base + "/pet/findByStatus/MultipleExamples"
        self.assertEqual(client.get(examples + "?status=sold").json(), [])
        self.assertEqual(client.get(examples + "?status=available").json()[0]["id"], 42)
        self.assertEqual(client.get(examples).status, 200)
        logs = client.get(self.base + "/projects/" + pid + "/stub-requests", headers=self.auth).json()
        self.assertTrue(any(row.get("validation_issues") for row in logs))

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_workspace_log(self):
        page = self.page
        settings = page.request.put(self.url + "/journal-settings", headers=self.auth,
                                    data={"recordResponses": True, "recordUrl": True, "recordClientIp": True})
        self.assertTrue(settings.ok)
        self.assertEqual(page.request.get(self.mock + "/lab/products").status, 200)
        self.open_editor()
        page.get_by_role("button", name="Request log", exact=True).click()
        table = page.get_by_role("table", name="Recorded traffic")
        row = table.get_by_role("row").filter(has_text="/lab/products").first
        expect(row).to_contain_text("200")
        for width in (1360, 590, 390):
            page.set_viewport_size({"width": width, "height": 686})
            self.assertTrue(page.locator(".endpoint-section:visible").evaluate("e => e.scrollWidth <= e.clientWidth + 1"))
            refresh = page.get_by_role("button", name="Refresh request log")
            match = page.get_by_role("combobox", name="Show requests", exact=True)
            expect(match).to_be_visible()
            refresh_box, match_box = page.locator(".journal-controls").evaluate("""el =>
                ['button', 'select'].map(tag => el.querySelector(tag).getBoundingClientRect().toJSON())""")
            for key in ("y", "height"):
                self.assertAlmostEqual(refresh_box[key], match_box[key], delta=1)
            self.assertLessEqual(match_box["x"] + match_box["width"], refresh_box["x"])
            self.assertTrue(refresh.evaluate("b => b.scrollWidth <= b.clientWidth"))
            with page.expect_response(lambda r: r.url.startswith(self.url + "/stub-requests?")):
                refresh.click()
            detail = page.get_by_role("dialog", name="Request @")
            for index in (0, 1, 3, 4, 5):
                row.get_by_role("cell").nth(index).click()
                expect(detail.get_by_text("GET /lab/products", exact=True)).to_be_visible()
                page.keyboard.press("Escape")
                expect(detail).to_be_hidden()
                expect(row.get_by_role("button")).to_be_focused()
        row.get_by_role("button", name="/lab/products").press("Enter")
        expect(detail.get_by_text("Client IP", exact=False)).to_be_visible()
        expect(detail.get_by_role("link", name="Open stub")).to_be_visible()
        expect(detail.get_by_role("region", name="HTTP response")).to_contain_text("Tea")
        expect(detail.get_by_role("button", name="Copy body")).to_be_visible()
        detail.get_by_label("Close request").click()
        page.get_by_label("Search log").fill("never-matched-path-xyz")
        expect(page.get_by_text("No requests match this filter.")).to_be_visible()
        page.get_by_label("Search log").fill("/lab/products")
        expect(table).to_be_visible()

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_visual_rules(self):
        page = self.page
        page.goto(f"{self.ui}/project/{self.lab}/rest/stubs/create")
        page.get_by_label("Stub name", exact=True).fill("Visual match")
        page.get_by_role("button", name="Add description").click()
        page.get_by_label("Stub description").fill("Preview for test traffic")
        page.get_by_label("Request path", exact=True).fill("/visual")
        page.get_by_role("button", name="Query param", exact=True).click()
        page.get_by_label("Query param 1 name").fill("mode")
        page.get_by_label("Query param 1 value").fill("skip")
        page.get_by_label("Negate Query param 1").check()
        page.get_by_role("button", name="Header", exact=True).click()
        page.get_by_label("Header 1 name", exact=True).fill("X-Token")
        page.get_by_label("Header 1 operator", exact=True).select_option("contains")
        page.get_by_label("Header 1 value", exact=True).fill("test")
        page.get_by_role("button", name="Response header", exact=True).click()
        page.get_by_label("Response header 1 name").fill("X-Region")
        page.get_by_label("Response header 1 value 1", exact=True).fill("west")
        page.get_by_label("Enable dynamic response templating").check()
        page.get_by_label("Response body", exact=True).fill('{"mode":"{{request.query.mode}}"}')
        with page.expect_response(lambda r: r.url == self.url + "/stub" and r.request.method == "POST") as result:
            page.get_by_role("button", name="Create stub").click()
        self.assertTrue(result.value.ok, result.value.text())
        page.wait_for_url("**/rest/stubs/" + str(result.value.json()["id"]))
        page.reload()
        expect(page.get_by_label("Negate Query param 1")).to_be_checked()
        expect(page.get_by_label("Stub description")).to_have_value("Preview for test traffic")
        expect(page.locator(".stub-row__link[data-status=active]")).to_be_in_viewport()
        expect(page.get_by_label("Response headers", exact=True)).to_be_hidden()
        expect(page.get_by_label("Response header 1 value 1", exact=True)).to_have_value("west")
        url = self.mock + "/visual?mode="
        self.assertEqual(page.request.get(url + "ok").status, 404)
        headers = {"X-Token":"test-example"}
        self.assertEqual(page.request.get(url + "skip", headers=headers).status, 404)
        reply = page.request.get(url + "ok", headers=headers)
        self.assertEqual(reply.headers["x-region"], "west")
        self.assertEqual(reply.json(), {"mode":"ok"})

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_stub_footer(self):
        self.open_editor()
        page = self.page
        page.get_by_role("button", name="Clone", exact=True).click()
        page.get_by_label("Request path", exact=True).fill("/lab/copy")
        with page.expect_response(lambda r: r.url == self.url + "/stub" and r.request.method == "POST") as created:
            page.get_by_role("button", name="Save clone").click()
        self.assertTrue(created.value.ok, created.value.text())
        stub = created.value.json()
        self.assertEqual(stub["request_conditions"]["dataSource"]["name"], "products")
        page.wait_for_url("**/stubs/" + str(stub["id"]))
        page.once("dialog", lambda dialog: dialog.accept())
        page.get_by_role("button", name="Delete", exact=True).click()
        page.wait_for_url(lambda url: not url.endswith("/" + str(stub["id"])))
        self.assertEqual(page.request.get(self.mock + "/lab/copy").status, 404)
        self.assertEqual(page.request.get(self.mock + "/lab/products").status, 200)
        page.get_by_role("link", name="Add stub", exact=True).click()
        expect(page.get_by_role("region", name="New REST stub")).to_be_visible()
        page.get_by_label("Stub name", exact=True).fill("Keep my draft")
        page.get_by_role("button", name="Request log", exact=True).click()
        page.get_by_role("button", name="Back to stub").click()
        expect(page.get_by_label("Stub name", exact=True)).to_have_value("Keep my draft")

    def test_workspace_operation(self):
        self.open_editor()
        page = self.page
        page.get_by_role("button", name="Tree view").click()
        page.get_by_role("button", name="Edit operation GET /lab/products").click()
        document = page.get_by_label("OpenAPI document", exact=True)
        expect(document).to_be_focused()
        page.wait_for_function("() => window.getSelection().toString() === 'get'")
        expect(page.get_by_role("button", name="Save document")).to_be_disabled()

    def test_stub_landing(self):
        page = self.page
        stubs = page.request.get(self.url + "/stub", headers=self.auth).json()
        path = f"{self.ui}/project/{self.lab}/rest/stubs"
        page.goto(path)
        expect(page).to_have_url(path + "/" + str(stubs[0]["id"]))
        expect(page.get_by_label("Stub name", exact=True)).to_have_value(stubs[0]["name"])
        expect(page.locator(".stub-row__link").first).to_have_attribute("data-status", "active")
        expect(page.get_by_role("button", name="Copy base URL")).to_be_visible()
        expect(page.get_by_role("link", name="Documentation for Editing stubs")).to_have_attribute("href", "/about/editor")
        page.go_back()
        expect(page).to_have_url(self.ui + "/projects")
        page.goto(path + "/" + str(stubs[-1]["id"]))
        expect(page.get_by_label("Stub name", exact=True)).to_have_value(stubs[-1]["name"])
        page.get_by_role("button", name="Tools", exact=True).click()
        page.get_by_role("link", name="Manage endpoints").click()
        expect(page.get_by_role("button", name="Delete all HTTP stubs")).to_be_visible()
        page.locator(".stub-row__link").last.click()
        expect(page).to_have_url(path + "/" + str(stubs[-1]["id"]))
        expect(page.get_by_label("Stub name", exact=True)).to_have_value(stubs[-1]["name"])

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_empty_stub_landing(self):
        page = self.page
        project = page.request.post(self.base + "/projects", headers=self.auth,
                                    data={"name": "empty-" + uuid.uuid4().hex}).json()["id"]
        path = f"{self.ui}/project/{project}/rest/stubs"
        endpoint = f"{self.base}/projects/{project}/stub"
        page.route(endpoint, lambda route: route.fulfill(status=503, body="Unavailable"), times=1)
        page.goto(path)
        expect(page.get_by_text("Could not load stubs")).to_be_visible()
        expect(page.get_by_text("No request stubs yet")).to_have_count(0)
        page.get_by_role("button", name="Try again").click()
        for width in (1360, 590, 390):
            page.set_viewport_size({"width": width, "height": 686})
            expect(page.get_by_role("heading", name="No request stubs yet")).to_be_in_viewport()
            expect(page.get_by_role("link", name="Documentation", exact=True)).to_have_attribute("href", "/about/stubs")
            expect(page.get_by_role("link", name="New stub")).to_be_in_viewport()
            expect(page.get_by_role("button", name="Save", exact=True)).to_have_count(0)
            self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
        page.get_by_role("link", name="New stub").click()
        expect(page).to_have_url(path + "/create")
        expect(page.get_by_label("Stub name", exact=True)).to_have_value("")
        page.go_back()
        page.set_viewport_size({"width": 1360, "height": 800})
        expect(page.get_by_role("heading", name="No request stubs yet")).to_be_visible()
        created = page.request.post(endpoint, headers=self.auth, data={
            "method":"GET", "name":"First", "path":"/first", "type":"text", "response_body":"Hello",
            "response_status":200, "response_headers":"{}", "query_params":"{}", "response_sequence":"[]"})
        self.assertTrue(created.ok, created.text())
        page.get_by_role("button", name="Refresh stubs").click()
        expect(page).to_have_url(path + "/" + str(created.json()["id"]))
        expect(page.get_by_label("Stub name", exact=True)).to_have_value("First")

    def test_home_page(self):
        page = self.page
        page.goto(self.ui + "/")
        home = page.get_by_role("article")
        hero = home.locator("header")
        expect(hero.get_by_role("link", name="Открыть проекты")).to_have_attribute("href", "/projects")
        expect(home.get_by_role("link", name="Открыть песочницу")).to_have_attribute(
            "href", self.api + "/sandboxes")
        page.get_by_role("button", name="Sign Out").click()
        expect(page.get_by_role("button", name="Sign In", exact=True)).to_be_visible()
        expect(hero.get_by_role("link", name="Открыть песочницу")).to_have_attribute(
            "href", self.api + "/sandboxes")
        expect(home.get_by_role("link", name="Создать проект")).to_have_attribute("href", "/projects")
        compare = hero.get_by_role("link", name="Сравнить с WireMock")
        expect(compare).to_have_attribute("href", "/about/comparison")
        preview = home.get_by_role("region", name="Пример ответа API")
        preview.get_by_role("button", name="503 Unavailable").click()
        preview.get_by_role("button", name="Запустить").click()
        expect(preview.locator("pre")).to_contain_text("service_unavailable")
        for width in (1360, 900, 590, 390, 320):
            with self.subTest(width=width):
                page.set_viewport_size({"width": width, "height": 740})
                expect(compare).to_be_in_viewport()
                self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
                self.assertTrue(preview.locator("pre").evaluate("el => el.scrollWidth <= el.clientWidth"))
        compare.click()
        expect(page).to_have_url(self.ui + "/about/comparison")
        expect(page.locator(".product-choices h3")).to_have_text(["WireMock OSS", "WireMock Cloud", "SuperMock"])
        page.go_back()
        expect(compare).to_be_visible()
        guides = home.locator("section a[href^='/about/']").evaluate_all("els => els.map(a => a.href)")
        self.assertEqual(len(guides), 6)
        for url in guides:
            with self.subTest(guide=url):
                page.goto(url)
                expect(page).to_have_url(url)
                expect(page.locator(".guide-body h1")).to_be_visible()
                if "#" in url:
                    expect(page.locator("#" + url.split("#")[1])).to_be_in_viewport()

    def test_documentation(self):
        page = self.page
        page.goto(self.ui + "/about/stubs#scenarios")
        expect(page).to_have_url(self.ui + "/about/scenarios")
        article = page.get_by_role("article")
        expect(article.get_by_role("heading", level=1)).to_have_text("Именованные сценарии")
        index = page.get_by_role("navigation", name="Разделы документации")
        links = index.get_by_role("link")
        self.assertGreaterEqual(links.count(), 33)
        pages = links.evaluate_all("els => els.map(e => [e.href, e.textContent])")
        self.assertEqual(len(set(href for href, _ in pages)), len(pages))
        for href, title in pages:
            with self.subTest(topic=href):
                index.get_by_role("link", name=title, exact=True).click()
                expect(page).to_have_url(href)
                if href == self.ui + "/about/comparison":
                    expect(article.locator(".product-eyebrow")).to_have_text(title)
                    expect(article.get_by_role("heading", level=1)).to_contain_text("Один стенд")
                    expect(article.get_by_role("navigation", name="На этой странице")).to_be_visible()
                    page.go_back()
                    expect(index).to_be_visible()
                    continue
                expect(article.get_by_role("heading", level=1)).to_have_text(title)
                expect(index.locator('[aria-current="page"]')).to_have_text(title)
                self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
                self.assertTrue(page.locator(".guide-toc a").evaluate_all(
                    "els => els.length >= 2 && els.every(a => document.getElementById(a.hash.slice(1)))"))
        page.keyboard.press("Control+k")
        search = page.get_by_role("searchbox", name="Поиск по документации")
        search.fill("required state")
        search.press("Enter")
        expect(page).to_have_url(self.ui + "/about/scenarios")
        page.get_by_role("navigation", name="На этой странице").get_by_text("Настройте переход в Paid").click()
        expect(page).to_have_url(self.ui + "/about/scenarios#configure")
        expect(page.locator("#configure")).to_be_in_viewport()
        page.context.grant_permissions(["clipboard-read", "clipboard-write"])
        article.get_by_role("button", name="Копировать").first.click()
        copied = page.evaluate("navigator.clipboard.readText()")
        self.assertEqual(json.loads(copied)["scenario"]["newState"], "Paid")
        page.get_by_role("link", name="API", exact=True).click()
        page.get_by_label("Фильтр операций").fill("GET scenarios")
        expect(page.locator(".api-directory li").first).to_contain_text("/scenarios")
        page.set_viewport_size({"width": 390, "height": 686})
        expect(index).to_be_hidden()
        page.get_by_role("button", name="Темы").click()
        index.get_by_role("link", name="Динамическое состояние").click()
        expect(article.get_by_role("heading", level=1)).to_have_text("Динамическое состояние")
        expect(index).to_be_hidden()
        self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
        page.reload()
        expect(article.get_by_role("heading", level=1)).to_have_text("Динамическое состояние")

    def test_comparison_guide(self):
        page = self.page
        url = self.ui + "/about/comparison"
        page.goto(url)
        article = page.get_by_role("article")
        expect(article.get_by_role("link", name="Открыть песочницу")).to_have_attribute(
            "href", self.api + "/sandboxes")
        page.set_viewport_size({"width": 390, "height": 740})
        article.get_by_role("region", name="CI", exact=True).get_by_role("button", name="Сбросить").click()
        article.get_by_role("region", name="QA", exact=True).get_by_role("button", name="Подтвердить").click()
        expect(article.locator("output")).to_have_text(["confirmed", "pending"])
        article.get_by_role("link", name="Сравнить решения").click()
        expect(page.locator("#compare")).to_be_in_viewport()
        expect(article.locator(".product-choices h3")).to_have_text(["WireMock OSS", "WireMock Cloud", "SuperMock"])
        nav = article.get_by_role("navigation", name="Категории сравнения")
        categories = nav.get_by_role("link")
        expect(categories).to_have_count(6)
        total = 0
        for category in categories.all():
            page.set_viewport_size({"width": 1360, "height": 760})
            category.click()
            table = article.get_by_role("table", name=category.inner_text(), exact=True)
            expect(table).to_be_visible()
            expect(nav.locator("[aria-current]")).to_have_text(category.inner_text())
            expect(table.get_by_role("columnheader")).to_have_text(
                ["Возможность", "WireMock OSS", "WireMock Cloud", "SuperMock"])
            external_links = article.locator("a[href]").evaluate_all(
                "els => els.filter(a => a.origin !== location.origin).map(a => a.href)")
            self.assertEqual(set(external_links) - {self.api + "/sandboxes"}, set())
            links = table.locator("tbody th a")
            total += links.count()
            self.assertTrue(links.evaluate_all("els => els.every(a => a.pathname.startsWith('/about/'))"))
            for width in (1360, 1120, 900, 590, 390, 320):
                with self.subTest(width=width):
                    page.set_viewport_size({"width": width, "height": 760})
                    self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
                    self.assertEqual(article.locator("table, th, td").evaluate_all("""els => els
                        .filter(e => !e.closest('thead') && e.scrollWidth > e.clientWidth + 1)
                        .map(e => [e.innerText, e.clientWidth, e.scrollWidth])"""), [])
                    labels = article.locator("tbody tr").first.locator("td span")
                    if width <= 590:
                        expect(labels.first).to_be_visible()
                        expect(labels).to_have_text(["WireMock OSS", "WireMock Cloud", "SuperMock"])
                    elif width >= 1120:
                        expect(labels.first).to_be_hidden()
        self.assertEqual(total, 26)
        page.set_viewport_size({"width": 390, "height": 740})
        nav.get_by_text("Состояние и данные").click()
        expect(page).to_have_url(url + "#state")
        expect(page.locator("#state")).to_be_in_viewport()
        page.reload()
        expect(page.locator("#state")).to_be_in_viewport()
        article.get_by_role("link", name="Состояние по ключу").click()
        expect(page).to_have_url(self.ui + "/about/variables#sessions")
        expect(page.locator("#sessions")).to_be_in_viewport()

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_scenario_guide_example(self):
        page = self.page
        page.goto(self.ui + "/about/scenarios#configure")
        transition = json.loads(page.locator("article pre code").first.inner_text())
        project = page.request.post(self.base + "/projects", headers=self.auth,
                                    data={"name": "docs-" + uuid.uuid4().hex}).json()["id"]
        url = f"{self.base}/projects/{project}/stub"
        for method, status, body, conditions in [
            ("GET", 200, "pending", {"scenario": {"name":"Checkout", "requiredState":"Started"}}),
            ("POST", 201, "ok", transition),
            ("GET", 200, "paid", {"scenario": {"name":"Checkout", "requiredState":"Paid"}}),
        ]:
            saved = page.request.post(url, headers=self.auth, data={
                "method":method, "name":body, "path":"/checkout", "type":"text", "response_body":body,
                "request_conditions":conditions, "response_status":status, "response_headers":"{}",
                "query_params":"{}", "response_sequence":"[]"})
            self.assertTrue(saved.ok, saved.text())
        checkout = f"{self.api}/projects/{project}/checkout"
        self.assertEqual(page.request.get(checkout).text(), "pending")
        self.assertEqual(page.request.post(checkout).status, 201)
        self.assertEqual(page.request.get(checkout).text(), "paid")

    def test_journal_options(self):
        page = self.page
        self.assertEqual(page.request.get(self.mock + "/lab/products").status, 200)
        self.open_editor()
        page.get_by_role("button", name="Request log", exact=True).click()
        expect(page.get_by_role("table", name="Recorded traffic")).to_be_visible()
        page.get_by_text("Advanced filters and recording", exact=True).click()
        page.get_by_text("Choose request fields to record", exact=True).click()
        page.get_by_role("combobox", name="Recorded client IP match").select_option("matches")
        page.get_by_role("combobox", name="Recorded URL match").select_option("urlPathTemplate")
        fields = page.locator("#request-log .journal-field")
        expect(fields).to_have_count(27)
        for width in (1360, 590, 390):
            page.set_viewport_size({"width": width, "height": 686})
            with self.subTest(width=width):
                page.locator(".journal-filters").evaluate("el => el.scrollIntoView({block:'start'})")
                self.assertTrue(page.evaluate("() => scrollY === 0 && document.documentElement.scrollHeight <= innerHeight"))
                self.assertEqual(fields.evaluate_all("""rows => rows.filter((row, i) => {
                    const control = row.querySelector('input, select, textarea')
                    const hint = row.querySelector('small')
                    return !hint.innerText.trim() || !hint.offsetHeight ||
                        control.getAttribute('aria-describedby') !== hint.id ||
                        control.labels[0] !== row.querySelector('label') ||
                        row.scrollWidth > row.clientWidth + 1 ||
                        (i && rows[i-1].getBoundingClientRect().bottom > row.getBoundingClientRect().top)
                }).map(row => row.innerText)"""), [])
                self.assertTrue(page.locator(".endpoint-section:visible").evaluate("e => e.scrollWidth <= e.clientWidth + 1"))

    def test_project_navigation(self):
        page = self.page
        self.open_editor()
        rail = page.get_by_role("navigation", name="Project sections")
        items = rail.get_by_role("button")
        labels = rail.locator("span")
        expect(items).to_have_count(8)
        expect(labels.first).to_be_hidden()
        expect(items.first).to_have_attribute("aria-pressed", "true")
        layout = page.locator(".stub-editor-layout")
        original = layout.bounding_box()
        items.first.hover()
        expect(labels).to_have_text(["Stubs", "Request log", "Chaos", "Settings", "OpenAPI",
                                     "Version history", "Scenarios", "Tools"])
        expect(labels.last).to_be_visible()
        self.assertEqual(layout.bounding_box(), original)
        self.assertTrue(items.evaluate_all("""buttons => buttons.every((button, i) =>
            button.scrollWidth <= button.clientWidth + 1 &&
            (!i || (button.offsetTop - buttons[i-1].offsetTop <= 64)))"""))
        items.nth(1).click()
        expect(labels.last).to_be_hidden()
        expect(items.nth(1)).to_have_attribute("aria-pressed", "true")
        page.mouse.move(380, 180)
        page.keyboard.press("Tab")
        expect(items.nth(2)).to_be_focused()
        expect(labels.first).to_be_visible()
        page.keyboard.press("Escape")
        expect(labels.first).to_be_hidden()
        page.keyboard.press("Enter")
        expect(items.nth(2)).to_have_attribute("aria-pressed", "true")
        page.set_viewport_size({"width": 590, "height": 350})
        items.last.click()
        expect(page.get_by_text("Record traffic", exact=True)).to_be_visible()
        items.first.click()
        expect(page.get_by_role("region", name="Edit response")).to_be_visible()

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_dynamic_state_guide(self):
        page = self.page
        self.open_editor()
        page.locator("details.request-conditions > summary").click()
        help_link = page.get_by_role("link", name="Documentation for Dynamic state")
        expect(help_link).to_have_attribute("href", "/about/variables")
        page.get_by_role("button", name="Settings", exact=True).click()
        expect(help_link).to_have_attribute("href", "/about/variables")
        page.goto(self.ui + "/about/variables#sessions")

        def snippet(anchor):
            return page.locator(f'article section[aria-labelledby="{anchor}"] pre code').inner_text()

        client = page.request
        project = client.post(self.base + "/projects", headers=self.auth,
                              data={"name": "docs-" + uuid.uuid4().hex}).json()["id"]
        path = "/orders/{id}"
        for anchor, method, route, body in [
            ("shared", "POST", "/shared/{id}", "confirmed"),
            ("shared-read", "GET", "/shared/{id}", "{{state request.path.id context='demo.orders'}}"),
            ("write", "POST", path, "{{newStatus}}"),
            ("read", "GET", path, snippet("template")),
            ("delete", "DELETE", path, "pending"),
            ("match", "GET", path + "/receipt", "receipt"),
        ]:
            saved = client.post(f"{self.base}/projects/{project}/stub", headers=self.auth, data={
                "method": method, "name": anchor, "path": route, "type": "text" if anchor == "match" else "template",
                "response_body": body, "response_status": 200,
                "request_conditions": {} if anchor == "shared-read" else json.loads(snippet(anchor)),
                "response_headers": "{}", "query_params": "{}", "response_sequence": "[]"})
            self.assertTrue(saved.ok, saved.text())

        order = f"{self.api}/projects/{project}/orders/42"
        alice, bob = {"X-Session": "alice"}, {"X-Session": "bob"}
        shared = f"{self.api}/projects/{project}/shared/42"
        self.assertEqual(client.post(shared, headers=alice).text(), "confirmed")
        self.assertEqual(client.get(shared, headers=bob).text(), "confirmed")
        self.assertEqual(client.get(f"{self.api}/projects/{project}/shared/43", headers=bob).text(), "")
        self.assertEqual(client.post(order, data="confirmed").status, 404)
        self.assertEqual(client.post(order, headers=alice, data="confirmed").text(), "confirmed")
        self.assertEqual(client.get(order, headers=bob).text(), "pending")
        self.assertEqual(client.post(order, headers=bob, data="shipped").text(), "shipped")
        self.assertEqual(client.get(order, headers=alice).text(), "confirmed")
        self.assertEqual(client.get(order + "/receipt", headers=alice).text(), "receipt")
        self.assertEqual(client.get(order + "/receipt", headers=bob).status, 404)
        self.assertEqual(client.delete(order, headers=alice).text(), "pending")
        self.assertEqual(client.get(order, headers=alice).text(), "pending")
        self.assertEqual(client.get(order + "/receipt", headers=alice).status, 404)
        self.assertEqual(client.get(order, headers=bob).text(), "shipped")

    def test_tool_navigation(self):
        page = self.page
        for width in (1360, 390):
            page.set_viewport_size({"width": width, "height": 900})
            for path, names in [
                ("/projects", ["New environment", "Import project", "Template library", "My access"]),
                ("/project/" + self.lab, ["Signing & JWT"]),
                ("/project/" + self.lab + "/rest/stubs", ["WireMock mappings", "Import jobs", "Replace mappings", "HTTP history"]),
            ]:
                page.goto(self.ui + path)
                if path.endswith("/rest/stubs"):
                    page.get_by_role("button", name="Tools", exact=True).click()
                for name in names:
                    with self.subTest(width=width, tool=name):
                        dialog = self.tool(name)
                        expect(dialog.locator("input,select,button").last).to_be_attached()
                        self.assertTrue(dialog.evaluate("d => d.scrollWidth <= d.clientWidth + 1"), name)
                        self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
                        page.keyboard.press("Escape")
                        expect(dialog).to_be_hidden()
            page.goto(self.ui + "/project/" + self.lab)
            page.get_by_role("button", name="gRPC stubs").click()
            files = self.tool("Protobuf files")
            with page.expect_download() as saved:
                files.get_by_text("Download project descriptor set").click()
            self.assertGreater(saved.value.path().stat().st_size, 0)
            page.keyboard.press("Escape")

    @unittest.skipUnless(os.getenv("SUPERMOCK_E2E_DEMO_WRITE") == "1", "requires a disposable demo")
    def test_mutations(self):
        page = self.page
        key = uuid.uuid4().hex[:8]
        def close():
            page.keyboard.press("Escape")
            expect(page.get_by_role("dialog")).to_have_count(0)

        self.assertEqual(page.request.post(self.mock + "/lab/checkout").status, 201)
        self.assertEqual(page.request.delete(self.mock + "/lab/checkout").status, 200)
        project = self.tool("New environment")
        project.get_by_label("Profile name").fill(key)
        project.get_by_label("Service key").fill("shop")
        project.get_by_label("Service name").fill("Shop")
        project.get_by_text("Create environment").click()
        expect(project.get_by_role("link")).to_be_visible()
        close()
        rule = {"name":"Test mapping","request":{"method":"GET","urlPath":"/sample"},"response":{"status":200,"body":"Ready"}}
        def upload(locator, value):
            locator.set_input_files({"name":"bundle.json","mimeType":"application/json","buffer":json.dumps(value).encode()})

        library = self.tool("Template library")
        upload(library.get_by_label("Template file"), {"name":"Shop","type":"Unstructured","slug":"shop-"+key,"mappings":[rule]})
        library.get_by_text("Preview changes").click()
        page.once("dialog", lambda d: d.accept())
        library.get_by_text("Publish changes").click()
        expect(library.get_by_text("Catalogue updated.")).to_be_visible()
        close()

        create = self.tool("Import project")
        create.get_by_label("New project name").fill("Import "+key)
        upload(create.get_by_label("WireMock export or ZIP"), {"mappings":[rule]})
        create.get_by_text("Create from file").click()
        create.get_by_role("link").click()
        expect(page.get_by_role("heading",name="Import "+key)).to_be_visible()
        pid = page.url.split("/")[-1]
        signing = self.tool("Signing & JWT")
        signing.get_by_label("New HMAC secret").fill(uuid.uuid4().hex)
        signing.get_by_text("Save signing settings").click()
        expect(signing.get_by_text("HMAC secret configured")).to_be_visible()
        signing.get_by_text("Load public key").click()
        expect(signing.get_by_text("RS256 key ID",exact=False)).to_be_visible()
        close()
        page.get_by_role("link", name="Endpoints", exact=True).click()
        endpoint = self.api + "/projects/" + pid + "/sample"
        self.assertEqual(page.request.get(endpoint).text(), "Ready")
        page.get_by_role("button", name="Tools", exact=True).click()
        journal = self.tool("HTTP history")
        journal.get_by_label("Exact URL path").fill("/sample")
        journal.get_by_text("Count matches").click()
        expect(journal.get_by_role("status")).to_contain_text("1 matches")
        close()
        manager = self.tool("WireMock mappings")
        manager.get_by_text("List mappings").click()
        manager.get_by_text("Edit Test mapping").click()
        manager.get_by_label("Text response").fill("Edited")
        page.once("dialog",lambda d:d.accept())
        manager.get_by_text("Save mapping").click()
        expect(manager.get_by_text("Mappings updated.")).to_be_visible()
        self.assertEqual(page.request.get(endpoint).text(), "Edited")
        close()
        replace = self.tool("Replace mappings")
        replace.get_by_text("Read current version").click()
        expect(replace.get_by_text("Download current mappings")).to_be_visible()
        upload(replace.get_by_label("WireMock export or ZIP"), {"mappings":[rule]})
        page.once("dialog",lambda d:d.accept())
        replace.get_by_text("Replace all mappings").click()
        expect(replace.get_by_text("Project mappings replaced.")).to_be_visible()
        self.assertEqual(page.request.get(endpoint).text(), "Ready")
        close()
        job = self.tool("Import jobs")
        rule["name"]="Async"
        rule["request"]["urlPath"]="/async"
        upload(job.get_by_label("Source file"), {"mappings":[rule]})
        job.get_by_text("Start import").click()
        expect(job.get_by_text("1 mappings imported.")).to_be_visible(timeout=12000)
        self.assertEqual(page.request.get(self.api + "/projects/" + pid + "/async").text(), "Ready")


if __name__ == "__main__":
    unittest.main()
