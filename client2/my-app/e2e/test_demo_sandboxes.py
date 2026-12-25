"""Browser checks for the seeded demo. Use the same settings as test_rest_workflow.py."""
import os
import unittest

from playwright.sync_api import expect, sync_playwright


@unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_UI"), "set SUPERMOCK_E2E_UI for the demo")
class DemoSandboxes(unittest.TestCase):
    def setUp(self):
        self.ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        playwright = sync_playwright().start()
        self.addCleanup(playwright.stop)
        browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
        self.addCleanup(browser.close)
        self.page = browser.new_page()

    def test_public_examples(self):
        page = self.page
        page.goto(self.ui + "/login")
        page.get_by_role("link", name="Try public API sandboxes").click()
        expect(page.get_by_role("heading", name="Try a mock API")).to_be_visible()
        expect(page.get_by_role("option")).to_have_count(15)
        for provider, marker in [("github", "octocat"), ("anthropic", "local-claude")]:
            page.get_by_label("API sandbox").select_option(provider)
            page.get_by_role("button", name="Send request").click()
            expect(page.get_by_role("status")).to_have_text("HTTP 200")
            expect(page.locator("pre")).to_contain_text(marker)
        page.set_viewport_size({"width": 360, "height": 780})
        self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_DEMO_ID"), "set the seeded demo project ID")
    def test_project_tools(self):
        page = self.page
        project = int(os.environ["SUPERMOCK_E2E_DEMO_ID"])
        page.goto(f"{self.ui}/login?redirect=/project/{project}/rest/stubs")
        page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
        page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
        page.get_by_role("button", name="Sign in", exact=True).click()
        expect(page.get_by_role("heading", name="SuperMock Demo")).to_be_visible(timeout=15000)
        page.get_by_role("button", name="Tools", exact=True).click()
        page.get_by_role("button", name="AI assistant").click()
        expect(page.get_by_label("Instructions", exact=True)).to_be_visible()
        page.get_by_label("Draft type").select_option("collection")
        expect(page.get_by_role("button", name="Generate draft")).to_be_disabled()
        page.get_by_role("button", name="Cancel", exact=True).click()
        expect(page.get_by_role("heading", name="Draft with AI")).to_have_count(0)


if __name__ == "__main__":
    unittest.main()
