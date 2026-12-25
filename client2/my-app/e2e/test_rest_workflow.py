"""Run against a disposable SuperMock stack with the indicated E2E settings."""
import base64
import json
import os
import re
import shlex
import shutil
import tempfile
import subprocess
import time
import unittest
import uuid
import zipfile
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime
from http.client import RemoteDisconnected
from pathlib import Path
from urllib.request import Request, urlopen
from urllib.parse import urlsplit
from urllib.error import HTTPError

from playwright.sync_api import expect, sync_playwright


class RestWorkflow(unittest.TestCase):
    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_MOCK_JWT"), "requires configured credential encryption")
    def test_project_mock_tokens(self):
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        root = api + "/api/v1"
        with sync_playwright() as playwright:
            client = playwright.request.new_context()
            try:
                login = client.post(root + "/login", data={"user": os.environ["SUPERMOCK_E2E_USER"],
                                                           "pwd": os.environ["SUPERMOCK_E2E_PASSWORD"]})
                auth = {"Authorization": "Bearer " + login.json()["accessToken"]}
                project = client.post(root + "/projects", headers=auth, data={"name": "tokens-" + uuid.uuid4().hex}).json()["id"]
                base = f"{root}/projects/{project}"
                settings = base + "/jwt-settings"
                self.assertEqual(client.get(settings).status, 401)
                for name, body in [("token", "{{{jwt alg='RS256' sub=request.query.user maxAge='5 minutes'}}}"),
                                   ("keys", "{{{jwks}}}"),
                                   ("profile", "{{val (split request.headers.Authorization.first '.') assign='parts'}}"
                                               "{{parseJson (base64 parts.1 urlSafe=true decode=true) 'claims'}}{{claims.sub}}")]:
                    stub = {"name": name, "method": "GET", "type": "template", "path": "/" + name, "response_body": body}
                    self.assertTrue(client.post(base + "/stub", headers=auth, data=stub).ok)
                mock = f"{api}/projects/{project}"
                token = client.get(mock + "/token?user=reader").text()
                header, claims, _ = token.split(".")
                decode = lambda s: json.loads(base64.urlsafe_b64decode(s + "=" * (-len(s) % 4)))
                self.assertEqual(decode(claims)["sub"], "reader")
                echoed = client.get(mock + "/profile", headers={"Authorization": "Bearer " + token})
                self.assertEqual(echoed.status, 200)
                self.assertEqual(echoed.text(), "reader")
                jwk = client.get(mock + "/keys").json()["keys"][0]
                self.assertEqual(decode(header)["kid"], jwk["kid"])
                info = client.get(settings, headers=auth)
                self.assertEqual(info.status, 200)
                self.assertEqual(info.json()["rs256PublicKeyId"], jwk["kid"])
                self.assertNotIn("hs256Secret", info.json())
                secret = client.get(settings + "?includeSecret=true", headers=auth)
                self.assertEqual(secret.headers["cache-control"], "no-store")
                self.assertTrue(secret.json().get("hs256Secret"))
                self.assertEqual(client.get(settings, headers={"Authorization": "Bearer " + token}).status, 401)
            finally:
                client.dispose()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_OIDC_SPKI"), "requires the disposable OIDC fixture")
    def test_oidc_login(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        root = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"),
                args=["--ignore-certificate-errors-spki-list=" + os.environ["SUPERMOCK_E2E_OIDC_SPKI"]])
            try:
                page = browser.new_page()
                admin = page.request.post(root + "/login", data={
                    "user": os.environ["SUPERMOCK_E2E_USER"], "pwd": os.environ["SUPERMOCK_E2E_PASSWORD"]})
                headers = {"Authorization": "Bearer " + admin.json()["accessToken"]}
                name = "linked-" + uuid.uuid4().hex
                account = page.request.post(root + "/users", headers=headers, data={"username": name, "password": uuid.uuid4().hex})
                self.assertEqual(account.status, 201)
                user_id = str(account.json()["id"])
                link_url = root + "/users/" + user_id + "/oidc"
                page.goto(ui + "/login?redirect=/projects")
                sso = page.get_by_role("button", name="Sign in with SSO")
                sso.click()
                expect(page.get_by_role("alert")).to_contain_text("not linked")
                self.assertEqual(page.url, ui + "/login")
                self.assertIsNone(page.evaluate("localStorage.getItem('auth-token')"))
                operator = browser.new_context().new_page()
                operator.goto(ui + "/login?redirect=/projects")
                operator.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                operator.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                operator.get_by_role("button", name="Sign in", exact=True).click()
                operator.get_by_role("button", name="Users", exact=True).click()
                operator.get_by_label("Username or shared email contains").fill(name)
                operator.get_by_role("button", name="Find users", exact=True).click()
                operator.get_by_role("button", name="Manage SSO for " + name).click()
                operator.get_by_label("OIDC issuer").fill("https://127.0.0.1:58443")
                operator.get_by_label("OIDC subject").fill("test-subject")
                operator.once("dialog", lambda dialog: dialog.accept())
                with operator.expect_response(lambda r: r.url == link_url and r.request.method == "PUT") as linked:
                    operator.get_by_role("button", name="Link SSO", exact=True).click()
                self.assertEqual(linked.value.status, 200, linked.value.text())
                expect(operator.get_by_text("Subject · test-subject")).to_be_visible()
                project = page.request.post(root + "/projects", headers=headers, data={"name": name}).json()["id"]
                project_url = root + "/projects/" + str(project)
                source_name = "stock-" + uuid.uuid4().hex
                source = page.request.post(project_url + "/csv-sources/" + source_name, headers=headers,
                                           data={"contents": "item\ntea"})
                self.assertEqual(source.status, 201, source.text())
                sources = root + "/data-sources"
                entry = next(row for row in page.request.get(sources, headers=headers).json() if row["name"] == source_name)
                item = sources + "/" + str(entry["id"])
                grant = item + "/roles/user/" + user_id
                self.assertEqual(page.request.put(grant, headers=headers, data={"role": "viewer"}).status, 204)
                page.goto(ui + "/login?redirect=/projects")
                sso.click()
                expect(page).to_have_url(ui + "/projects")
                expect(page.get_by_role("link", name="My profile")).to_contain_text(name)
                expect(page.get_by_role("button", name="Users", exact=True)).to_have_count(0)
                self.assertIsNone(page.evaluate("sessionStorage.getItem('supermock:oidc')"))
                page.reload()
                expect(page.get_by_role("link", name="My profile")).to_contain_text(name)
                member = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                self.assertEqual(page.request.get(project_url, headers=member).status, 403)
                self.check_oidc_portal(browser, operator, ui, project, project_url, headers, user_id)
                issued = page.request.post(root + "/users/self/regenerate-api-token", headers=member, data={})
                self.assertEqual(issued.status, 200)
                self.assertTrue(issued.json()["linked"])
                automation = {"Authorization": "Token " + issued.json()["apiToken"]}
                self.assertEqual(page.request.get(item, headers=automation).text(), "item\ntea")
                self.assertEqual(page.request.get(item, headers=member).text(), "item\ntea")
                self.assertEqual(page.request.put(item, headers=member, data={"name": "denied"}).status, 403)
                self.assertEqual(page.request.delete(grant, headers=headers).status, 204)
                self.assertEqual(page.request.get(sources, headers=member).json(), [])
                operator.once("dialog", lambda dialog: dialog.accept())
                with operator.expect_response(lambda r: r.url.startswith(link_url + "?id=") and r.request.method == "DELETE") as revoked:
                    operator.get_by_role("button", name="Unlink SSO", exact=True).click()
                self.assertEqual(revoked.value.status, 204)
                self.assertEqual(page.request.get(sources, headers=automation).status, 401)
                expect(operator.get_by_label("OIDC subject")).to_be_visible()
                self.check_mock_auth_ui(operator, ui, project, project_url, headers)
                operator.get_by_role("link", name="My profile").click()
                workspace = operator.get_by_label("Workspace name")
                original = workspace.input_value()
                workspace.fill(name)
                operator.get_by_role("button", name="Rename workspace").click()
                expect(operator.get_by_text("Workspace renamed.")).to_be_visible()
                operator.reload()
                expect(workspace).to_have_value(name)
                workspace.fill(original)
                operator.get_by_role("button", name="Rename workspace").click()
                expect(operator.get_by_text("Workspace renamed.")).to_be_visible()
                page.reload()
                expect(page.get_by_label("Username", exact=True)).to_be_visible()
                self.assertIsNone(page.evaluate("localStorage.getItem('auth-token')"))
            finally:
                browser.close()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_MULTI_USER"), "requires database-backed authentication")
    def test_workspace_invitations(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                admin = browser.new_page()
                admin.goto(f"{ui}/login?redirect=/projects")
                admin.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                admin.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                admin.get_by_role("button", name="Sign in", exact=True).click()
                admin.get_by_role("button", name="Users", exact=True).click()
                admin.get_by_role("button", name="Invite members").click()
                username, password = "invited-" + uuid.uuid4().hex, uuid.uuid4().hex
                address = username + "@example.org"
                root = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
                session = admin.request.post(root + "/login", data={
                    "user": os.environ["SUPERMOCK_E2E_USER"], "pwd": os.environ["SUPERMOCK_E2E_PASSWORD"]})
                headers = {"Authorization": "Bearer " + session.json()["accessToken"]}
                team = "QA-" + uuid.uuid4().hex
                project = "Payments-" + uuid.uuid4().hex
                self.assertEqual(admin.request.post(root + "/teams", headers=headers, data={"name": team}).status, 201)
                self.assertTrue(admin.request.post(root + "/projects", headers=headers, data={"name": project}).ok)
                admin.get_by_label("Add to a team", exact=True).check()
                admin.get_by_role("combobox", name="Invitation team", exact=True).select_option(label=team)
                admin.get_by_label("Grant project access", exact=True).check()
                admin.get_by_role("combobox", name="Invitation project", exact=True).select_option(label=project)
                expect(admin.get_by_label("Invited project role")).to_have_value("read")

                def invite():
                    admin.get_by_label("Recipient email").fill(address)
                    admin.get_by_role("button", name="Create invitation").click()
                    link = admin.get_by_label("Invitation link").input_value()
                    self.assertTrue(link.startswith(ui + "/login#invite="))
                    admin.get_by_role("button", name="Hide link").click()
                    return link

                def register(page, link):
                    page.goto(link)
                    page.get_by_label("Choose username").fill(username)
                    expect(page).to_have_url(ui + "/login")
                    self.assertTrue(page.evaluate("""() => !JSON.stringify([sessionStorage, localStorage]).includes('#invite=')"""))
                    page.get_by_label("Create password").fill(password)
                    page.get_by_role("button", name="Join workspace").click()

                link = invite()
                recipient = browser.new_page()
                register(recipient, link)
                recipient.get_by_role("link", name="Sign in to your workspace").click()
                recipient.get_by_label("Username", exact=True).fill(username)
                recipient.get_by_label("Password", exact=True).fill(password)
                recipient.get_by_role("button", name="Sign in", exact=True).click()
                expect(recipient).to_have_url(ui + "/projects")
                expect(recipient.get_by_role("button", name="Users", exact=True)).to_have_count(0)
                expect(recipient.get_by_text(project, exact=True)).to_be_visible()
                recipient.get_by_role("button", name="Teams", exact=True).click()
                recipient.get_by_text(team + " (2)", exact=True).click()
                expect(recipient.get_by_text(username + " · Member", exact=True)).to_be_visible()
                expect(admin.get_by_label("Add to a team", exact=True)).not_to_be_checked()
                expect(admin.get_by_label("Grant project access", exact=True)).not_to_be_checked()
                replay = browser.new_page()
                register(replay, link)
                expect(replay.get_by_role("alert")).to_contain_text("already used")
                second = invite()
                admin.get_by_label("Email contains", exact=True).fill(username)
                admin.get_by_role("button", name="Find invitations").click()
                revoke = admin.get_by_role("button", name="Revoke invitation for " + address)
                admin.once("dialog", lambda dialog: dialog.accept())
                revoke.click()
                expect(admin.get_by_text("Invitation revoked.", exact=True)).to_be_visible()
                expect(revoke).to_have_count(0)
                revoked = browser.new_page()
                register(revoked, second)
                expect(revoked.get_by_role("alert")).to_contain_text("already used")
            finally:
                browser.close()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_MULTI_USER"), "requires database-backed authentication")
    def test_team_delegation(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        root = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                owner, peer = browser.new_page(), browser.new_page()
                admin = owner.request.post(root + "/login", data={
                    "user": os.environ["SUPERMOCK_E2E_USER"], "pwd": os.environ["SUPERMOCK_E2E_PASSWORD"]})
                headers = {"Authorization": "Bearer " + admin.json()["accessToken"]}

                def sign_in(page):
                    name, password = "staff-" + uuid.uuid4().hex, uuid.uuid4().hex
                    created = owner.request.post(root + "/users", headers=headers, data={"username": name, "password": password})
                    self.assertEqual(created.status, 201)
                    page.goto(f"{ui}/login?redirect=/projects")
                    page.get_by_label("Username", exact=True).fill(name)
                    page.get_by_label("Password", exact=True).fill(password)
                    page.get_by_role("button", name="Sign in", exact=True).click()
                    expect(page.get_by_role("button", name="Teams", exact=True)).to_be_visible()
                    return name

                first, second = sign_in(owner), sign_in(peer)
                team = "delegated-" + uuid.uuid4().hex
                owner.get_by_role("button", name="Teams", exact=True).click()
                owner.get_by_label("Team name", exact=True).fill(team)
                owner.get_by_role("button", name="Create team").click()
                owner.get_by_text(team + " (1)", exact=True).click()
                expect(owner.get_by_label("Team role for " + first + " in " + team)).to_have_value("team_admin")
                membership = owner.get_by_role("checkbox", name=second, exact=True)
                membership.click()
                expect(membership).to_be_checked()
                role = owner.get_by_label("Team role for " + second + " in " + team)
                expect(role).to_have_value("team_member")
                peer.get_by_role("button", name="Teams", exact=True).click()
                peer.get_by_text(team + " (2)", exact=True).click()
                expect(peer.get_by_text(first + " · Administrator", exact=True)).to_be_visible()
                expect(peer.get_by_role("button", name="Rename " + team)).to_have_count(0)
                owner.once("dialog", lambda dialog: dialog.accept())
                role.select_option("team_admin")
                expect(role).to_have_value("team_admin")
                peer.reload()
                peer.get_by_role("button", name="Teams", exact=True).click()
                peer.get_by_text(team + " (2)", exact=True).click()
                peer.get_by_role("button", name="Rename " + team).click()
                peer.get_by_label("Team name", exact=True).fill(team + "-updated")
                peer.get_by_role("button", name="Save name").click()
                expect(peer.get_by_text(team + "-updated (2)", exact=True)).to_be_visible()
                expect(peer.get_by_role("button", name="Users", exact=True)).to_have_count(0)
            finally:
                browser.close()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_MULTI_USER"), "requires database-backed authentication")
    def test_admin_removes_regular_user(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                page.get_by_role("button", name="Users", exact=True).click()
                username, password = "temporary-" + uuid.uuid4().hex, uuid.uuid4().hex
                page.get_by_label("New username", exact=True).fill(username)
                page.get_by_label("New password", exact=True).fill(password)
                page.get_by_role("button", name="Create account").click()
                grant = page.get_by_role("button", name="Make administrator " + username, exact=True)
                page.once("dialog", lambda dialog: dialog.accept())
                grant.click()
                expect(page.get_by_role("button", name="Make member " + username, exact=True)).to_be_visible()
                peer = browser.new_page()
                peer.goto(f"{ui}/login?redirect=/projects")
                peer.get_by_label("Username", exact=True).fill(username)
                peer.get_by_label("Password", exact=True).fill(password)
                peer.get_by_role("button", name="Sign in", exact=True).click()
                peer.get_by_role("button", name="Users", exact=True).click()
                peer.get_by_label("Username or shared email contains", exact=True).fill(username)
                peer.get_by_role("button", name="Find users", exact=True).click()
                peer.once("dialog", lambda dialog: dialog.accept())
                with peer.expect_navigation(wait_until="domcontentloaded"):
                    peer.get_by_role("button", name="Make member " + username, exact=True).click()
                expect(peer.get_by_role("link", name="My profile")).to_be_visible()
                expect(peer.get_by_role("button", name="Users", exact=True)).to_have_count(0)
                page.reload()
                page.get_by_role("button", name="Users", exact=True).click()
                page.get_by_label("Username or shared email contains", exact=True).fill(username)
                page.get_by_role("button", name="Find users", exact=True).click()
                root = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
                old = {"Authorization": "Bearer " + peer.evaluate("localStorage.getItem('auth-token')")}
                original = peer.request.get(root + "/organisations/self", headers=old).json()["organisation"]["id"]
                remove = page.get_by_role("button", name="Remove from organisation " + username, exact=True)
                page.once("dialog", lambda dialog: dialog.dismiss())
                remove.click()
                expect(remove).to_be_visible()
                page.once("dialog", lambda dialog: dialog.accept())
                with page.expect_response(lambda r: r.request.method == "DELETE" and "/organisations/self/members/" in r.url) as removed:
                    remove.click()
                self.assertEqual(removed.value.status, 204)
                expect(page.get_by_text("Removed " + username + " from this organisation.", exact=True)).to_be_visible()
                expect(remove).to_have_count(0)
                self.assertEqual(peer.request.get(root + "/validate-token", headers=old).status, 401)
                fresh = browser.new_page()
                fresh.goto(f"{ui}/login?redirect=/projects")
                fresh.get_by_label("Username", exact=True).fill(username)
                fresh.get_by_label("Password", exact=True).fill(password)
                fresh.get_by_role("button", name="Sign in", exact=True).click()
                expect(fresh.get_by_role("link", name="My profile")).to_be_visible()
                expect(fresh.get_by_role("button", name="Users", exact=True)).to_have_count(0)
                token = {"Authorization": "Bearer " + fresh.evaluate("localStorage.getItem('auth-token')")}
                current = fresh.request.get(root + "/organisations/self", headers=token).json()["organisation"]["id"]
                self.assertNotEqual(original, current)
                self.assertEqual(fresh.request.get(root + "/projects", headers=token).json(), [])
                self.assertEqual(fresh.request.get(root + "/organisations/" + original, headers=token).status, 404)
            finally:
                browser.close()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_MULTI_USER"), "requires database-backed authentication")
    def test_contact_preferences(self):
        root = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                admin = page.request.post(root + "/login", data={
                    "user": os.environ["SUPERMOCK_E2E_USER"], "pwd": os.environ["SUPERMOCK_E2E_PASSWORD"]})
                username, password = "profile-" + uuid.uuid4().hex, uuid.uuid4().hex
                account = page.request.post(root + "/users", data={"username": username, "password": password},
                                            headers={"Authorization": "Bearer " + admin.json()["accessToken"]})
                self.assertEqual(account.status, 201)
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(username)
                page.get_by_label("Password", exact=True).fill(password)
                page.get_by_role("button", name="Sign in", exact=True).click()
                page.get_by_role("link", name="My profile").click()
                expect(page.get_by_text("Workspace ID ·", exact=False)).to_be_visible()
                expect(page.get_by_role("button", name="Rename workspace")).to_have_count(0)
                expect(page.get_by_role("button", name="Audit events")).to_have_count(0)
                page.get_by_role("button", name="Create API token", exact=True).click()
                field = page.get_by_label("New API token", exact=True)
                first = field.input_value()
                self.assertTrue(first.startswith("sm_pat_"))
                token_auth = {"Authorization": "Token " + first}
                self.assertEqual(page.request.get(root + "/projects", headers=token_auth).status, 200)
                page.get_by_role("button", name="Hide token", exact=True).click()
                expect(field).to_have_count(0)
                page.reload()
                replace = page.get_by_role("button", name="Replace API token", exact=True)
                expect(replace).to_be_visible()
                expect(field).to_have_count(0)
                page.once("dialog", lambda dialog: dialog.accept())
                replace.click()
                second = field.input_value()
                self.assertTrue(first != second)
                self.assertEqual(page.request.get(root + "/projects", headers=token_auth).status, 401)
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Revoke token", exact=True).click()
                expect(page.get_by_text("API token revoked.")).to_be_visible()
                self.assertEqual(page.request.get(root + "/projects", headers={"Authorization": "Token " + second}).status, 401)
                email = page.get_by_label("Contact email")
                consent = page.get_by_role("checkbox", name="I agree to receive marketing emails")
                save = page.get_by_role("button", name="Save profile")
                expect(email).to_have_value("")
                expect(consent).not_to_be_checked()
                share = page.get_by_role("checkbox", name="Show my email to workspace administrators in the member directory")
                expect(share).not_to_be_checked()
                address = "contact-" + uuid.uuid4().hex + "@example.org"
                email.fill(address)
                share.check()
                consent.check()
                save.click()
                expect(page.get_by_text("Profile saved.")).to_be_visible()
                page.set_viewport_size({"width": 375, "height": 760})
                page.reload()
                expect(email).to_have_value(address)
                expect(share).to_be_checked()
                directory = root + "/organisations/self/users?q=" + address.upper()
                headers = {"Authorization": "Bearer " + admin.json()["accessToken"]}
                listing = page.request.get(directory, headers=headers).json()
                self.assertEqual(listing["meta"]["total"], 1)
                self.assertEqual(listing["users"][0]["emailAddress"], address)
                self.assertNotIn("marketingOptIn", listing["users"][0])
                self.assertNotIn("shareDirectoryEmail", listing["users"][0])
                expect(consent).to_be_checked()
                expect(page.get_by_role("link", name="My profile", exact=True)).to_be_visible()
                expect(page.get_by_role("link", name="Documentation for My profile")).to_have_attribute("href", "/about/profile")
                self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= window.innerWidth"))
                share.uncheck()
                save.click()
                expect(page.get_by_text("Profile saved.")).to_be_visible()
                self.assertEqual(page.request.get(directory, headers=headers).json()["meta"]["total"], 0)
                expect(consent).to_be_checked()
                consent.uncheck()
                email.fill("")
                save.click()
                expect(page.get_by_text("Profile saved.")).to_be_visible()
                page.reload()
                expect(email).to_have_value("")
                expect(consent).not_to_be_checked()
            finally:
                browser.close()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_MULTI_USER"), "requires database-backed authentication")
    def test_project_membership(self):
        root = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
        with sync_playwright() as playwright:
            client = playwright.request.new_context()
            try:
                def sign_in(name, password):
                    login = client.post(root + "/login", data={"user": name, "pwd": password})
                    self.assertEqual(login.status, 200)
                    self.assertEqual(login.headers["cache-control"], "no-store")
                    return {"Authorization": "Bearer " + login.json()["accessToken"]}

                admin = sign_in(os.environ["SUPERMOCK_E2E_USER"], os.environ["SUPERMOCK_E2E_PASSWORD"])
                username, password = "member-" + uuid.uuid4().hex, uuid.uuid4().hex
                account = client.post(root + "/users", headers=admin, data={"username": username, "password": password})
                self.assertEqual(account.status, 201)
                self.assertEqual(set(account.json()), {"id", "user", "role"})
                member = sign_in(username, password)
                links = root + "/users/" + str(account.json()["id"]) + "/oidc"
                identity = {"issuer": "https://login.example.org/tenant", "subject": "User42"}
                self.assertEqual(client.get(links).status, 401)
                self.assertEqual(client.get(links, headers=member).status, 403)
                self.assertEqual(client.put(links, headers=member, data=identity).status, 403)
                for bad in [{**identity, "role": "admin"}, {**identity, "issuer": "http://host"}, {**identity, "subject": ""}]:
                    self.assertEqual(client.put(links, headers=admin, data=bad).status, 400)
                link = client.put(links, headers=admin, data=identity)
                self.assertEqual(link.status, 200, link.text())
                self.assertEqual(link.headers["cache-control"], "no-store")
                self.assertEqual(client.get(links, headers=admin).json(), {**identity, "id": link.json()["id"]})
                self.assertEqual(client.put(links, headers=admin, data={**identity, "subject": "new"}).status, 409)
                revoke = links + "?id=" + link.json()["id"]
                self.assertEqual(client.delete(links, headers=admin).status, 400)
                self.assertEqual(client.delete(revoke, headers=member).status, 403)
                self.assertEqual(client.delete(revoke, headers=admin).status, 204)
                self.assertEqual(client.get(links, headers=admin).status, 404)
                token_url = root + "/users/self/api-token"
                issue_url = root + "/users/" + str(account.json()["id"]) + "/regenerate-api-token"
                self.assertEqual(client.get(token_url, headers=member).json(), {})
                self.assertEqual(client.post(issue_url, headers=admin, data={}).status, 403)
                self.assertEqual(client.post(issue_url, headers=member, data={"role":"admin"}).status, 400)
                issued = client.post(issue_url, headers=member, data={})
                self.assertEqual(issued.status, 200)
                self.assertEqual(issued.headers["cache-control"], "no-store")
                first = issued.json()
                self.assertFalse(first["linked"])
                token_headers = {"Authorization": "Token " + first["apiToken"]}
                self.assertEqual(client.get(root + "/users", headers=token_headers).status, 403)
                role_url = root + "/organisations/self/members/" + str(account.json()["id"]) + "/role"
                grant = {"role": "organisation_admin"}
                self.assertEqual(client.put(role_url, data=grant).status, 401)
                self.assertEqual(client.put(role_url, headers=member, data=grant).status, 403)
                self.assertEqual(client.put(role_url, headers=admin, data=grant).status, 204)
                for session in (member, token_headers):
                    self.assertEqual(client.get(root + "/users", headers=session).status, 200)
                self.assertEqual(client.put(role_url, headers=member, data={"role": "organisation_member"}).status, 204)
                for session in (member, token_headers):
                    self.assertEqual(client.get(root + "/users", headers=session).status, 403)
                self.assertEqual(client.put(role_url, headers=token_headers, data=grant).status, 403)
                status = client.get(token_url, headers=token_headers).json()
                self.assertEqual(status, {k: v for k, v in first.items() if k != "apiToken"})
                self.assertNotIn(first["apiToken"], json.dumps(status))
                rotated = client.post(issue_url, headers=token_headers, data={})
                self.assertEqual(rotated.status, 200)
                second = rotated.json()
                self.assertNotEqual(second["id"], first["id"])
                self.assertEqual(client.get(token_url, headers=token_headers).status, 401)
                self.assertEqual(client.delete(token_url + "?id=" + first["id"], headers=member).status, 409)
                cli_headers = {"Authorization":"Bearer " + second["apiToken"]}
                self.assertEqual(client.get(root + "/projects", headers=cli_headers).status, 200)
                if os.environ.get("SUPERMOCK_E2E_RECORD_CLI"):
                    listing = subprocess.run([os.environ["SUPERMOCK_E2E_RECORD_CLI"], "data-sources", "list",
                        "--api", os.environ["SUPERMOCK_E2E_API"], "-o", "json"],
                        env={**os.environ,"SUPERMOCK_TOKEN":second["apiToken"]}, capture_output=True, text=True, timeout=20)
                    self.assertEqual(listing.returncode, 0)
                    self.assertEqual(json.loads(listing.stdout)["dataSources"], [])
                self.assertEqual(client.delete(token_url + "?id=" + second["id"], headers=member).status, 204)
                self.assertEqual(client.get(root + "/projects", headers=cli_headers).status, 401)
                personal = root + "/users/self"
                self.assertIn('rel="organisation"', client.get(personal, headers=member).headers["link"])
                org_url = root + "/organisations/"
                self.assertEqual(client.get(org_url + "self").status, 401)
                organisation = client.get(org_url + "self", headers=member).json()["organisation"]
                org_url += organisation["id"]
                self.assertEqual(client.get(org_url, headers=admin).json()["organisation"], organisation)
                self.assertEqual(client.get(org_url + "/users", headers=member).status, 403)
                self.assertEqual(client.delete(org_url + "/members/" + str(account.json()["id"]), headers=member).status, 403)
                self.assertEqual(client.put(org_url, headers=member, data={"organisation": {"name": username}}).status, 403)
                self.check_audit_destination(client, root, admin, member)
                self.check_invitations(client, root, admin, member, organisation)
                profile = root + "/users/" + str(account.json()["id"])
                self.assertEqual(client.get(personal, headers=member).json(),
                                 {**account.json(), "emailAddress": "", "marketingOptIn": False})
                preferences = {"user": {"emailAddress": username + "@example.org", "marketingOptIn": True}}
                self.assertEqual(client.put(profile, data=preferences).status, 401)
                self.assertEqual(client.put(profile, headers=admin, data=preferences).status, 403)
                updated = client.put(personal, headers=member, data=preferences)
                self.assertEqual(updated.status, 200, updated.text())
                self.assertEqual(updated.json(), {**account.json(), **preferences["user"]})
                self.assertEqual(client.get(profile, headers=sign_in(username, password)).json(), updated.json())
                if os.environ.get("SUPERMOCK_E2E_GIT_SETTINGS"):
                    keys = root + "/git-keys"
                    payload = {"name": username, "repository": "git@example.invalid:team/api.git"}
                    self.assertEqual(client.get(keys).status, 401)
                    self.assertEqual(client.get(keys, headers=member).json()["keys"], [])
                    self.assertEqual(client.post(keys, headers=member, data=payload).status, 403)
                    self.assertEqual(client.get(keys + "?limit=0", headers=admin).status, 400)
                    for bad in [{"name": " "}, {"repository": "file:///tmp"}, {"privateKey": "never"}]:
                        self.assertEqual(client.post(keys, headers=admin, data={**payload, **bad}).status, 400)
                    created = client.post(keys, headers=admin, data=payload)
                    self.assertEqual(created.status, 201, created.text())
                    key = created.json()
                    self.assertEqual(set(key), {"id", "name", "repository", "publicKey"})
                    self.assertTrue(key["publicKey"].startswith("ssh-ed25519 "))
                    self.assertEqual(client.post(keys, headers=admin, data=payload).status, 409)
                    key_url = keys + "/" + key["id"]
                    self.assertEqual(client.put(key_url, headers=admin, data=payload).status, 400)
                    self.assertEqual(client.delete(key_url, headers=member).status, 403)
                    renamed = client.put(key_url, headers=admin, data={"name": "new-" + username})
                    self.assertEqual(renamed.json(), {**key, "name": "new-" + username})
                    result = client.get(keys + "?limit=1&q=" + username.upper(), headers=admin)
                    self.assertEqual(result.headers["cache-control"], "no-store")
                    self.assertEqual(result.json()["keys"], [renamed.json()])
                    self.assertEqual(client.delete(key_url, headers=admin).status, 204)
                    self.assertEqual(client.delete(key_url, headers=admin).status, 404)
                profile = root + "/users/" + str(account.json()["id"])
                redirect = client.get(root + "/users/self", headers=member, max_redirects=0)
                self.assertEqual(redirect.status, 307)
                self.assertEqual(redirect.headers["location"], urlsplit(profile).path)
                self.assertEqual(redirect.headers["cache-control"], "no-store")
                self.assertEqual(client.get(root + "/users/self", headers=member).json(), updated.json())
                self.assertEqual(client.get(profile, headers=admin).json(), account.json())
                admin_id = client.get(root + "/users/self", headers=admin).json()["id"]
                self.assertEqual(client.get(root + "/users/" + str(admin_id), headers=member).status, 403)
                self.assertEqual(client.get(root + "/validate-token", headers=member).json()["role"], "user")
                self.assertEqual(client.post(root + "/login", data={"user": username, "pwd": "incorrect"}).status, 401)
                self.assertEqual(client.get(root + "/users", headers=member).status, 403)
                self.assertEqual(client.get(root + "/users?page=1", headers=member).status, 403)
                self.assertEqual(client.get(root + "/users?page=0", headers=admin).status, 400)
                accounts = client.get(root + "/users?q=" + username.upper() + "&limit=1", headers=admin).json()
                self.assertEqual(accounts["users"], [account.json()])
                self.assertEqual(accounts["meta"]["total"], 1)
                self.assertIn("page=1", accounts["links"]["self"])
                self.assertIn(account.json(), client.get(root + "/users", headers=admin).json())
                self.assertEqual(client.get(root + "/projects", headers=member).json(), [])
                foreign = client.post(root + "/projects", headers=admin, data={"name": "other-" + username}).json()["id"]
                own = client.post(root + "/projects", headers=member, data={"name": "own-" + username}).json()["id"]
                self.assertEqual([p["id"] for p in client.get(root + "/projects", headers=member).json()], [own])
                if os.environ.get("SUPERMOCK_E2E_GIT_SETTINGS"):
                    shared = client.post(keys, headers=admin, data=payload).json()
                    shared_url = keys + "/" + shared["id"]
                    project_git = f"{root}/projects/{own}/openapi-git"
                    config = {"repository": shared["repository"], "keyId": shared["id"], "branch": "main", "file": "api.yaml"}
                    self.assertEqual(client.put(project_git, headers=member, data=config).status, 403)
                    self.assertEqual(client.put(project_git, headers=admin, data={**config, "keyId": "bad"}).status, 400)
                    other_repo = {**config, "repository": "git@example.invalid:team/other.git"}
                    self.assertEqual(client.put(project_git, headers=admin, data=other_repo).status, 409)
                    bound = client.put(project_git, headers=admin, data=config)
                    self.assertEqual(bound.status, 200, bound.text())
                    revision = bound.json()["revision"]
                    self.assertEqual(bound.json(), {**config, "revision": revision, "publicKey": shared["publicKey"]})
                    saved_url = project_git + "?revision=" + revision
                    self.assertEqual(client.delete(shared_url, headers=admin).status, 409)
                    self.assertEqual(client.delete(saved_url, headers=member).status, 403)
                    self.assertEqual(client.put(saved_url, headers=member, data={**config, "keyId": ""}).status, 403)
                    for action in ("test", "push", "pull"):
                        self.assertEqual(client.post(saved_url + "&action=" + action, headers=member).status, 403)
                    self.assertEqual(client.delete(saved_url, headers=admin).status, 204)
                    self.assertEqual(client.delete(shared_url, headers=admin).status, 204)
                target = f"{root}/projects/{foreign}"
                grant = target + "/users/" + str(account.json()["id"])
                for path in ("", "/stub", "/stub-requests", "/versions", "/grpc/stub", "/csv-sources", "/openapi-contract"):
                    self.assertEqual(client.get(target + path, headers=member).status, 403, path)
                self.assertEqual(client.put(grant, headers=member).status, 403)
                self.assertEqual(client.put(grant, headers=admin).status, 204)
                self.assertEqual(client.get(target, headers=member).status, 200)
                self.assertEqual(client.get(target + "/stub", headers=member).status, 200)
                self.assertEqual(client.get(target + "/settings/certificate", headers=member).status, 403)
                self.assertEqual(client.delete(grant, headers=member).status, 403)
                self.assertEqual(client.delete(grant, headers=admin).status, 204)
                self.assertEqual(client.get(target, headers=member).status, 403)
                roles = target + "/roles"
                direct = roles + "/user/" + str(account.json()["id"])
                self.assertEqual(client.get(roles, headers=member).status, 403)
                self.assertEqual(client.put(direct, headers=admin, data={"role": "unknown"}).status, 400)
                self.assertEqual(client.put(direct, headers=admin, data={"role": "read"}).status, 204)
                directory = client.get(roles, headers=member).json()
                self.assertEqual(directory["role"], "read")
                self.assertEqual(client.get(target + "/settings/mock-auth", headers=member).status, 403)
                mappings = target + "/wiremock"
                snapshot = client.get(mappings, headers=member)
                self.assertEqual(snapshot.status, 200)
                version = {"If-Match": snapshot.headers["etag"]}
                replacement = {"mappings": [{"name": "scheduled", "request": {"urlPath": "/scheduled"},
                                              "response": {"body": "ok"}}]}
                self.assertEqual(client.put(mappings, headers={**member, **version}, data=replacement).status, 403)
                record_url = mappings + "/recordings?duplicatePolicy=overwrite"
                self.assertEqual(client.post(record_url, data=replacement).status, 401)
                self.assertEqual(client.post(record_url, headers=member, data=replacement).status, 403)
                self.assertEqual(client.put(mappings, headers=admin, data=replacement).status, 428)
                saved = client.put(mappings, headers={**admin, **version}, data=replacement)
                self.assertEqual(saved.status, 204)
                self.assertEqual(client.put(mappings, headers={**admin, **version}, data={"mappings": []}).status, 412)
                updated = client.get(mappings, headers=member)
                self.assertEqual(updated.json()["mappings"][0]["name"], "scheduled")
                self.assertNotEqual(updated.headers["etag"], version["If-Match"])
                self.assertEqual(updated.headers["etag"], saved.headers["x-supermock-mappings-version"])
                self.assertEqual(directory["subjects"], [{"kind": "user", "id": account.json()["id"],
                                                           "name": username, "role": "read"}])
                self.assertEqual(client.get(target + "/stub", headers=member).status, 200)
                self.assertEqual(client.post(target + "/stub", headers=member, data={}).status, 403)
                self.assertEqual(client.delete(target + "/stub-requests", headers=member).status, 403)
                self.assertEqual(client.put(direct, headers=member, data={"role": "admin"}).status, 403)
                created_team = client.post(root + "/teams", headers=member, data={"name": "own-" + username})
                self.assertEqual(created_team.status, 201)
                own_team = created_team.json()
                self.assertEqual(own_team["administrators"], [account.json()["id"]])
                self.assertEqual(own_team["members"], own_team["administrators"])
                own_team_url = root + "/teams/" + str(own_team["id"])
                directory = org_url + "/teams"
                self.assertEqual(client.get(directory).status, 401)
                self.assertEqual(client.get(directory + "?limit=0", headers=member).status, 400)
                self.assertEqual(client.get(root + "/organisations/bad/teams", headers=member).status, 404)
                listed = client.get(directory + "?q=" + username.upper() + "&limit=1", headers=member).json()
                self.assertEqual(listed["meta"]["total"], 1)
                self.assertEqual(listed["teams"][0]["id"], str(own_team["id"]))
                self.assertEqual(listed["teams"][0]["links"]["organisation"], "/api/v1/organisations/" + organisation["id"])
                snapshot = client.get(own_team_url, headers=member).json()["team"]
                self.assertEqual(snapshot["name"], "own-" + username)
                roster = client.get(own_team_url + "/members", headers=member).json()["members"]
                self.assertEqual(roster, [{"id": str(account.json()["id"]), "username": username,
                                           "permissionFriendlyId": "team_admin"}])
                self.assertEqual(client.put(own_team_url, headers=member, data={"name": "new-" + username}).status, 204)
                self.assertEqual(client.delete(own_team_url, headers=member).status, 204)
                self.assertEqual(client.get(own_team_url + "/members", headers=member).status, 404)
                nested = client.post(root + "/teams", headers=member, data={"team": {"name": "nested-" + username}})
                self.assertEqual(nested.status, 201)
                nested_url = root + "/teams/" + nested.json()["team"]["id"]
                self.assertEqual(client.put(nested_url, headers=member, data={"team": {"name": username}}).status, 204)
                self.assertEqual(client.get(nested_url, headers=member).json()["team"]["name"], username)
                self.assertEqual(client.delete(nested_url, headers=member).status, 204)
                team = client.post(root + "/teams", headers=admin, data={"name": username}).json()["id"]
                group = roles + "/team/" + str(team)
                team_member = f"{root}/teams/{team}/members/" + str(account.json()["id"])
                self.assertEqual(client.put(group, headers=admin, data={"role": "write"}).status, 204)
                my_teams = root + "/users/self/teams"
                self.assertEqual(client.get(my_teams, headers=member).json()["teams"], [])
                self.assertEqual(client.put(team_member, headers=admin).status, 204)
                team_url = root + "/teams/" + str(team)
                role_input = {"member": {"memberId": str(account.json()["id"]), "permissionFriendlyId": "team_admin"}}
                self.assertEqual(client.post(team_url + "/members", headers=member, data=role_input).status, 403)
                self.assertEqual(client.post(team_url + "/members", headers=admin, data=role_input).status, 201)
                self.assertEqual(client.put(team_url, headers=member, data={"name": username}).status, 204)
                self.assertEqual(client.get(root + "/users", headers=member).status, 403)
                role_input["member"]["permissionFriendlyId"] = "team_member"
                self.assertEqual(client.post(team_url + "/members", headers=admin, data=role_input).status, 201)
                self.assertEqual(client.delete(team_url, headers=member).status, 403)
                self.assertEqual(client.delete(target + "/settings/mock-auth", headers=member).status, 403)
                summary = [{"id": team, "name": username}]
                self.assertEqual(client.get(my_teams + "?q=MEMBER-", headers=member).json()["teams"], summary)
                if os.environ.get("SUPERMOCK_E2E_GIT_SETTINGS"):
                    shared = client.post(keys, headers=admin, data=payload).json()
                    shared_url = keys + "/" + shared["id"]
                    grants = shared_url + "/roles"
                    member_url = grants + "/user/" + str(account.json()["id"])
                    team_url = grants + "/team/" + str(team)
                    self.assertEqual(client.get(grants, headers=member).status, 403)
                    self.assertEqual(client.put(team_url, headers=member).status, 403)
                    self.assertEqual(client.put(member_url, headers=admin).status, 204)
                    self.assertEqual(client.get(keys, headers=member).json()["keys"], [shared])
                    self.assertEqual(client.put(team_url, headers=admin).status, 204)
                    self.assertEqual(client.delete(member_url, headers=admin).status, 204)
                    subjects = client.get(grants, headers=admin).json()
                    self.assertIn({"id": team, "kind": "team", "name": username, "role": "use"}, subjects)
                    config["keyId"] = shared["id"]
                    bound = client.put(project_git, headers=member, data=config)
                    self.assertEqual(bound.status, 200, bound.text())
                    saved_url = project_git + "?revision=" + bound.json()["revision"]
                    self.assertEqual(client.post(saved_url, headers=member).status, 422)
                    self.assertEqual(client.delete(shared_url, headers=member).status, 403)
                self.assertEqual(client.get(profile + "/teams", headers=admin).json()["teams"], summary)
                self.assertEqual(client.get(my_teams + "?q=unknown", headers=member).json()["teams"], [])
                self.assertEqual(client.get(my_teams + "?q=a&q=b", headers=member).status, 400)
                self.assertEqual(client.get(root + "/users/" + str(admin_id) + "/teams", headers=member).status, 403)
                self.assertEqual(client.get(roles, headers=member).json()["role"], "write")
                accessible = root + "/users/self/apis"
                self.assertEqual(client.get(root + "/users/" + str(admin_id) + "/apis", headers=member).status, 403)
                for invalid in ("sort=id", "sort=name&sort=name", "subjectId=1", "subjectType=user",
                                "subjectType=group&subjectId=2", "page=0", "limit=101"):
                    self.assertEqual(client.get(accessible + "?" + invalid, headers=member).status, 400)
                listed = client.get(accessible + "?sort=name&limit=1&q=" + username.upper(), headers=member).json()
                self.assertEqual(listed["meta"]["total"], 2)
                self.assertEqual(listed["mockApis"][0]["id"], foreign)
                self.assertEqual(listed["mockApis"][0]["role"], "write")
                next_page = listed["links"]["next"]
                self.assertIn("sort=name", next_page)
                self.assertIn("q=" + username.upper(), next_page)
                following = client.get(os.environ["SUPERMOCK_E2E_API"].rstrip("/") + next_page, headers=member).json()
                self.assertEqual(following["mockApis"][0]["id"], own)
                self.assertEqual(following["mockApis"][0]["role"], "admin")
                scoped = profile + f"/apis?subjectType=team&subjectId={team}"
                self.assertEqual([p["id"] for p in client.get(scoped, headers=admin).json()["mockApis"]], [foreign])
                self.assertEqual(client.delete(direct, headers=member).status, 403)
                self.assertEqual(client.delete(target + "/stub-requests", headers=member).status, 204)
                self.assertEqual(client.put(group, headers=admin, data={"role": "admin"}).status, 204)
                self.assertEqual(client.delete(direct, headers=member).status, 204)
                self.assertEqual(client.get(target + "/jwt-settings", headers=member).status, 403)
                self.assertEqual(client.get(root + "/users", headers=member).status, 403)
                self.assertEqual(client.delete(team_member, headers=admin).status, 204)
                self.assertEqual(client.get(my_teams, headers=member).json()["teams"], [])
                self.assertEqual(client.get(scoped, headers=admin).json()["mockApis"], [])
                if os.environ.get("SUPERMOCK_E2E_GIT_SETTINGS"):
                    self.assertEqual(client.get(keys, headers=member).json()["meta"]["total"], 0)
                    self.assertEqual(client.post(saved_url, headers=member).status, 403)
                    self.assertEqual(client.delete(saved_url, headers=admin).status, 204)
                    self.assertEqual(client.delete(shared_url, headers=admin).status, 204)
                self.assertEqual(client.get(target, headers=member).status, 403)
                self.assertEqual(client.delete(root + "/teams/" + str(team), headers=admin).status, 204)
                self.assertEqual([p["id"] for p in client.get(root + "/projects", headers=member).json()], [own])
                environments = root + "/environments"
                payload = {"profile": username, "services": {"orders": "Orders", "billing": "Billing"}}
                self.assertEqual(client.post(environments, data=payload).status, 401)
                self.assertEqual(client.post(environments, headers=member, data={**payload, "owner": admin_id}).status, 400)
                created = client.post(environments, headers=member, data=payload)
                self.assertEqual(created.status, 201)
                services = created.json()["services"]
                self.assertEqual(set(services), set(payload["services"]))
                for key, spec in services.items():
                    project_url = root + "/projects/" + str(spec["cloud_id"])
                    self.assertEqual(client.get(project_url, headers=member).json()["name"],
                                     payload["services"][key] + " [" + username + "]")
                    self.assertEqual(client.get(project_url + "/roles", headers=member).json()["role"], "admin")
                self.assertEqual(client.post(environments, headers=admin, data=payload).status, 409)
                create_url = root + "/projects/from-wiremock?name=copy-" + username
                self.assertEqual(client.post(create_url, data=replacement).status, 401)
                self.assertEqual(client.post(create_url, headers=member, data={"mappings": [{}]}).status, 400)
                copied = client.post(create_url, headers=member, data=replacement)
                self.assertEqual(copied.status, 201)
                self.assertEqual(copied.json()["imported"], 1)
                copied_url = root + "/projects/" + str(copied.json()["id"])
                self.assertEqual(client.get(copied_url + "/roles", headers=member).json()["role"], "admin")
                snapshot = client.get(copied_url + "/wiremock", headers=member)
                self.assertEqual(snapshot.json()["mappings"][0]["name"], "scheduled")
                self.assertEqual(copied.headers["x-supermock-mappings-version"], snapshot.headers["etag"])
                self.assertEqual(client.post(create_url, headers=admin, data=replacement).status, 409)
                self.check_recorded_mappings(client, copied_url + "/wiremock", member)
                self.check_mock_auth(client, copied_url, member)
                self.assertEqual(client.delete(profile).status, 401)
                self.assertEqual(client.delete(profile, headers=member).status, 403)
                self.assertEqual(client.delete(root + "/users/" + str(admin_id), headers=admin).status, 409)
                self.assertEqual(client.delete(profile, headers=admin).status, 204)
                self.assertEqual(client.delete(profile, headers=admin).status, 404)
                self.assertEqual(client.get(copied_url, headers=member).status, 401)
                self.assertEqual(client.get(copied_url, headers=admin).status, 200)
                self.assertEqual(client.post(root + "/login", data={"user": username, "pwd": password}).status, 401)
                recreated = client.post(root + "/users", headers=admin, data={"username": username, "password": password})
                self.assertEqual(recreated.status, 201)
                self.assertNotEqual(recreated.json()["id"], account.json()["id"])
                self.assertEqual(client.get(copied_url, headers=sign_in(username, password)).status, 403)
                self.assertEqual(client.get(copied_url, headers=member).status, 401)
            finally:
                client.dispose()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_AUDIT_CLI"), "requires a disposable workspace with the audit worker")
    def test_workspace_audit(self):
        from audit_worker import deliver
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        root = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(ui + "/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                page.get_by_role("link", name="My profile").click()
                page.get_by_role("button", name="Audit events").click()
                headers = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                project = page.request.post(root + "/projects", headers=headers, data={"name": "audit-" + uuid.uuid4().hex}).json()["id"]
                url = root + "/projects/" + str(project) + "/wiremock/recordings?duplicatePolicy=overwrite"
                stub = {"name": "audit-example", "request": {"method": "GET", "urlPath": "/audit"}, "response": {"body": "ok"}}
                self.assertEqual(page.request.post(url, headers=headers, data=stub).status, 200)
                member = "audit-reader-" + uuid.uuid4().hex
                created = page.request.post(root + "/users", headers=headers, data={"username": member, "password": uuid.uuid4().hex})
                self.assertEqual(created.status, 201)
                access = root + "/projects/" + str(project) + "/roles/user/" + str(created.json()["id"])
                self.assertEqual(page.request.put(access, headers=headers, data={"role": "read"}).status, 204)
                self.assertEqual(page.request.delete(access, headers=headers).status, 204)
                bucket, role = "test-audit-events", "arn:aws:iam::123456789012:role/workspace-audit"
                page.get_by_label("Bucket name").fill(bucket)
                page.get_by_label("Role ARN").fill(role)
                page.get_by_role("button", name="Save destination").click()
                page.get_by_role("button", name="Test destination").click()
                expect(page.get_by_text("Test queued.", exact=False)).to_be_visible()
                deliver(self, bucket, role, member)
                page.get_by_role("button", name="Refresh status").click()
                expect(page.get_by_text("Test file delivered", exact=False)).to_be_visible()
                expect(page.get_by_text("Last delivery", exact=False)).to_be_visible()
                remove = page.get_by_role("button", name="Delete destination")
                page.once("dialog", lambda dialog: dialog.dismiss())
                remove.click()
                expect(remove).to_be_visible()
                page.once("dialog", lambda dialog: dialog.accept())
                remove.click()
                expect(page.get_by_role("button", name="Save destination")).to_be_visible()
            finally:
                browser.close()

    def check_invitations(self, client, root, admin, member, organisation):
        url = root + "/organisations/" + organisation["id"] + "/invitations"
        accept = root + "/invitations/accept"
        name = "invited-" + uuid.uuid4().hex
        payload = {"invitation": {"recipientEmailAddress": name + "@example.org"}}
        self.assertEqual(client.get(url).status, 401)
        self.assertEqual(client.get(url, headers=member).status, 403)
        self.assertEqual(client.post(url, headers=member, data=payload).status, 403)
        for invalid in [{"recipientEmailAddress": "bad"}, {**payload["invitation"], "role": "root"}]:
            self.assertEqual(client.post(url, headers=admin, data={"invitation": invalid}).status, 400)
        for access in [{"teamId": -1, "teamRole": "member"}, {"teamRole": "admin"}, {"teamId": 1},
                       {"projectId": 2, "projectRole": "owner"}, {"projectId": 9999999999}, {"projectRole": "admin"}]:
            invalid = {**payload["invitation"], **access}
            self.assertEqual(client.post(url, headers=admin, data={"invitation": invalid}).status, 400)
        team = client.post(root + "/teams", headers=admin, data={"name": name}).json()["id"]
        project = client.post(root + "/projects", headers=admin, data={"name": name}).json()["id"]
        payload["invitation"].update({"teamId": team, "teamRole": "member", "projectId": project, "projectRole": "read"})
        created = client.post(url, headers=admin, data=payload)
        self.assertEqual(created.status, 201)
        self.assertEqual(created.headers["cache-control"], "no-store")
        invitation, token = created.json()["invitation"], created.json()["invitationToken"]
        self.assertEqual(invitation["role"], "organisation_member")
        self.assertEqual(client.post(url, headers=admin, data=payload).status, 409)
        listing = client.get(url + "?q=" + name.upper() + "&limit=1", headers=admin)
        self.assertNotIn(token, listing.text())
        self.assertEqual(listing.json()["invitations"], [invitation])
        item = url + "/" + invitation["id"]
        self.assertEqual(client.delete(item, headers=member).status, 403)
        signup = {"invitationToken": token, "username": name, "password": uuid.uuid4().hex}
        self.assertEqual(client.post(accept, data={**signup, "role": "admin"}).status, 400)
        self.assertEqual(client.post(accept, data={**signup, "password": "short"}).status, 400)
        self.assertEqual(client.post(accept, data={**signup, "teamRole": "admin"}).status, 400)
        self.assertEqual(client.post(accept, data={**signup, "projectRole": "admin"}).status, 400)
        registered = client.post(accept, data=signup)
        self.assertEqual(registered.status, 201)
        self.assertEqual(registered.json()["role"], "user")
        self.assertEqual(client.post(accept, data=signup).status, 410)
        login = client.post(root + "/login", data={"user": name, "pwd": signup["password"]})
        self.assertEqual(login.status, 200)
        self.assertEqual(client.get(url + "?q=" + name, headers=admin).json()["invitations"], [])
        invited = {"Authorization": "Bearer " + login.json()["accessToken"]}
        self.assertEqual(client.get(root + "/users/self/teams", headers=invited).json()["teams"], [{"id": team, "name": name}])
        self.assertEqual(client.get(f"{root}/projects/{project}/roles", headers=invited).json()["role"], "read")
        self.assertEqual(client.delete(f"{root}/teams/{team}", headers=invited).status, 403)
        self.assertEqual(client.delete(f"{root}/projects/{project}/stub-requests", headers=invited).status, 403)
        payload["invitation"]["recipientEmailAddress"] = "revoked-" + name + "@example.org"
        pending = client.post(url, headers=admin, data=payload).json()
        self.assertEqual(client.delete(url + "/" + pending["invitation"]["id"], headers=admin).status, 204)
        signup["invitationToken"] = pending["invitationToken"]
        self.assertEqual(client.post(accept, data=signup).status, 410)
        # Deletion is reserved for actual project administrators.
        target = f"{root}/mock-apis/{project}"
        self.assertEqual(client.delete(target).status, 401)
        self.assertEqual(client.delete(root + "/mock-apis/0", headers=admin).status, 400)
        self.assertEqual(client.delete(target, headers=member).status, 403)
        self.assertEqual(client.delete(target, headers=invited).status, 403)
        assignment = f"{root}/projects/{project}/roles/user/" + str(registered.json()["id"])
        self.assertEqual(client.put(assignment, headers=admin, data={"role": "write"}).status, 204)
        self.assertEqual(client.delete(target, headers=invited).status, 403)
        self.assertEqual(client.put(assignment, headers=admin, data={"role": "admin"}).status, 204)
        self.assertEqual(client.delete(target, headers=invited).status, 204)
        self.assertEqual(client.delete(target, headers=admin).status, 404)
        self.assertEqual(client.get(f"{root}/teams/{team}", headers=admin).status, 200)

    def check_audit_destination(self, client, root, admin, member):
        url = root + "/organisations/self/audit-destinations"
        target = {"bucket": "supermock-test", "roleArn": "arn:aws:iam::123456789012:role/test-audit"}
        self.assertEqual(client.get(url).status, 401)
        self.assertEqual(client.get(url, headers=member).status, 403)
        self.assertEqual(client.post(url, headers=member, data=target).status, 403)
        self.assertEqual(client.get(url, headers=admin).status, 204)
        self.assertEqual(client.post(url, headers=admin, data={**target, "secret": "ignored"}).status, 400)
        created = client.post(url, headers=admin, data=target)
        self.assertEqual(created.status, 201)
        destination = created.json()
        self.assertEqual(destination["roleArn"], target["roleArn"])
        self.assertEqual(client.get(url, headers=admin).json(), destination)
        self.assertEqual(client.post(url, headers=admin, data=target).status, 409)
        item = url + "/" + destination["id"]
        self.assertEqual(client.post(item + "/test", headers=member).status, 403)
        self.assertEqual(client.delete(item, headers=member).status, 403)
        self.assertEqual(client.post(item + "/test", headers=admin).status, 202)
        self.assertIn("testRequestedAt", client.get(url, headers=admin).json())
        self.assertEqual(client.delete(item, headers=admin).status, 204)
        self.assertEqual(client.delete(item, headers=admin).status, 404)
        self.assertEqual(client.get(url, headers=admin).status, 204)

    def check_mock_auth_ui(self, operator, ui, project, project_url, headers):
        operator.goto(ui + "/project/" + str(project))
        operator.get_by_role("button", name="Project access", exact=True).click()
        operator.get_by_role("button", name="HTTP mock authentication").click()
        operator.get_by_label("Mock username").fill("robot")
        password = operator.get_by_label("New mock password")
        password.fill(uuid.uuid4().hex)
        operator.get_by_role("button", name="Enable HTTP Basic").click()
        expect(operator.get_by_text("HTTP Basic enabled for robot")).to_be_visible()
        expect(password).to_have_value("")
        settings = project_url + "/settings/mock-auth"
        self.assertEqual(operator.request.get(settings, headers=headers).json(), {"type": "basic", "username": "robot"})
        if os.environ.get("SUPERMOCK_E2E_MOCK_HEADER"):
            operator.get_by_label("Authentication method").select_option("header")
            expected = operator.get_by_label("Expected header value")
            expected.fill(uuid.uuid4().hex)
            operator.get_by_role("button", name="Replace credentials").click()
            expect(operator.get_by_text("Header match enabled for X-Api-Key")).to_be_visible()
            expect(expected).to_have_value("")
            self.assertEqual(operator.request.get(settings, headers=headers).json(), {"type": "header", "header": "X-Api-Key"})
        if os.environ.get("SUPERMOCK_E2E_MOCK_OIDC"):
            issuer = "https://127.0.0.1:58443"
            operator.get_by_label("Authentication method").select_option("oidc")
            operator.get_by_label("Issuer URL").fill(issuer)
            operator.get_by_label("Required audiences").fill("orders\nstock")
            operator.get_by_role("button", name="Save OpenID Connect").click()
            expect(operator.get_by_text("OpenID Connect enabled for " + issuer + " via Authorization")).to_be_visible()
            policy = {"type": "oidc", "issuer": issuer, "header": "Authorization", "audiences": ["orders", "stock"]}
            self.assertEqual(operator.request.get(settings, headers=headers).json(), policy)
            token_page = operator.context.browser.new_page()
            token = token_page.goto(issuer + "/mock-client-token").json()["access_token"]
            token_page.close()
            stub = {"name": "caller", "request": {"method": "GET", "urlPath": "/orders"}, "response": {"body": "ok"}}
            created = operator.request.post(project_url + "/wiremock/recordings?duplicatePolicy=overwrite", headers=headers, data=stub)
            self.assertEqual(created.status, 200)
            url = project_url.replace("/api/v1/projects/", "/projects/") + "/orders"
            self.assertEqual(operator.request.get(url, headers=headers).status, 401)
            caller = {"Authorization": "Bearer " + token}
            self.assertEqual(operator.request.get(url, headers=caller).text(), "ok")
            policy["audiences"].append("accounting")
            self.assertEqual(operator.request.put(settings, headers=headers, data=policy).status, 200)
            self.assertEqual(operator.request.get(url, headers=caller).status, 401)
        operator.once("dialog", lambda dialog: dialog.accept())
        operator.get_by_role("button", name="Disable authentication").click()
        expect(operator.get_by_role("button", name="Enable HTTP Basic")).to_be_visible()
        self.assertEqual(operator.request.get(settings, headers=headers).json(), {"type": "none"})

    def check_mock_auth(self, client, project_url, member):
        settings = project_url + "/settings/mock-auth"
        url = project_url.replace("/api/v1/projects/", "/projects/") + "/scheduled"
        self.assertEqual(client.get(settings, headers=member).json(), {"type": "none"})
        self.assertEqual(client.get(url).text(), "ok")
        request = {"type": "basic", "username": "robot"}
        self.assertEqual(client.put(settings, headers=member, data=request).status, 400)
        secret = uuid.uuid4().hex
        saved = client.put(settings, headers=member, data={**request, "password": secret})
        self.assertEqual(saved.status, 200)
        self.assertEqual(saved.json(), request)
        self.assertEqual(client.get(settings, headers=member).json(), request)
        denied = client.get(url)
        self.assertEqual(denied.status, 401)
        self.assertTrue(denied.headers["www-authenticate"].startswith("Basic "))
        self.assertEqual(client.get(url, headers=member).status, 401)
        credentials = base64.b64encode(("robot:" + secret).encode()).decode()
        self.assertEqual(client.get(url, headers={"Authorization": "Basic " + credentials}).text(), "ok")
        if os.environ.get("SUPERMOCK_E2E_MOCK_HEADER"):
            rule = {"type": "header", "header": "X-Caller"}
            self.assertEqual(client.put(settings, headers=member, data={**rule, "matcher": {"matches": "["}}).status, 400)
            self.assertEqual(client.get(settings, headers=member).json(), request)
            saved = client.put(settings, headers=member, data={**rule, "matcher": {"equalTo": secret}})
            self.assertEqual(saved.status, 200)
            self.assertEqual(saved.json(), rule)
            self.assertEqual(client.get(url, headers={"Authorization": "Basic " + credentials}).status, 401)
            self.assertEqual(client.get(url, headers={"X-Caller": "incorrect"}).status, 401)
            self.assertEqual(client.get(url, headers={"x-caller": secret}).text(), "ok")
        self.assertEqual(client.delete(settings, headers=member).status, 204)
        self.assertEqual(client.get(url).text(), "ok")

    def check_recorded_mappings(self, client, url, auth):
        def record(policy, name, path, body, expected=200):
            payload = {"name": name, "request": {"method": "GET", "urlPath": path},
                       "response": {"status": 200, "body": body}}
            result = client.post(url + "/recordings?duplicatePolicy=" + policy, headers=auth, data=payload)
            self.assertEqual(result.status, expected, result.text())
            if expected == 200:
                return result.json()["changed"]

        def read():
            result = client.get(url, headers=auth)
            self.assertEqual(result.status, 200, result.text())
            return {item["name"]: item for item in result.json()["mappings"]}

        original = read()["scheduled"]
        self.assertEqual(record("ignore", "first", "/a", "1"), 1)
        self.assertEqual(record("ignore", "second", "/a", "2"), 0)
        self.assertEqual(read()["first"]["response"]["body"], "1")
        self.assertEqual(record("overwrite", "second", "/a", "2"), 1)
        self.assertEqual(record("create_new", "second", "/a", "3"), 1)
        saved = read()
        self.assertEqual(saved["first"]["response"]["body"], "2")
        self.assertLess(saved["second"]["priority"], saved["first"]["priority"])
        record("overwrite", "ambiguous", "/a", "4", 409)
        self.assertEqual(read(), saved)
        policy = "create_scenarios&session=" + str(uuid.uuid4())
        self.assertEqual(record(policy, "start", "/b", "start"), 1)
        self.assertEqual(record(policy, "end", "/b", "end"), 2)
        saved = read()
        self.assertEqual(saved["scheduled"], original)
        self.assertEqual(saved["start"]["scenarioName"], saved["end"]["scenarioName"])
        self.assertEqual(saved["start"]["newScenarioState"], saved["end"]["requiredScenarioState"])

    def check_source_access(self, page, ui, api, project, auth):
        if not os.environ.get("SUPERMOCK_E2E_MULTI_USER"):
            return
        root = api + "/api/v1"
        username, password = "reader-" + uuid.uuid4().hex, uuid.uuid4().hex
        admin = page.context.new_page()
        admin.goto(ui + "/projects")
        admin.get_by_role("button", name="Users", exact=True).click()
        admin.get_by_label("New username", exact=True).fill(username)
        admin.get_by_label("New password", exact=True).fill(password)
        with admin.expect_response(lambda r: r.url == root + "/users" and r.request.method == "POST") as created:
            admin.get_by_role("button", name="Create account", exact=True).click()
        self.assertEqual(created.value.status, 201)
        expect(admin.get_by_text("Created " + username + ".", exact=True)).to_be_visible()
        expect(admin.get_by_label("New password", exact=True)).to_have_value("")
        expect(admin.get_by_text(username + " · user", exact=True)).to_be_visible()
        admin.get_by_label("Username or shared email contains", exact=True).fill(username.upper())
        with admin.expect_response(lambda r: "q=" + username.upper() in r.url) as searched:
            admin.get_by_role("button", name="Find users", exact=True).click()
        self.assertEqual(searched.value.json()["meta"]["total"], 1)
        admin.get_by_role("button", name="Users", exact=True).click()
        login = page.request.post(root + "/login", data={"user": username, "pwd": password})
        user = {"Authorization": "Bearer " + login.json()["accessToken"]}
        self.assertEqual(page.request.get(root + "/teams", headers=user).status, 200)
        self.assertEqual(page.request.get(f"{root}/projects/{project}/jwt-settings?includeSecret=true", headers=user).status, 403)
        self.assertEqual(page.request.get(root + "/projects/" + str(project), headers=user).status, 403)
        url = root + "/data-sources"
        self.assertEqual(page.request.get(url, headers=user).json(), [])
        admin.get_by_role("button", name="Teams", exact=True).click()
        team = "QA-" + uuid.uuid4().hex
        admin.get_by_label("Team name", exact=True).fill(team)
        admin.get_by_role("button", name="Create team").click()
        admin.get_by_text(team + " (1)", exact=True).click()
        member = admin.get_by_role("checkbox", name=username)
        member.click()
        expect(member).to_be_checked()
        expect(admin.get_by_text(team + " (2)", exact=True)).to_be_visible()
        sharing = page.context.new_page()
        sharing.goto(f"{ui}/project/{project}")
        sharing.get_by_role("button", name="Project access", exact=True).click()
        sharing.get_by_label("Find recipient").fill(team)
        team_role = sharing.get_by_role("combobox", name="team · " + team, exact=True)
        team_role.select_option("read")
        expect(team_role).to_have_value("read")
        project_url = f"{root}/projects/{project}"
        self.assertEqual(page.request.get(project_url + "/stub", headers=user).status, 200)
        self.assertEqual(page.request.delete(project_url + "/stub-requests", headers=user).status, 403)
        self.assertEqual(page.request.get(url, headers=user).json(), [])
        sharing.get_by_label("Find recipient").fill(username)
        user_role = sharing.get_by_role("combobox", name="user · " + username, exact=True)
        user_role.select_option("write")
        expect(user_role).to_have_value("write")
        self.assertEqual(page.request.get(project_url + "/roles", headers=user).json()["role"], "write")
        user_role.select_option("")
        expect(user_role).to_have_value("")
        self.assertEqual(page.request.get(project_url + "/roles", headers=user).json()["role"], "read")
        sharing.get_by_label("Find recipient").fill(team)
        team_role.select_option("")
        expect(team_role).to_have_value("")
        self.assertEqual(page.request.get(project_url, headers=user).status, 403)
        sharing.close()
        with admin.expect_response(lambda r: r.url.startswith(url + "?")) as directory:
            admin.get_by_role("button", name="Data source access", exact=True).click()
        self.assertTrue(directory.value.ok, directory.value.status)
        self.assertGreaterEqual(directory.value.json()["meta"]["total"], 1)
        admin.get_by_label("Source name contains").fill("InVeNtOrY")
        with admin.expect_response(lambda r: "q=InVeNtOrY" in r.url) as filtered:
            admin.get_by_role("button", name="Find sources").click()
        self.assertTrue(any(e["name"] == "inventory" for e in filtered.value.json()["dataSources"]))
        admin.get_by_role("combobox", name="Data source", exact=True).select_option(label=f"Project {project} · inventory (csv)")
        expect(admin.get_by_text("Columns (1)", exact=True)).to_be_visible()
        admin.get_by_role("button", name="Preview 10 rows", exact=True).click()
        expect(admin.locator("pre")).to_contain_text('"item": "private-sample"')
        admin.get_by_role("button", name="Read CSV").click()
        expect(admin.locator("pre")).to_contain_text("private-sample")
        role = admin.get_by_role("combobox", name="team · " + team, exact=True)
        role.select_option("viewer")
        expect(role).to_have_value("viewer")
        entries = page.request.get(url, headers=user).json()
        self.assertEqual(len(entries), 1)
        own_sources = root + "/users/self/data-sources"
        member_sources = root + "/users/" + str(created.value.json()["id"]) + "/data-sources"
        self.assertEqual(page.request.get(own_sources, headers=user).json()["dataSources"], entries)
        by_admin = page.request.get(member_sources + "?q=INVENTORY&limit=1", headers=auth).json()
        self.assertEqual(by_admin["dataSources"], entries)
        self.assertEqual(by_admin["meta"]["total"], 1)
        self.assertEqual(page.request.get(own_sources + "?page=2", headers=user).json()["dataSources"], [])
        self.assertEqual(page.request.get(own_sources + "?limit=0", headers=user).status, 400)
        self.assertEqual(page.request.get(root + "/users/999999/data-sources", headers=user).status, 403)
        item = url + "/" + str(entries[0]["id"])
        self.assertEqual(page.request.get(item, headers=user).text(), "item\nprivate-sample\n")
        self.assertEqual(page.request.put(item, headers=user, data={"name": "denied"}).status, 403)
        self.assertEqual(page.request.get(item + "/roles", headers=user).status, 403)
        details = page.request.get(item + "?data-view=none", headers=user).json()["dataSource"]
        self.assertEqual(details["columnsMetadata"][0]["name"], "item")
        self.assertNotIn("rows", details)
        direct = admin.get_by_role("combobox", name="user · " + username, exact=True)
        direct.select_option("editor")
        expect(direct).to_have_value("editor")
        self.assertEqual(page.request.get(url, headers=user).json()[0]["role"], "editor")
        member.click()
        expect(member).not_to_be_checked()
        expect(admin.get_by_text(team + " (1)", exact=True)).to_be_visible()
        self.assertEqual(page.request.get(item, headers=user).status, 200)
        direct.select_option("")
        expect(direct).to_have_value("")
        self.assertEqual(page.request.get(item, headers=user).status, 404)
        self.assertEqual(page.request.get(item + "/metadata?data-view=preview", headers=user).status, 404)
        self.assertEqual(page.request.get(url, headers=user).json(), [])
        self.assertEqual(page.request.get(member_sources, headers=auth).json()["dataSources"], [])
        admin.close()

    def check_webhook_editor(self, page, ui, api, project):
        origin = os.environ.get("SUPERMOCK_E2E_WEBHOOK_ORIGIN")
        registry = f"{api}/api/v1/projects/{project}/stub"
        auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
        key = uuid.uuid4().hex
        target = "/callback/" + key
        if origin:
            receiver = {"name": "Receive callback", "method": "PATCH", "type": "text", "path": target,
                        "response_status": 201, "response_body": "receipt issued", "request_conditions": {"stateOperations": [
                            {"operation": "SET", "context": key, "key": "received", "value": "{{request.headers.X-Label}}/{{request.body}}"}]}}
            reader = {"name": "Read callback", "method": "GET", "type": "template", "path": target,
                      "response_body": "{{state 'received' context='" + key + "'}}"}
            for stub in (receiver, reader):
                result = page.request.post(registry, headers=auth, data=stub)
                self.assertTrue(result.ok, result.text())
        page.goto(f"{ui}/project/{project}/rest/stubs/create")
        page.get_by_label("Stub name").fill("Webhook editor workflow")
        page.get_by_label("Request path", exact=True).fill("/notify")
        page.get_by_label("Response body", exact=True).fill('{"accepted":true}')
        page.locator("details.request-conditions > summary").click()
        page.get_by_label(re.compile("^Request conditions")).fill(json.dumps({"stateOperations": [
            {"operation": "SET_VARIABLE", "key": "label", "value": "booked"},
            {"operation": "SET", "key": "status", "context": key, "value": "{{request.query.item}}"}]}))
        expression = "{{neq request.query.item.[0] 'skip'}}"
        page.get_by_role("button", name="Expression matcher", exact=True).click()
        page.get_by_label("Request match expression").fill(expression)
        page.get_by_role("button", name="Add webhook", exact=True).click()
        hook = page.get_by_role("group", name="Webhook 1", exact=True)
        hook.get_by_label("Webhook method").fill("PATCH")
        url = (origin or "https://callbacks.example.test") + f"/projects/{project}" + target
        hook.get_by_label("Webhook URL").fill(url)
        hook.get_by_role("button", name="Add webhook header").click()
        hook.get_by_label("Header name").fill("X-Label")
        hook.get_by_label("Header value").fill("{{label}}")
        hook.get_by_label("Webhook body").fill("{{originalRequest.method}}/{{state 'status' context='" + key + "'}}")
        hook.get_by_label("Webhook delay").select_option("fixed")
        hook.get_by_label("Fixed distribution delay (ms)").fill("25")
        with page.expect_response(lambda r: r.url == registry and r.request.method == "POST") as saved:
            page.locator('form.stub-form button[type="submit"]').click()
        self.assertTrue(saved.value.ok, saved.value.text())
        stub_id = saved.value.json()["id"]
        page.wait_for_url(f"**/rest/stubs/{stub_id}")
        page.reload()
        expect(hook.get_by_label("Webhook URL")).to_have_value(url)
        expect(page.get_by_label("Request match expression")).to_have_value(expression)
        self.assertEqual(page.request.get(f"{api}/projects/{project}/notify?item=skip").status, 404)
        expect(hook.get_by_label("Header value")).to_have_value("{{label}}")
        if origin:
            result = page.request.get(f"{api}/projects/{project}/notify?item=pen")
            self.assertEqual(result.json(), {"accepted": True})
            received = ""
            deadline = time.monotonic() + 5
            while time.monotonic() < deadline:
                received = page.request.get(f"{api}/projects/{project}" + target).text()
                if received == "booked/GET/pen":
                    break
                time.sleep(.05)
            self.assertEqual(received, "booked/GET/pen")
            page.goto(f"{ui}/project/{project}/rest/stubs#manage")
            page.get_by_role("button", name="Show request log").click()
            page.get_by_text("Webhook deliveries", exact=True).click()
            expect(page.get_by_text(re.compile("PATCH .*response received .*HTTP 201"))).to_be_visible()
            expect(page.get_by_text("Recorded webhook messages", exact=True)).to_have_count(0)
            settings_url = f"{api}/api/v1/projects/{project}/journal-settings"
            with page.expect_response(lambda r: r.url == settings_url and r.request.method == "PUT") as saved_settings:
                page.get_by_label(re.compile("^Record webhook requests")).check()
            self.assertTrue(saved_settings.value.json()["recordWebhookTraffic"])
            self.assertTrue(page.request.put(settings_url, headers=auth, data={"headerNames":["X-Label"], "recordUrl":True}).ok)
            result = page.request.get(f"{api}/projects/{project}/notify?item=notebook")
            self.assertTrue(result.ok)
            page.reload()
            page.get_by_role("button", name="Show request log").click()
            # Both deliveries may have the same timestamp. Only the second captured traffic.
            deliveries = page.locator("details").filter(has=page.get_by_text("Webhook deliveries", exact=True))
            expect(deliveries).to_have_count(2)
            recorded = deliveries.filter(has=page.get_by_text("Recorded webhook messages", exact=True))
            expect(recorded).to_have_count(1)
            recorded.get_by_text("Webhook deliveries", exact=True).click()
            recorded.get_by_text("Recorded webhook messages", exact=True).click()
            sent = recorded.get_by_role("region", name="Outgoing request")
            expect(sent.get_by_text(url, exact=True)).to_be_visible()
            expect(sent.get_by_text("booked", exact=True)).to_be_visible()
            expect(sent.get_by_text("GET/notebook", exact=True)).to_be_visible()
            expect(recorded.get_by_role("region", name="Received response").get_by_text("receipt issued")).to_be_visible()
            page.goto(f"{ui}/project/{project}/rest/stubs/{stub_id}")
        hook.get_by_role("button", name="Remove webhook 1").click()
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url == f"{registry}/{stub_id}") as removed:
            page.get_by_role("button", name="Save", exact=True).click()
        self.assertTrue(removed.value.ok, removed.value.text())
        conditions = page.request.get(f"{registry}/{stub_id}", headers=auth).json()["request_conditions"]
        self.assertNotIn("webhooks", conditions)
        self.assertEqual(conditions["expression"], expression)
        self.assertEqual(len(conditions["stateOperations"]), 2)

    def check_expression_diagnostics(self, page, ui, api, project):
        auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
        settings = f"{api}/api/v1/projects/{project}/journal-settings"
        registry = f"{api}/api/v1/projects/{project}/stub"
        path = "/diagnostics-" + uuid.uuid4().hex
        stub = {"name": "Debug expression", "path": path, "method": "GET", "type": "text",
                "request_conditions": {"expression": "value={{request.query.q.[0]}}"}}
        created = page.request.post(registry, headers=auth, data=stub)
        self.assertTrue(created.ok, created.text())
        page.goto(f"{ui}/project/{project}/rest/stubs#manage")
        page.get_by_role("button", name="Show request log").click()
        toggle = page.get_by_label("Record non-boolean request expression output")
        expect(toggle).not_to_be_checked()
        with page.expect_response(lambda r: r.url == settings and r.request.method == "PUT") as enabled:
            toggle.check()
        self.assertTrue(enabled.value.json()["recordExpressionOutput"])
        self.assertEqual(page.request.get(f"{api}/projects/{project}{path}", params={"q":"example"}).status, 404)
        page.reload()
        page.get_by_role("button", name="Show request log").click()
        page.get_by_label("Log path", exact=True).fill(path)
        row = page.get_by_text(re.compile(re.escape(path) + " · 404 unmatched")).locator("..")
        row.get_by_text("Recorded request data", exact=True).click()
        output = row.get_by_role("region", name="Request expression output")
        expect(output.get_by_text("Stub " + str(created.json()["id"]), exact=True)).to_be_visible()
        expect(output.get_by_text("value=example", exact=True)).to_be_visible()
        with page.expect_response(lambda r: r.url == settings and r.request.method == "PUT"):
            toggle.uncheck()
        self.assertTrue(page.request.delete(f"{registry}/{created.json()['id']}", headers=auth).ok)

    def check_oidc_portal(self, browser, operator, ui, project, api, headers, user_id):
        editor = operator.context.new_page()
        visitor = browser.new_page()
        grant = api + "/roles/user/" + user_id
        try:
            editor.goto(f"{ui}/project/{project}/rest/stubs#manage")
            editor.get_by_role("button", name="OpenAPI validation", exact=True).click()
            editor.get_by_role("button", name="Edit saved document").click()
            editor.get_by_label("OpenAPI document", exact=True).fill(json.dumps({
                "openapi": "3.0.3", "info": {"title": "Private catalogue", "version": "1"}, "paths": {}}))
            editor.get_by_label("Enable API documentation").check()
            editor.get_by_label("Documentation access").select_option("OIDC")
            editor.get_by_role("button", name="Save document", exact=True).click()
            route = f"/portal/{project}"
            expect(editor.get_by_role("link", name="Open SSO documentation")).to_have_attribute("href", route)
            editor.reload()
            editor.get_by_role("button", name="OpenAPI validation", exact=True).click()
            expect(editor.get_by_label("Documentation access")).to_have_value("OIDC")
            self.assertEqual(editor.request.put(grant, headers=headers, data={"role": "read"}).status, 204)
            visitor.goto(ui + route)
            expect(visitor.locator("iframe")).to_have_count(0)
            visitor.get_by_role("button", name="Sign in with SSO").click()
            reference = visitor.frame_locator('iframe[title="API reference"]')
            expect(reference.get_by_role("heading", name="Private catalogue", exact=True)).to_be_visible()
            expect(visitor).to_have_url(ui + route)
            visitor.reload()
            expect(reference.get_by_role("heading", name="Private catalogue", exact=True)).to_be_visible()
            self.assertEqual(editor.request.delete(grant, headers=headers).status, 204)
            visitor.reload()
            expect(visitor.get_by_role("alert")).to_contain_text("read access")
            expect(visitor.locator("iframe")).to_have_count(0)
            self.assertEqual(editor.request.delete(api + "/openapi-contract", headers=headers).status, 204)
        finally:
            visitor.close()
            editor.close()

    def check_openapi_generation(self, page, ui, api, project):
        auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
        route = "/spec-generation"
        doc = {"openapi": "3.0.3", "info": {"title": "Stock", "version": "1"}, "paths": {
            route: {"get": {"operationId": "generatedStock", "responses": {"200": {"description": "Stock",
                "content": {"text/plain": {"example": "initial stock"}}}}}}}}
        endpoint = f"{api}/api/v1/projects/{project}/openapi-contract"
        page.goto(f"{ui}/project/{project}/rest/stubs#manage")
        page.get_by_role("button", name="OpenAPI validation", exact=True).click()
        page.get_by_role("button", name="Edit saved document").click()
        editor = page.get_by_label("OpenAPI document", exact=True)
        if os.environ.get("SUPERMOCK_E2E_GIT_SETTINGS"):
            page.get_by_text("Git repository settings", exact=True).click()
            page.get_by_label("SSH repository").fill("git@example.invalid:team/api.git")
            page.get_by_label("OpenAPI file in repository").fill("specs/billing.yaml")
            with page.expect_response(lambda r: r.request.method == "PUT" and "/openapi-git" in r.url) as git_saved:
                page.get_by_role("button", name="Save Git settings").click()
            self.assertEqual(git_saved.value.status, 200, git_saved.value.text())
            self.assertEqual(set(git_saved.value.json()), {"repository", "branch", "file", "revision", "publicKey"})
            expect(page.get_by_label("Public deploy key")).to_have_value(re.compile("^ssh-ed25519 "))
            with page.expect_response(lambda r: r.request.method == "POST" and "/openapi-git" in r.url) as probe:
                page.get_by_role("button", name="Test Git connection").click()
            self.assertEqual(probe.value.status, 422)
            self.assertIn("SUPERMOCK_GIT_KNOWN_HOSTS", probe.value.text())
            page.once("dialog", lambda d: d.accept())
            page.get_by_role("button", name="Disconnect Git").click()
            expect(page.get_by_text("Git disconnected.", exact=True)).to_be_visible()
            expect(page.get_by_label("SSH repository")).to_have_value("")
            key_name = "billing-" + uuid.uuid4().hex
            page.get_by_label("SSH repository").fill("git@example.invalid:team/api.git")
            page.get_by_role("button", name="Browse SSH keys").click()
            page.get_by_label("New key name").fill(key_name)
            with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/git-keys")) as created:
                page.get_by_role("button", name="Create shared key").click()
            self.assertEqual(created.value.status, 201, created.value.text())
            key = created.value.json()
            expect(page.get_by_label("Public SSH key for " + key_name)).to_have_value(key["publicKey"])
            page.get_by_label("Rename " + key_name).fill(key_name + "-new")
            page.get_by_role("button", name="Save key name", exact=True).click()
            page.get_by_role("button", name="Use key · " + key_name + "-new", exact=True).click()
            expect(page.get_by_label("SSH repository")).not_to_be_editable()
            expect(page.get_by_label("Selected public key")).to_have_value(key["publicKey"])
            with page.expect_response(lambda r: r.request.method == "PUT" and "/openapi-git" in r.url) as linked:
                page.get_by_role("button", name="Save Git settings").click()
            self.assertEqual(linked.value.json()["keyId"], key["id"])
            expect(page.get_by_label("Public deploy key")).to_have_value(key["publicKey"])
            page.once("dialog", lambda d: d.accept())
            page.get_by_role("button", name="Disconnect Git").click()
            expect(page.get_by_text("Git disconnected.", exact=True)).to_be_visible()
            page.get_by_role("button", name="Browse SSH keys").click()
            page.get_by_label("Search SSH keys").fill(key_name)
            page.once("dialog", lambda d: d.accept())
            with page.expect_response(lambda r: r.request.method == "DELETE" and r.url.endswith("/git-keys/" + key["id"])) as removed:
                page.get_by_role("button", name="Delete " + key_name + "-new", exact=True).click()
            self.assertEqual(removed.value.status, 204)
            expect(page.get_by_text("No matching SSH keys.", exact=True)).to_be_visible()
            page.get_by_role("button", name="Browse SSH keys").click()
        toggle = page.get_by_label("Update generated stubs when saving this contract")
        expect(toggle).not_to_be_checked()
        toggle.check()
        def save(text):
            editor.fill(text)
            with page.expect_response(lambda r: r.url.split("?")[0] == endpoint and r.request.method == "PUT") as saved:
                page.get_by_role("button", name="Save document").click()
            self.assertEqual(saved.value.status, 204, saved.value.text())
        save(json.dumps(doc))
        expect(page.get_by_text("generatedStock", exact=True)).to_be_visible()
        mock = f"{api}/projects/{project}" + route
        self.assertEqual(page.request.get(mock).text(), "initial stock")
        responses = doc["paths"][route]["get"]["responses"]
        responses["200"]["content"]["application/json"] = {"example": {"qty": 3}}
        responses["304"] = {"description": "Not modified"}
        save(json.dumps(doc).replace("initial stock", "revised stock"))
        self.assertEqual(page.request.get(mock, headers={"Accept": "text/plain"}).text(), "revised stock")
        self.assertEqual(page.request.get(mock).json(), {"qty": 3})
        preferred = page.request.get(mock, headers={"Accept": "application/json;q=0, */*;q=0.8"})
        self.assertEqual((preferred.text(), preferred.headers.get("vary")), ("revised stock", "Accept"))
        excluded = page.request.get(mock, headers={"Accept": "application/json;q=0, text/*;q=0"})
        self.assertEqual(excluded.status, 404)
        cached = page.request.get(mock, headers={"If-None-Match": "12345"})
        self.assertEqual((cached.status, cached.body()), (304, b""))
        moved = route + "-v2"
        doc["paths"][moved] = doc["paths"].pop(route)
        save(json.dumps(doc))
        self.assertEqual(page.request.get(f"{api}/projects/{project}" + moved, headers={"Accept":"text/plain"}).text(), "initial stock")
        doc["paths"] = {}
        save(json.dumps(doc))
        expect(page.get_by_text(re.compile("^generatedStock")).first).to_be_visible()
        for suffix, code in (("class", "2XX"), ("default", "default")):
            value = "from " + code
            example_path = route + "-" + suffix
            doc["paths"][example_path] = {"get": {"responses": {code: {"description": value,
                "content": {"text/plain": {"schema": {"type": "string", "enum": [value]}}}}}}}
        save(json.dumps(doc))
        for suffix, value in (("class", "from 2XX"), ("default", "from default")):
            response = page.request.get(f"{api}/projects/{project}{route}-{suffix}")
            self.assertEqual((response.status, response.text()), (200, value))
        examples_path = route + "-examples"
        examples = {"blue": {"value": "blue stock"}, "green": {"value": "green stock"}}
        doc["paths"][examples_path] = {"get": {"operationId": "stockExamples", "responses": {"200": {
            "description": "Samples", "content": {"text/plain": {"examples": examples}}}}}}
        save(json.dumps(doc))
        registry = f"{api}/api/v1/projects/{project}/stub"
        def example_ids():
            rows = page.request.get(registry, headers=auth).json()
            return {row["name"]: row["id"] for row in rows if row["path"] == examples_path}
        before = example_ids()
        examples["azure"] = examples.pop("blue")
        save(json.dumps(doc))
        self.assertEqual(example_ids(), {"stockExamples_azure": before["stockExamples_blue"],
                                         "stockExamples_green": before["stockExamples_green"]})
        error_route = route + "-order"
        doc["paths"][error_route] = {"post": {
            "requestBody": {"required": True, "content": {"application/json": {"schema": {
                "type": "object", "required": ["quantity"], "properties": {"quantity": {"type": "integer", "minimum": 1}}}}}},
            "parameters": [{"name": "X-Site", "in": "header", "required": True, "example": "east", "schema": {"type": "string"}}],
            "responses": {"201": {"description": "Created", "content": {"text/plain": {"example": "created"}}},
                          "400": {"description": "Bad request", "content": {"text/plain": {"example": "missing site and order"}}},
                          "422": {"description": "Invalid order", "content": {"text/plain": {"example": "invalid order"}}}}}}
        accepted_route = route + "-accepted"
        doc["paths"][accepted_route] = {"post": {"responses": {"202": {"description": "Queued"}}}}
        header_route = route + "-region"
        doc["paths"][header_route] = {"get": {
            "parameters": [{"name": "X-Region", "in": "header", "required": True,
                            "schema": {"type": "string"}, "example": "east"}],
            "responses": {"200": {"description": "Regional stock",
                "headers": {"X-Stock-Revision": {"required": True, "schema": {"type": "integer", "enum": [7]}}},
                "content": {
                "text/plain": {"example": "east stock"}}}}}}
        save(json.dumps(doc))
        target = f"{api}/projects/{project}{header_route}"
        accepted = page.request.post(f"{api}/projects/{project}{accepted_route}")
        self.assertEqual((accepted.status, accepted.body(), accepted.headers.get("content-type")), (202, b"", None))
        regional = page.request.get(target, headers={"X-Region": "east"})
        self.assertEqual((regional.status, regional.text(), regional.headers.get("x-stock-revision")), (200, "east stock", "7"))
        self.assertEqual(page.request.get(target, headers={"X-Region": "west"}).status, 404)
        reverse = page.get_by_label("Update this contract when saving REST stubs")
        expect(reverse).not_to_be_checked()
        reverse.check()
        defaults = page.get_by_label("Generate a fallback stub for each operation with a 2xx response")
        expect(defaults).not_to_be_checked()
        defaults.check()
        publication = page.get_by_label("Enable API documentation")
        expect(publication).not_to_be_checked()
        public_url = f"{api}/api/v1/public/openapi/{project}"
        self.assertEqual(page.request.get(public_url).status, 404)
        publication.check()
        save(json.dumps(doc))
        public_link = page.get_by_role("link", name="Open public documentation")
        expect(public_link).to_have_attribute("href", public_url)
        with page.expect_popup() as opened:
            public_link.click()
        reference = opened.value
        expect(reference.get_by_role("heading", name="Stock", exact=True)).to_be_visible()
        reference.locator("summary").filter(has_text=header_route).click()
        expect(reference.get_by_text("east stock", exact=True)).to_be_visible()
        reference.close()
        regional_default = page.request.get(target, headers={"X-Region": "west"})
        self.assertEqual((regional_default.status, regional_default.text()), (200, "east stock"))
        def snapshot():
            return page.request.get(endpoint, params={"view": "editor"}, headers=auth).json()
        stale = snapshot()
        self.assertTrue(stale["generateDocument"] and stale["generateStubs"] and stale["generateDefaults"])
        def order_fallback():
            rows = page.request.get(registry, headers=auth).json()
            return [s["id"] for s in rows if s["path"] == error_route and s["name"].endswith(" [fallback]")]
        order_ids = order_fallback()
        self.assertEqual(len(order_ids), 1)
        prototype = {"name": "Invoice", "path": "/invoice", "method": "GET", "type": "json",
                     "response_body": '{"qty":1}'}
        created = page.request.post(registry, headers=auth, data=prototype)
        self.assertTrue(created.ok, created.text())
        stub_id = created.json()["id"]
        self.assertEqual(page.request.get(f"{api}/projects/{project}/invoice").json(), {"qty": 1})
        self.assertEqual(page.request.put(endpoint, headers=auth, params={"revision": stale["revision"]},
                                          data=stale["document"]).status, 409)
        prototype["response_body"] = '{"qty":2,"paid":true}'
        updated = page.request.put(f"{registry}/{stub_id}", headers=auth, data=prototype)
        self.assertTrue(updated.ok, updated.text())
        fresh = snapshot()
        operation = json.loads(fresh["document"])["paths"]["/invoice"]["get"]
        media = operation["responses"]["200"]["content"]["application/json"]
        self.assertEqual(media["examples"][f"stub-{stub_id}"]["value"], {"qty": 2, "paid": True})
        self.assertEqual(media["schema"]["properties"]["paid"]["type"], "boolean")
        resaved = page.request.put(endpoint, headers=auth, params={"revision": fresh["revision"]},
                                   data=fresh["document"])
        self.assertEqual(resaved.status, 204, resaved.text())
        invoices = [s["id"] for s in page.request.get(registry, headers=auth).json() if s["path"] == "/invoice"]
        self.assertEqual(invoices, [stub_id])
        self.assertTrue(snapshot()["generateDefaults"])
        self.assertEqual(order_fallback(), order_ids)
        public = page.request.get(public_url)
        self.assertEqual(public.status, 200)
        self.assertIn("/invoice", public.text())
        self.assertIn("paid", public.text())
        revoke = page.request.put(endpoint, headers=auth,
                                  params={"revision": snapshot()["revision"], "publicDocumentation": "false"},
                                  data=fresh["document"])
        self.assertEqual(revoke.status, 204, revoke.text())
        self.assertEqual(page.request.get(public_url).status, 404)
        self.assertTrue(snapshot()["enabled"])
        self.assertEqual(page.request.delete(endpoint, headers=auth).status, 204)
        order_url = f"{api}/projects/{project}{error_route}"
        good = page.request.post(order_url, data={"quantity": 1}, headers={"X-Site": "east"})
        self.assertEqual((good.status, good.text()), (201, "created"))
        fallback = page.request.post(order_url, data={"quantity": 3}, headers={"X-Site": "west"})
        self.assertEqual((fallback.status, fallback.text()), (201, "created"))
        bad = page.request.post(order_url)
        self.assertEqual((bad.status, bad.text()), (400, "missing site and order"))
        for response in (page.request.post(order_url, data={"quantity": 0}, headers={"X-Site": "east"}),
                         page.request.post(order_url, headers={"X-Site": "east"})):
            self.assertEqual((response.status, response.text()), (422, "invalid order"))
        self.assertEqual(page.request.get(mock, headers={"Accept": "text/plain"}).text(), "revised stock")
        self.assertEqual(page.request.get(f"{api}/projects/{project}" + moved, headers={"Accept":"text/plain"}).text(), "initial stock")

    def check_typed_csv(self, page, api, project, auth, recipient):
        name = "stock-values"
        target = f"{api}/api/v1/projects/{project}/csv-sources/{name}"
        content = b"\xef\xbb\xbfsku,qty,active\r\n001,10,true\r\n002,2,false\r\n003,,false\r\n"
        page.get_by_label("Source name", exact=True).fill(name)
        page.get_by_label("CSV file", exact=True).set_input_files({
            "name": "stock.csv", "mimeType": "text/csv", "buffer": content})
        page.get_by_label("Set column types before upload").check()
        page.get_by_label("Type of qty", exact=True).select_option("INTEGER")
        page.get_by_label("Type of active", exact=True).select_option("BOOLEAN")
        with page.expect_response(lambda r: r.request.method == "POST" and r.url == target) as created:
            page.get_by_role("button", name="Add CSV source").click()
        self.assertEqual(created.value.status, 201, created.value.text())
        self.assertEqual(page.request.get(target, headers=auth).body(), content)
        page.get_by_label("Set column types before upload").uncheck()
        stub = {"name": "Stock values", "path": "/typed-stock", "method": "GET", "type": "template",
                "response_body": "{{{data.items}}}", "request_conditions": {
                    "dataSource": {"name": name, "where": "qty BETWEEN 2 AND '{{request.query.upper}}' ORDER BY qty"}}}
        saved = page.request.post(f"{api}/api/v1/projects/{project}/stub", data=stub, headers=auth)
        self.assertTrue(saved.ok, saved.text())
        endpoint = f"{api}/projects/{project}/typed-stock"
        mock = endpoint + "?upper=10"
        expected = [{"sku": "002", "qty": 2, "active": False}, {"sku": "001", "qty": 10, "active": True}]
        self.assertEqual(page.request.get(mock).json(), expected)
        self.assertEqual(page.request.get(endpoint, params={"upper": 2}).json(), expected[:1])
        page.get_by_role("button", name=f"Edit CSV source {name}").click()
        page.get_by_label("Type of sku", exact=True).select_option("BOOLEAN")
        page.get_by_role("button", name="Save CSV changes").click()
        expect(page.get_by_role("alert").filter(has_text="CSV row 2")).to_be_visible()
        self.assertEqual(page.request.get(mock).json(), expected)
        page.get_by_label("Type of sku", exact=True).select_option("INTEGER")
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url == target) as updated:
            page.get_by_role("button", name="Save CSV changes").click()
        self.assertTrue(updated.value.ok, updated.value.text())
        self.assertEqual(page.request.get(mock).json(), [{**row, "sku": int(row["sku"])} for row in expected])
        stub["request_conditions"]["dataSource"]["where"] = "qty IS NULL AND active IS NOT NULL"
        stub_url = f"{api}/api/v1/projects/{project}/stub/{saved.json()['id']}"
        changed = page.request.put(stub_url, data=stub, headers=auth)
        self.assertTrue(changed.ok, changed.text())
        self.assertEqual(page.request.get(endpoint).json(), [{"sku": 3, "qty": None, "active": False}])

        stub["request_conditions"]["dataSource"]["where"] = "sku IN (1, 2, 3) ORDER BY active ASC, sku DESC LIMIT 2"
        changed = page.request.put(stub_url, data=stub, headers=auth)
        self.assertTrue(changed.ok, changed.text())
        self.assertEqual([row["sku"] for row in page.request.get(endpoint).json()], [3, 2])

        incoming = f"{api}/api/v1/projects/{recipient}/shared-csv-sources"
        share_stub = {**stub, "name": "Shared stock", "request_conditions": {
            "dataSource": {"sourceProjectId": int(project), "name": name, "where": "qty IS NOT NULL ORDER BY qty"}}}
        share_url = f"{api}/projects/{recipient}/typed-stock"
        saved = page.request.post(f"{api}/api/v1/projects/{recipient}/stub", data=share_stub, headers=auth)
        self.assertTrue(saved.ok, saved.text())
        self.assertEqual(page.request.get(share_url).status, 404)
        page.get_by_role("button", name=f"Share {name}", exact=True).click()
        page.get_by_label("Recipient project").select_option(str(recipient))
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url.endswith(f"/shares/{recipient}")) as granted:
            page.get_by_role("button", name="Grant read access").click()
        self.assertEqual(granted.value.status, 204)
        shared, = page.request.get(incoming, headers=auth).json()
        self.assertEqual((shared["sourceProjectId"], shared["name"]), (int(project), name))
        self.assertEqual([row["qty"] for row in page.request.get(share_url).json()], [2, 10])
        # The recipient has a local source with the same name as the shared one.
        own_target = f"{api}/api/v1/projects/{recipient}/csv-sources/{name}"
        self.assertEqual(page.request.post(own_target, headers=auth, data={"contents": "local_id\n7"}).status, 201)
        editor = page.context.new_page()
        ui_origin = page.url.split("/project/")[0]
        editor.goto(f"{ui_origin}/project/{recipient}/rest/stubs/{saved.json()['id']}")
        picker = editor.get_by_label("Attached data source")
        expect(picker).to_have_value(f"{project}:{name}")
        picker.select_option(label=name)
        expect(editor.get_by_text("Columns: local_id")).to_be_visible()
        picker.select_option(label=f"{name} (project {project})")
        expect(editor.get_by_text("Columns: sku, qty, active")).to_be_visible()
        editor.get_by_label("Data row filter").fill("qty IS NOT NULL AND (qty + 2) / 2 BETWEEN 2 AND 11.5 ORDER BY qty")
        with editor.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as binding_update:
            editor.get_by_role("button", name="Save", exact=True).click()
        self.assertTrue(binding_update.value.ok, binding_update.value.text())
        editor.reload()
        expect(picker).to_have_value(f"{project}:{name}")
        editor.close()
        local_name = name
        page.get_by_role("button", name=f"Edit CSV source {name}").click()
        name += "-renamed"
        page.get_by_label("CSV source name", exact=True).fill(name)
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url == target) as renamed:
            page.get_by_role("button", name="Save CSV changes").click()
        self.assertTrue(renamed.value.ok, renamed.value.text())
        self.assertEqual(renamed.value.json()["name"], name)
        self.assertEqual(page.request.get(target, headers=auth).status, 404)
        target = target.rsplit("/", 1)[0] + "/" + name
        self.assertEqual([row["sku"] for row in page.request.get(endpoint).json()], [3, 2])
        self.assertEqual(page.request.get(incoming, headers=auth).json()[0]["name"], name)
        page.get_by_role("button", name=f"Share {name}", exact=True).click()
        replace = page.request.put(target, headers=auth, data={"contents": "sku,qty,active\n005,21,true"})
        self.assertTrue(replace.ok, replace.text())
        self.assertEqual(page.request.get(share_url).json(), [{"sku": 5, "qty": 21, "active": True}])
        with page.expect_response(lambda r: r.request.method == "DELETE" and r.url.endswith(f"/shares/{recipient}")) as revoked:
            page.get_by_role("button", name=re.compile("^Revoke access for ")).click()
        self.assertEqual(revoked.value.status, 204)
        self.assertEqual(page.request.get(share_url).status, 404)
        self.assertEqual(page.request.get(incoming, headers=auth).json(), [])
        warning = f"CSV source {name} (project {project}) is unavailable."
        repair = page.context.new_page()
        repair.goto(f"{ui_origin}/project/{recipient}/rest/stubs")
        broken = repair.get_by_role("link", name=re.compile("Shared stock"))
        expect(broken).to_contain_text(warning)
        broken.click()
        expect(repair.get_by_role("alert").filter(has_text=warning)).to_be_visible()
        repair.get_by_label("Attached data source").select_option(label=local_name)
        expect(repair.get_by_text("Columns: local_id")).to_be_visible()
        expect(repair.get_by_role("alert").filter(has_text=warning)).to_have_count(0)
        with repair.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as fixed:
            repair.get_by_role("button", name="Save", exact=True).click()
        self.assertTrue(fixed.value.ok)
        expect(broken).not_to_contain_text(warning)
        self.assertEqual(page.request.get(share_url).json(), [{"local_id": "7"}])
        repair.close()


    def check_external_database(self, page, api, project, auth, driver, recipient):
        engine, key, schema, default_port, preview_schema, preview_view = {
            "postgresql": ("PostgreSQL", "EXTERNAL_PG", "public", 5432, "information_schema", "sql_features"),
            "mysql": ("MySQL", "MYSQL", "stock", 3306, "information_schema", "COLLATIONS"),
            "sqlserver": ("SQL Server", "MSSQL", "dbo", 1433, "dbo", "preview_rows"),
            "oracle": ("Oracle", "ORACLE", "READER", 1521, "READER", "preview_rows"),
        }[driver]
        password = os.environ.get(f"SUPERMOCK_E2E_{key}_PASSWORD")
        port = int(os.environ.get(f"SUPERMOCK_E2E_{key}_PORT", 55432 if driver == "postgresql" else default_port))
        if not password:
            return
        registry = f"{api}/api/v1/database-connections"
        config = {"name": f"test-db-{driver}-{project}", "driver": driver, "host": "127.0.0.1",
                  "port": port, "database": "FREEPDB1" if driver == "oracle" else "stock", "username": "reader", "sslMode": "disable", "password": password}
        self.assertEqual(page.request.get(registry).status, 401)
        origin = page.url.split("/project/")[0]
        admin = page.context.new_page()
        admin.goto(origin + "/projects")
        admin.get_by_role("button", name="Database connections", exact=True).click()
        admin.get_by_label("Database engine").select_option(driver)
        expect(admin.get_by_label("Database port")).to_have_value(str(default_port))
        admin.get_by_label("Connection name").fill(config["name"])
        admin.get_by_label("Database host").fill(config["host"])
        admin.get_by_label("Database port").fill(str(config["port"]))
        admin.get_by_label("Oracle service name" if driver == "oracle" else "Database name").fill(config["database"])
        admin.get_by_label("Database username").fill(config["username"])
        admin.get_by_label("Database password").fill(password)
        admin.get_by_label("Transport security").select_option("disable")
        with admin.expect_response(lambda r: r.url == registry + "/test") as tested:
            admin.get_by_role("button", name="Test connection").click()
        self.assertTrue(tested.value.ok, f"{driver} connection test: {tested.value.status}")
        expect(admin.get_by_text("Connection succeeded.")).to_be_visible()
        with admin.expect_response(lambda r: r.request.method == "POST" and r.url == registry) as created:
            admin.get_by_role("button", name="Save connection").click()
        self.assertEqual(created.value.status, 201, created.value.text())
        self.assertEqual(created.value.json()["driver"], driver)
        self.assertNotIn("password", created.value.json())
        cid = created.value.json()["id"]
        details = page.request.get(registry + "/" + cid, headers=auth)
        self.assertEqual(details.json(), created.value.json())
        self.assertEqual(page.request.get(registry + "/" + cid).status, 401)
        matches = page.request.get(registry, headers=auth, params={"q": config["name"].upper(), "limit": 1}).json()
        self.assertEqual(matches["databaseConnections"], [details.json()])
        admin.get_by_label("Filter connections by name").fill(config["name"].upper())
        with admin.expect_response(lambda r: r.url.startswith(registry + "?") and config["name"].upper() in r.url) as filtered:
            admin.get_by_role("button", name="Find connections").click()
        self.assertEqual(filtered.value.json()["meta"]["total"], 1)
        admin.get_by_role("button", name=f"Edit {config['name']}").click()
        expect(admin.get_by_label("Database password")).to_have_value("")
        config["name"] += "-renamed"
        admin.get_by_label("Connection name").fill(config["name"])
        with admin.expect_response(lambda r: r.request.method == "PATCH" and r.url.endswith(cid)) as renamed:
            admin.get_by_role("button", name="Save connection").click()
        self.assertTrue(renamed.value.ok, renamed.value.text())
        self.assertEqual(renamed.value.request.post_data_json, {"name": config["name"]})
        patch_url = registry + "/" + cid
        self.assertEqual(page.request.patch(patch_url, headers=auth, data={"host": "other.test"}).status, 400)
        unchanged = page.request.get(patch_url, headers=auth).json()
        self.assertEqual(unchanged["host"], config["host"])
        self.assertEqual(unchanged["name"], config["name"])
        target = f"{api}/api/v1/projects/{project}/database-sources/inventory"
        page.get_by_role("button", name="Database sources", exact=True).click()
        panel = page.get_by_role("region", name="Project database sources")
        panel.get_by_label("Database source name").fill("inventory")
        panel.get_by_label("Source connection").select_option(label=config["name"])
        expect(panel.get_by_label("Database schema")).to_have_value(schema)
        panel.get_by_label("Table or view").fill("stock_draft")
        with page.expect_response(lambda r: r.request.method == "POST" and r.url == target) as saved:
            panel.get_by_role("button", name="Add database source").click()
        self.assertEqual(saved.value.status, 201, saved.value.text())
        preview = target + "/preview"
        self.assertEqual(page.request.get(preview).status, 401)
        with page.expect_response(lambda r: r.url == preview) as missing_table:
            panel.get_by_role("button", name="Preview inventory").click()
        self.assertEqual(missing_table.value.status, 502)
        expect(panel.get_by_role("alert")).to_contain_text("Could not preview")
        panel.get_by_role("button", name="Edit source inventory").click()
        panel.get_by_label("Database schema").fill(preview_schema)
        panel.get_by_label("Table or view").fill(preview_view)
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url == target):
            panel.get_by_role("button", name="Update database source").click()
        with page.expect_response(lambda r: r.url == preview) as limited:
            panel.get_by_role("button", name="Preview inventory").click()
        self.assertEqual(len(limited.value.json()), 10)
        self.assertEqual(limited.value.headers.get("cache-control"), "no-store")
        panel.get_by_role("button", name="Edit source inventory").click()
        expect(panel.get_by_label("Source connection")).to_have_value(cid)
        panel.get_by_label("Database schema").fill(schema)
        panel.get_by_label("Table or view").fill("available_stock")
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url == target) as updated:
            panel.get_by_role("button", name="Update database source").click()
        self.assertTrue(updated.value.ok, updated.value.text())
        panel.get_by_role("button", name="Preview inventory").click()
        sample = panel.get_by_label("Database row preview")
        expect(sample).to_contain_text("box")
        self.assertEqual(json.loads(sample.inner_text()), [{"sku": "box", "price": 7.25, "note": None}])
        directory = f"{api}/api/v1/data-sources"
        entries = page.request.get(directory, headers=auth).json()
        source = next(e for e in entries if str(e["projectId"]) == str(project)
                      and e["name"] == "inventory" and e["kind"] == "database")
        export = f"{directory}/{source['id']}/data"
        self.assertEqual(page.request.get(export).status, 401)
        download = page.request.get(export, headers=auth)
        self.assertEqual(download.status, 200, download.text())
        self.assertEqual(download.headers.get("cache-control"), "no-store")
        self.assertEqual(download.text(), "note,price,sku\n,7.25,box\n")
        self.assertEqual(page.request.delete(f"{registry}/{cid}", headers=auth).status, 409)
        editor = page.context.new_page()
        origin = page.url.split("/project/")[0]
        editor.goto(f"{origin}/project/{project}/rest/stubs/create")
        editor.get_by_label("Stub name").fill(f"External {driver} inventory")
        editor.get_by_label("Request path", exact=True).fill("/external-stock-" + driver)
        editor.get_by_label("Response type", exact=True).select_option("template")
        editor.get_by_label("Response body", exact=True).fill(
            """{{#arrayJoin ',' data.items prefix='[' suffix=']' as |row|}}{"product":"{{row.sku}}","record":{{{toJson row}}}}{{/arrayJoin}}""")
        editor.get_by_label("Attached data source").select_option(label=f"inventory ({engine})")
        expect(editor.get_by_text(f"Relation: {schema}.available_stock")).to_be_visible()
        editor.get_by_label("Data row filter").fill("sku LIKE '{{request.query.sku}}' AND (price + 0.75) * 2 / 4 = 4 AND price - price = 0 ORDER BY price")
        with editor.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/stub")) as added:
            editor.locator('form.stub-form button[type="submit"]').click()
        self.assertTrue(added.value.ok, added.value.text())
        mock = f"{api}/projects/{project}/external-stock-{driver}"
        self.assertEqual(page.request.get(mock, params={"sku": "b_x%"}).json(),
                         [{"product": "box", "record": {"sku": "box", "price": 7.25, "note": None}}])
        editor.close()

        recipient_sources = f"{api}/api/v1/projects/{recipient}/database-sources"
        local_source = recipient_sources + "/inventory"
        local = page.request.post(local_source, headers=auth, data={
            "connectionId": cid, "schema": schema, "relation": "available_stock"})
        self.assertEqual(local.status, 201, local.text())
        shares = target + "/shares"
        incoming = f"{api}/api/v1/projects/{recipient}/shared-database-sources"
        self.assertEqual(page.request.get(incoming, headers=auth).json(), [])
        shared_preview = incoming + f"/{project}/inventory/preview"
        self.assertEqual(page.request.get(shared_preview).status, 401)
        self.assertEqual(page.request.get(shared_preview, headers=auth).status, 404)
        self.assertEqual(page.request.get(incoming + f"/{recipient}/inventory/preview", headers=auth).status, 400)
        self.assertEqual(page.request.put(shares + f"/{recipient}").status, 401)
        self.assertEqual(page.request.put(shares + f"/{project}", headers=auth).status, 400)
        panel.get_by_role("button", name="Share inventory", exact=True).click()
        panel.get_by_label("Recipient project").select_option(str(recipient))
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url == shares + f"/{recipient}") as grant:
            panel.get_by_role("button", name="Grant read access").click()
        self.assertEqual(grant.value.status, 204)
        self.assertEqual(page.request.get(shares, headers=auth).json(), [int(recipient)])
        self.assertEqual(page.request.get(incoming, headers=auth).json(), [
            {"sourceProjectId": int(project), "name": "inventory", "driver": driver}])

        remote = page.context.new_page()
        remote.goto(f"{origin}/project/{recipient}/rest/stubs#manage")
        remote.get_by_role("button", name="Database sources", exact=True).click()
        remote_panel = remote.get_by_role("region", name="Project database sources")
        with remote.expect_response(lambda r: r.url == shared_preview) as previewed:
            remote_panel.get_by_role("button", name=f"Preview inventory from project {project}", exact=True).click()
        self.assertEqual(previewed.value.status, 200)
        self.assertEqual(previewed.value.headers.get("cache-control"), "no-store")
        row_preview = remote_panel.get_by_label("Database row preview")
        expect(row_preview).to_contain_text("box")
        self.assertEqual(json.loads(row_preview.inner_text()), [{"sku": "box", "price": 7.25, "note": None}])
        remote.goto(f"{origin}/project/{recipient}/rest/stubs/create")
        remote.get_by_label("Stub name").fill(f"Shared {driver} inventory")
        route = f"/shared-inventory-{driver}"
        remote.get_by_label("Request path", exact=True).fill(route)
        remote.get_by_label("Response type", exact=True).select_option("template")
        remote.get_by_label("Response body", exact=True).fill("{{{data.items}}}")
        source_picker = remote.get_by_label("Attached data source")
        source_picker.select_option(label=f"inventory ({engine})")
        expect(source_picker).to_have_value("database:inventory")
        source_picker.select_option(label=f"inventory ({engine}, project {project})")
        expect(source_picker).to_have_value(f"database:{project}:inventory")
        remote.get_by_label("Data row filter").fill("sku = '{{request.query.sku}}'")
        with remote.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/stub")) as created_shared:
            remote.locator('form.stub-form button[type="submit"]').click()
        self.assertTrue(created_shared.value.ok, created_shared.value.text())
        saved_id = created_shared.value.json()["id"]
        shared_mock = f"{api}/projects/{recipient}{route}"
        expect_rows = [{"sku": "box", "price": 7.25, "note": None}]
        self.assertEqual(page.request.get(shared_mock, params={"sku": "box"}).json(), expect_rows)
        panel.get_by_role("button", name="Edit source inventory").click()
        panel.get_by_label("Database source name").fill("renamed-inventory")
        with page.expect_response(lambda r: r.request.method == "PUT" and r.url == target) as renamed_source:
            panel.get_by_role("button", name="Update database source").click()
        self.assertTrue(renamed_source.value.ok, renamed_source.value.text())
        self.assertEqual(renamed_source.value.json()["name"], "renamed-inventory")
        self.assertEqual(page.request.get(preview, headers=auth).status, 404)
        self.assertEqual(page.request.get(mock, params={"sku": "box"}).json()[0]["product"], "box")
        target = target.rsplit("/", 1)[0] + "/renamed-inventory"
        self.assertEqual(page.request.get(shared_mock, params={"sku": "box"}).json(), expect_rows)
        remote.goto(f"{origin}/project/{recipient}/rest/stubs/{saved_id}")
        expect(source_picker).to_have_value(f"database:{project}:renamed-inventory")
        panel.get_by_role("button", name="Share renamed-inventory", exact=True).click()
        with page.expect_response(lambda r: r.request.method == "DELETE" and r.url.endswith(f"/shares/{recipient}")) as revoke:
            panel.get_by_role("button", name=re.compile("^Revoke access for ")).click()
        self.assertEqual(revoke.value.status, 204)
        revoked_preview = page.request.get(incoming + f"/{project}/renamed-inventory/preview", headers=auth)
        self.assertEqual((revoked_preview.status, revoked_preview.headers.get("cache-control")), (404, "no-store"))
        self.assertEqual(page.request.get(shared_mock, params={"sku": "box"}).status, 404)
        self.assertEqual(page.request.get(incoming, headers=auth).json(), [])
        remote.reload()
        warning = f"Database source renamed-inventory (project {project}) is unavailable."
        expect(remote.get_by_role("alert").filter(has_text=warning)).to_be_visible()
        source_picker.select_option(label=f"inventory ({engine})")
        with remote.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as repaired:
            remote.get_by_role("button", name="Save", exact=True).click()
        self.assertTrue(repaired.value.ok, repaired.value.text())
        self.assertEqual(page.request.get(shared_mock, params={"sku": "box"}).json(), expect_rows)
        remote.close()
        self.assertEqual(page.request.delete(local_source, headers=auth).status, 204)
        page.once("dialog", lambda dialog: dialog.accept())
        with page.expect_response(lambda r: r.request.method == "DELETE" and r.url == target) as removed:
            panel.get_by_role("button", name="Delete source renamed-inventory").click()
        self.assertEqual(removed.value.status, 204)
        expect(panel.get_by_text("No database sources in this project.")).to_be_visible()
        self.assertEqual(page.request.get(mock, params={"sku": "box"}).json(), {"fallback": True})
        admin.once("dialog", lambda dialog: dialog.accept())
        admin.get_by_role("button", name=f"Delete {config['name']}").click()
        expect(admin.get_by_text("Connection deleted.")).to_be_visible()
        self.assertFalse(any(c["id"] == cid for c in page.request.get(registry, headers=auth).json()))
        admin.close()
        page.get_by_role("button", name="Database sources", exact=True).click()

    def check_dynamic_state(self, page, api, project, auth):
        url = f"{api}/api/v1/projects/{project}/stub"
        route = "/state-test/{key}"
        context = "{{request.headers.X-Session}}"
        state = "{{#stateContext request.headers.X-Session}}{{{state request.path.key}}}{{/stateContext}}"
        def save(method, operations):
            stub = {"name":"State test " + method,"method":method,"path":route,"type":"template",
                    "response_status":200,"response_headers":"{}","response_sequence":"[]","query_params":"{}",
                    "response_body":state,"request_conditions":{"stateOperations":operations}}
            saved = page.request.post(url, headers=auth, data=stub)
            self.assertTrue(saved.ok, saved.text())
            return saved.json()["id"]
        ops = [{"operation":"SET_VARIABLE","key":"payload","value":"{{request.body}}"},
               {"operation":"SET","context":context,"key":"{{request.path.key}}","value":"{{previousValue}}{{payload}}"}]
        writer = save("POST", ops)
        save("GET", [])
        save("DELETE", [{"operation":"DELETE_CONTEXT","context":context}])
        target = f"{api}/projects/{project}/state-test/item"
        a, b = {"X-Session":"a"}, {"X-Session":"b"}
        self.assertEqual(page.request.post(target,headers=a,data="tea&").text(), "tea&")
        self.assertEqual(page.request.post(target,headers=a,data="milk").text(), "tea&milk")
        self.assertEqual(page.request.post(target,headers=b,data="juice").text(), "juice")
        self.assertEqual(page.request.get(target,headers=a).text(), "tea&milk")
        self.assertEqual(page.request.delete(target,headers=a).text(), "")
        self.assertEqual(page.request.get(target,headers=b).text(), "juice")
        listing = page.url.split("/rest/stubs")[0] + "/rest/stubs#manage"
        page.goto(listing)
        page.get_by_role("button", name="Show scenarios").click()
        default_context = page.get_by_label("Default state context")
        default_context.fill("{{request.headers.X-Session}}")
        page.get_by_role("button", name="Save state context").click()
        expect(page.get_by_text("Default state context saved.")).to_be_visible()
        reader = page.request.post(url, headers=auth, data={"name":"Default state reader","method":"GET",
            "path":"/state-default","type":"template","response_body":"{{state 'item'}}","response_status":200,
            "response_headers":"{}","query_params":"{}","response_sequence":"[]"})
        self.assertTrue(reader.ok, reader.text())
        default_target = f"{api}/projects/{project}/state-default"
        self.assertEqual(page.request.get(default_target,headers=b).text(), "juice")
        self.assertEqual(page.request.get(default_target,headers=a).text(), "")
        settings_url = f"{api}/api/v1/projects/{project}/scenarios?view=settings"
        self.assertEqual(page.request.put(settings_url,headers=auth,data={"state":{"defaultContextExpression":"{{bad}}"}}).status,400)
        self.assertEqual(page.request.get(settings_url,headers=auth).json()["state"]["defaultContextExpression"], "{{request.headers.X-Session}}")
        default_context.fill("")
        page.get_by_role("button", name="Save state context").click()
        expect(page.get_by_text("Default state context saved.")).to_be_visible()
        self.assertEqual(page.request.get(default_target,headers=b).text(), "")
        for label, rule, response in [("present", {"not":{"absent":True}}, "has item"), ("absent", {"absent":True}, "empty cart")]:
            checked = page.request.post(url,headers=auth,data={"name":"State match " + label,"method":"GET",
                "path":"/state-match","type":"text","response_body":response,"response_status":200,
                "response_headers":"{}","query_params":"{}","response_sequence":"[]",
                "request_conditions":{"stateMatchers":[{"key":"item","context":context,"matcher":rule}]}})
            self.assertTrue(checked.ok,checked.text())
        match_target = f"{api}/projects/{project}/state-match"
        self.assertEqual(page.request.get(match_target,headers=a).text(),"empty cart")
        self.assertEqual(page.request.get(match_target,headers=b).text(),"has item")
        listing_stub = page.request.post(url,headers=auth,data={"name":"Cart items","method":"GET","path":"/cart-items",
            "type":"template","response_body":"{{toJson (listState request.headers.X-Session)}}","response_status":200,
            "response_headers":"{}","query_params":"{}","response_sequence":"[]"})
        self.assertTrue(listing_stub.ok, listing_stub.text())
        self.assertEqual(page.request.post(target.replace("/item","/z"),headers=b,data="tea").text(), "tea")
        cart_url = f"{api}/projects/{project}/cart-items"
        self.assertEqual(page.request.get(cart_url,headers=b).json(), ["juice","tea"])
        self.assertEqual(page.request.get(cart_url,headers=a).json(), [])
        counter = page.request.post(url,headers=auth,data={"name":"Counter","method":"POST","path":"/atomic-counter",
            "type":"template","response_body":"{{state 'count' context='counter'}}","request_conditions":{"stateOperations":[
                {"operation":"SET","key":"count","context":"counter","value":"{{math previousValue '+' 1}}"}]}})
        self.assertTrue(counter.ok,counter.text())
        counter_url = f"{api}/projects/{project}/atomic-counter"
        def increment(_):
            with urlopen(Request(counter_url, data=b"", method="POST"), timeout=10) as response:
                return int(response.read())
        with ThreadPoolExecutor(max_workers=8) as workers:
            self.assertEqual(sorted(workers.map(increment, range(8))), list(range(1, 9)))
        reset_url = f"{api}/api/v1/projects/{project}/scenarios/reset?scope=project"
        self.assertEqual(page.request.post(reset_url,headers=auth,data={"invalid":True}).status, 400)
        button = page.get_by_role("button",name="Reset project state")
        page.once("dialog",lambda dialog: dialog.dismiss())
        button.click()
        self.assertEqual(page.request.get(cart_url,headers=b).json(), ["juice","tea"])
        page.once("dialog",lambda dialog: dialog.accept())
        with page.expect_response(lambda r: r.url == reset_url and r.request.method=="POST") as cleared:
            button.click()
        self.assertEqual(cleared.value.status,204)
        expect(page.get_by_text("Project state reset.")).to_be_visible()
        self.assertEqual(page.request.get(cart_url,headers=b).json(), [])
        self.assertEqual(page.request.get(match_target,headers=b).text(), "empty cart")
        page.goto(page.url.split("/rest/stubs")[0] + f"/rest/stubs/{writer}")
        expect(page.get_by_label(re.compile(r"^Request conditions"))).to_have_value(re.compile("previousValue"))

    def check_grpc_source_restore(self, page, root, auth):
        schema = b'syntax="proto3"; package archive; message Item{} service Catalog {rpc Read(Item) returns(Item);}'
        saved = page.request.post(root + "/grpc/upload-proto", headers=auth, multipart={
            "proto": {"name": "catalog.proto", "mimeType": "text/plain", "buffer": schema}})
        self.assertTrue(saved.ok, saved.text())
        versions_url = root + "/versions"
        first = page.request.get(versions_url, headers=auth).json()["versions"][0]["id"]
        page.get_by_text("API versions", exact=True).click()
        page.get_by_label("Version", exact=True).select_option(first)
        for side, present in [("before", False), ("after", True), ("before", False)]:
            page.get_by_role("button", name="Protobuf definition · archive · created").click()
            expect(page.get_by_role("button", name=f"Restore {side} state")).to_be_visible()
            current = "after" if side == "before" else "before"
            expect(page.get_by_role("button", name=f"Restore {current} state")).to_have_count(0)
            page.once("dialog", lambda dialog: dialog.accept())
            with page.expect_response(lambda r: r.url.endswith("/restore") and r.request.method == "POST") as response:
                page.get_by_role("button", name=f"Restore {side} state").click()
            self.assertTrue(response.value.ok)
            methods = page.request.get(root + "/grpc/methods", headers=auth).json()
            self.assertEqual("archive.Catalog.Read" in methods, present)
            expect(page.get_by_role("table", name="Changed version fields")).not_to_be_visible()
        page.get_by_text("API versions", exact=True).click()

    def check_grpc_status_editor(self, page, api):
        project = re.search(r"/project/(\d+)", page.url).group(1)
        token = page.evaluate("localStorage.getItem('auth-token')")
        auth = {"Authorization": f"Bearer {token}"}
        url = f"{api}/api/v1/projects/{project}/grpc"
        self.check_grpc_source_restore(page, f"{api}/api/v1/projects/{project}", auth)
        page.get_by_role("button", name="gRPC stubs").click()
        rpc_body = page.get_by_label("Request JSON", exact=True)
        rpc_body.fill('{"text":"keep"}')
        page.get_by_role("heading", name="gRPC stubs").click()
        page.keyboard.press("Shift+T")
        expect(rpc_body).not_to_be_visible()
        expect(page.get_by_role("button", name="Show gRPC tester")).to_be_focused()
        page.keyboard.press("Shift+T")
        expect(rpc_body).to_have_value('{"text":"keep"}')
        rpc_body.fill("{}")
        # items.proto imports items-types.proto, which defines demo.Msg.
        descriptor = base64.b64decode("CjYKEWl0ZW1zLXR5cGVzLnByb3RvEgRkZW1vIhMKA01zZxIMCgR0ZXh0GAEgASgJYgZwcm90bzMKVAoLaXRlbXMucHJvdG8SBGRlbW8aEWl0ZW1zLXR5cGVzLnByb3RvMiQKBUl0ZW1zEhsKA0dldBIJLmRlbW8uTXNnGgkuZGVtby5Nc2diBnByb3RvMw==")
        field = page.get_by_label("Protobuf descriptor set")
        submit = page.get_by_role("button", name="Upload descriptor set")
        field.set_input_files({"name":"items.dsc", "mimeType":"application/octet-stream", "buffer":descriptor})
        submit.click()
        expect(page.get_by_text("Descriptor set saved.")).to_be_visible()
        field.set_input_files({"name":"bad.dsc", "mimeType":"application/octet-stream", "buffer":b"broken"})
        submit.click()
        expect(page.get_by_role("alert").filter(has_text="FileDescriptorSet")).to_be_visible()
        journal_url = f"{api}/api/v1/projects/{project}/stub-requests"
        settings_url = f"{api}/api/v1/projects/{project}/journal-settings"
        page.keyboard.press("Shift+S")
        expect(page.get_by_role("list", name="Configured gRPC stubs")).to_be_focused()
        page.keyboard.press("Shift+R")
        expect(page.get_by_text("gRPC request log", exact=True)).to_be_focused()
        page.get_by_role("button", name="Send gRPC request").click()
        logs = page.get_by_label("Recorded gRPC calls")
        expect(logs).to_contain_text("/demo.Items/Get")
        expect(logs).to_contain_text("unmatched")
        entry, = page.request.get(journal_url + "?protocol=grpc&grpcCode=5", headers=auth).json()
        self.assertFalse(entry.get("has_request_body"))
        self.assertFalse(entry["matched"])
        settings = page.request.put(settings_url, headers=auth, data={"recordBodies":True,"headerNames":["x-trace"]})
        self.assertTrue(settings.ok, settings.text())
        page.get_by_label("Stub name").fill("Generated example")
        page.get_by_label("Protobuf method").fill("demo.Items.Get")
        response_field = page.get_by_label("Response JSON")
        expect(response_field).to_have_value(re.compile('"text": "example"'))
        page.get_by_role("button", name="Use example equality matcher").click()
        matcher = json.loads(page.get_by_label("Request matcher (optional JSON)").input_value())
        self.assertEqual(json.loads(matcher["equalToJson"]), {"text":"example"})
        response_field.fill('{"text":"custom"}')
        page.get_by_role("button", name="Save gRPC stub").click()
        expect(page.get_by_text("gRPC stub saved.")).to_be_visible()
        page.get_by_role("button", name="Use example request").click()
        page.get_by_role("button", name="Send gRPC request").click()
        result = page.locator('[aria-label="gRPC result"]')
        expect(result).to_contain_text("custom")
        page.get_by_role("button", name="Generated example").click()
        expect(response_field).to_have_value('{"text":"custom"}')
        page.get_by_role("button", name="Use example response").click()
        page.get_by_role("button", name="Save gRPC stub").click()
        expect(page.get_by_text("gRPC stub saved.")).to_be_visible()
        page.get_by_role("button", name="Send gRPC request").click()
        expect(result).to_contain_text("example")
        page.get_by_role("button", name="Generated example").click()
        page.once("dialog", lambda dialog: dialog.accept())
        page.get_by_role("button", name="Delete gRPC stub").click()
        expect(page.get_by_text("gRPC stub deleted.")).to_be_visible()
        page.get_by_label("Request JSON", exact=True).fill("{}")
        page.get_by_label("Stub name").fill("Missing item")
        page.get_by_label("Protobuf method").fill("demo.Items.Get")
        page.get_by_label("Request matcher (optional JSON)").fill('{"equalToJson":{}}')
        page.get_by_label("gRPC status").select_option("5")
        page.get_by_label("Status reason").fill("Item unavailable")
        with page.expect_response(lambda res: res.url.endswith("/grpc/stub") and res.request.method == "POST") as create:
            page.get_by_role("button", name="Save gRPC stub").click()
        self.assertTrue(create.value.ok, f"{create.value.status} {create.value.text()}")
        expect(page.get_by_text("gRPC stub saved.")).to_be_visible()
        expect(page.get_by_label("RPC to call")).to_have_value("demo.Items.Get")
        page.get_by_label("RPC metadata (optional JSON)").fill('{"x-trace":["browser-test"]}')
        page.get_by_role("button", name="Send gRPC request").click()
        expect(page.get_by_text("gRPC status 5 Item unavailable")).to_be_visible()
        page.get_by_label("Request JSON", exact=True).fill('{"missing_field":true}')
        page.get_by_role("button", name="Send gRPC request").click()
        expect(page.get_by_role("alert").filter(has_text="missing_field")).to_be_visible()
        page.reload()
        page.get_by_role("button", name="gRPC stubs").click()
        page.get_by_role("button", name="Missing item").click()
        expect(page.get_by_label("Status reason")).to_have_value("Item unavailable")
        self.assertEqual(json.loads(page.get_by_label("Request matcher (optional JSON)").input_value()), {"equalToJson":"{}"})
        page.get_by_label("Request matcher (optional JSON)").fill('{"matchesJsonPath":"$.text"}')
        page.get_by_label("gRPC status").select_option("0")
        page.get_by_label("Response JSON").fill('{"text":"reply"}')
        page.get_by_role("button", name="Save gRPC stub").click()
        expect(page.get_by_text("gRPC stub saved.")).to_be_visible()
        page.get_by_label("Request JSON", exact=True).fill('{"text":"ping"}')
        page.get_by_role("button", name="Send gRPC request").click()
        result = page.locator('[aria-label="gRPC result"]')
        expect(result).to_contain_text("gRPC status 0")
        self.assertEqual(json.loads(result.locator("pre").inner_text()), {"text":"reply"})
        self.check_grpcurl(page, project)
        page.get_by_text("gRPC request log", exact=True).click()
        page.get_by_role("button", name="Refresh gRPC calls").click()
        expect(logs).to_contain_text("matched stub")
        expect(logs).to_contain_text("Item unavailable")
        selected = page.request.get(journal_url + "?protocol=grpc&grpcCode=5&matched=true", headers=auth).json()
        self.assertEqual(len(selected), 1)
        info = page.request.get(journal_url + "/" + selected[0]["request_id"], headers=auth).json()
        self.assertEqual(info["grpc_reason"], "Item unavailable")
        self.assertEqual(json.loads(info["request_body"]), {})
        self.assertEqual(info["request_fields"]["headers"], {"X-Trace":["browser-test"]})
        self.assertGreater(info["grpc_stub_id"], 0)
        if os.environ.get("SUPERMOCK_E2E_GRPCURL_ADDR"):
            external = page.request.get(journal_url + "?protocol=grpc&grpcCode=0&bodyContains=Brien", headers=auth).json()
            self.assertGreaterEqual(len(external), 1)
        reset = page.request.put(settings_url, headers=auth, data={"recordBodies":False,"headerNames":[]})
        self.assertTrue(reset.ok, reset.text())
        saved, = page.request.get(url + "/stub", headers=auth).json()
        self.assertEqual((saved.get("status_code", 0), saved.get("status_reason", ""), saved["response_body"]), (0, "", '{"text":"reply"}'))
        self.assertEqual(saved["request_matcher"], {"matchesJsonPath":"$.text"})
        page.get_by_role("button", name="Missing item").click()
        page.once("dialog", lambda dialog: dialog.dismiss())
        page.get_by_role("button", name="Delete gRPC stub").click()
        expect(page.get_by_role("button", name="Missing item")).to_be_visible()
        page.once("dialog", lambda dialog: dialog.accept())
        page.get_by_role("button", name="Delete gRPC stub").click()
        expect(page.get_by_text("gRPC stub deleted.")).to_be_visible()
        expect(page.get_by_role("button", name="Missing item")).to_have_count(0)
        self.assertEqual(page.request.delete(f"{url}/stub/{saved['id']}", headers=auth).status, 404)

        page.get_by_label("Stub name").fill("Echo template")
        page.get_by_label("Protobuf method").fill("demo.Items.Get")
        page.get_by_label("Template response from request").check()
        source = """{"text":"echo: {{jsonPath request.body '$.text'}}"}"""
        page.get_by_label("Response JSON").fill(source)
        page.get_by_role("button", name="Save gRPC stub").click()
        expect(page.get_by_text("gRPC stub saved.")).to_be_visible()
        for value in ['first', 'line1\n"quoted" & {{request.method}}']:
            page.get_by_label("Request JSON", exact=True).fill(json.dumps({"text":value}))
            with page.expect_response(lambda res: res.url.endswith("/grpc/request")) as call:
                page.get_by_role("button", name="Send gRPC request").click()
            self.assertEqual(call.value.json()["body"], {"text":"echo: " + value})
        saved, = page.request.get(url + "/stub", headers=auth).json()
        detail = page.request.get(f"{url}/stub/{saved['id']}", headers=auth).json()
        self.assertTrue(detail["response_template"])
        self.assertEqual(detail["response_body"], source)
        page.get_by_role("button", name="Echo template").click()
        page.get_by_label("Template response from request").uncheck()
        page.get_by_role("button", name="Save gRPC stub").click()
        expect(page.get_by_text("gRPC stub saved.")).to_be_visible()
        with page.expect_response(lambda res: res.url.endswith("/grpc/request")) as call:
            page.get_by_role("button", name="Send gRPC request").click()
        self.assertEqual(call.value.json()["body"], json.loads(source))
        replaced = page.request.put(url + "/descriptor-set", headers=auth, data=descriptor.replace(b"Get", b"Put"))
        self.assertTrue(replaced.ok, replaced.text())
        self.assertEqual(page.request.get(url + "/methods", headers=auth).json(), ["demo.Items.Put"])
        exported = page.request.get(url + "/descriptor-set", headers=auth)
        self.assertEqual(exported.status, 200)
        self.assertIn('filename="grpc.dsc"', exported.headers["content-disposition"])
        self.assertIn(b"Put", exported.body())
        versions = f"{api}/api/v1/projects/{project}/versions"
        last = page.request.get(versions, headers=auth).json()["versions"][0]["id"]
        page.get_by_text("API versions", exact=True).click()
        page.get_by_role("button", name="Refresh versions").click()
        page.get_by_label("Version", exact=True).select_option(last)
        page.get_by_role("button", name=re.compile(r"^gRPC descriptor #\d+ · deleted$")).click()
        page.once("dialog", lambda dialog: dialog.accept())
        with page.expect_response(lambda r: r.url.endswith("/restore") and r.request.method == "POST") as restored:
            page.get_by_role("button", name="Restore before state").click()
        self.assertTrue(restored.value.ok)
        self.assertEqual(page.request.get(url + "/methods", headers=auth).json(), ["demo.Items.Get"])
        replay = page.request.post(url + "/request", headers=auth, data={"method": "demo.Items.Get", "body": {"text": "after restore"}})
        self.assertEqual(replay.json()["body"], json.loads(source))
        deleted = page.request.delete(f"{url}/stub/{saved['id']}", headers=auth)
        self.assertTrue(deleted.ok)
        last = page.request.get(versions, headers=auth).json()["versions"][0]["id"]
        page.get_by_role("button", name="Refresh versions").click()
        page.get_by_label("Version", exact=True).select_option(last)
        page.get_by_role("button", name="gRPC stub · Echo template · deleted").click()
        page.once("dialog", lambda dialog: dialog.accept())
        with page.expect_response(lambda r: r.url.endswith("/restore") and r.request.method == "POST") as restored:
            page.get_by_role("button", name="Restore before state").click()
        self.assertTrue(restored.value.ok)
        replay = page.request.post(url + "/request", headers=auth, data={"method": "demo.Items.Get", "body": {"text": "restored stub"}})
        self.assertEqual(replay.json()["body"], json.loads(source))
        expect(page.get_by_role("button", name="Echo template", exact=True)).to_be_visible()
        page.get_by_text("API versions", exact=True).click()
        clear = page.request.post(journal_url + "/remove?protocol=grpc", headers=auth)
        self.assertTrue(clear.ok, clear.text())

    def check_grpcurl(self, page, project):
        body = json.dumps({"text":"O'Brien — заказ"}, ensure_ascii=False)
        page.get_by_label("Request JSON", exact=True).fill(body)
        page.get_by_label("RPC metadata (optional JSON)").fill('{"x-trace":["first","second"]}')
        page.get_by_text("Run with grpcurl", exact=True).click()
        endpoint = os.environ.get("SUPERMOCK_E2E_GRPCURL_ADDR", "localhost:50051")
        page.get_by_label("gRPC endpoint").fill(endpoint)
        terminal = page.get_by_label("Terminal", exact=True)
        terminal.select_option("POSIX")
        with page.expect_download() as download:
            page.get_by_role("button", name="Download grpcurl schema").click()
        filename = "demo.Items.Get.protoset"
        self.assertEqual(download.value.suggested_filename, filename)
        origin = urlsplit(page.url)
        page.context.grant_permissions(["clipboard-read","clipboard-write"], origin=f"{origin.scheme}://{origin.netloc}")
        page.get_by_role("button", name="Copy grpcurl command").click()
        expect(page.get_by_text("Command copied.")).to_be_visible()
        command = page.evaluate("navigator.clipboard.readText()")
        prefix = ["grpcurl", "-plaintext", "-protoset", filename, "-H", f"x-project-id: {project}",
                  "-H", "x-trace: first", "-H", "x-trace: second", "-d"]
        target = [endpoint,"demo.Items/Get"]
        self.assertEqual(shlex.split(command), prefix + [body] + target)
        page.get_by_label("Use TLS").check()
        expect(page.get_by_label("grpcurl command", exact=True)).not_to_contain_text("-plaintext")
        page.get_by_label("Use TLS").uncheck()
        terminal.select_option("PowerShell")
        powershell = page.get_by_label("grpcurl command", exact=True).inner_text()
        ascii_body = json.dumps(json.loads(body), ensure_ascii=True)
        def quote(value):
            return "'" + value.replace("'", "''") + "'"
        expected = " ".join(part if part.startswith("-") or part == "grpcurl" else quote(part) for part in prefix + ["@"] + target)
        self.assertEqual(powershell, quote(ascii_body) + " | " + expected)
        if os.environ.get("SUPERMOCK_E2E_GRPCURL_ADDR"):
            with tempfile.TemporaryDirectory() as work:
                download.value.save_as(Path(work) / filename)
                run = subprocess.run(shlex.split(command), cwd=work, capture_output=True, text=True, timeout=20)
                self.assertEqual(run.returncode, 0, run.stderr)
                self.assertEqual(json.loads(run.stdout), {"text":"reply"})
                if shutil.which("pwsh"):
                    run = subprocess.run(["pwsh","-NoProfile","-Command",powershell], cwd=work,
                                         capture_output=True, text=True, timeout=20)
                    self.assertEqual(run.returncode, 0, run.stderr)
                    self.assertEqual(json.loads(run.stdout), {"text":"reply"})
        page.get_by_text("Run with grpcurl", exact=True).click()

    def check_proxy_recording(self, page, api, project, other_project, auth):
        page.get_by_role("button", name="Record traffic").click()
        target = page.get_by_label("Target API base URL")
        target.fill("https://unconfigured.invalid")
        page.get_by_role("button", name="Start recording").click()
        expect(page.get_by_role("alert").filter(has_text="SUPERMOCK_RECORDING_ORIGINS")).to_be_visible()
        origin = os.environ.get("SUPERMOCK_E2E_RECORD_ORIGIN")
        if origin:
            upstream = f"{api}/api/v1/projects/{other_project}"
            path = "/recording-replay"
            mapping = {"name":"Recording upstream fixture","request":{"method":"POST","urlPath":path},
                       "response":{"status":201,"body":"from upstream","headers":{"X-Recorded":"yes"}}}
            self.assertTrue(page.request.post(upstream + "/wiremock", data=mapping, headers=auth).ok)
            target.fill(f"{origin}/projects/{other_project}")
            page.get_by_label("Duplicate requests").select_option("ignore")
            page.get_by_text("Request matching rules", exact=True).click()
            page.get_by_role("button", name="Use X-Plan example").click()
            page.get_by_role("button", name="Start recording").click()
            stop = page.get_by_role("button", name="Stop recording")
            expect(stop).to_be_visible()
            url = f"{api}/projects/{project}{path}?tag=one&tag=two"
            headers = {"X-Plan": "plus"}
            skipped = page.request.post(url, data={"sku":"tea","qty":1})
            self.assertEqual((skipped.status, skipped.headers.get("x-supermock-recording")), (201, "discarded"))
            live = page.request.post(url, headers=headers, data={"sku":"tea","qty":1})
            self.assertEqual((live.status, live.text(), live.headers.get("x-supermock-recording")), (201,"from upstream","created"))
            duplicate = page.request.post(url, headers=headers, data={"sku":"tea","qty":1})
            self.assertEqual(duplicate.headers.get("x-supermock-recording"), "ignored")
            page.reload()
            page.get_by_role("button", name="Record traffic").click()
            expect(page.get_by_text("Duplicate requests · Keep the first response")).to_be_visible()
            expect(page.get_by_text("Active recording rules · 1")).to_be_visible()
            stop.click()
            expect(target).to_be_visible()
            stubs = page.request.get(upstream + "/stub", headers=auth).json()
            fixture = next(s for s in stubs if s["name"] == mapping["name"])
            self.assertTrue(page.request.delete(upstream + f"/stub/{fixture['id']}", headers=auth).ok)
            self.assertEqual(page.request.post(url, headers={"X-Plan":"basic"}, data={"qty":1,"sku":"tea"}).status, 404)
            replay = page.request.post(url, headers=headers, data={"qty":1.0,"sku":"tea"})
            self.assertEqual((replay.status, replay.text(), replay.headers.get("x-recorded")), (201,"from upstream","yes"))
        page.get_by_role("button", name="Record traffic").click()

    def check_binary_journal(self, page, target, journal, auth):
        toggle = page.get_by_role("checkbox", name="Include binary request and response bodies", exact=True)
        def include_binary(enabled):
            with page.expect_response(lambda res: res.url.endswith("/journal-settings") and res.request.method == "PUT") as change:
                toggle.set_checked(enabled)
            self.assertEqual(change.value.json().get("includeBinaryBodies", False), enabled)

        payload = bytes([0, 255, 128, 65])
        encoded = base64.b64encode(payload).decode("ascii")
        upload = {"file":{"name":"data.bin","mimeType":"application/octet-stream","buffer":payload}}
        expect(toggle).not_to_be_checked()
        self.assertEqual(page.request.post(target, multipart=upload).status, 404)
        include_binary(True)
        self.assertEqual(page.request.post(target, multipart=upload).status, 404)
        self.assertEqual(page.request.post(target, data=payload).status, 404)
        include_binary(False)

        part_rule = json.dumps([{"name":"file","bodyPatterns":[{"binaryEqualTo":encoded}]}])
        rows = page.request.get(journal, params={"multipartPatterns":part_rule}, headers=auth).json()
        self.assertEqual(len(rows), 1)
        self.assertTrue(rows[0]["has_request_body"])
        self.assertNotIn("request_body_base64", rows[0])
        self.assertEqual(page.request.post(journal + "/remove", params={"multipartPatterns":part_rule}, headers=auth).json(), {"deleted":1})

        raw_rule = json.dumps([{"binaryEqualTo":encoded}])
        body_filter = page.get_by_label("Recorded body patterns")
        body_filter.fill(raw_rule)
        expect(page.locator(".request-log [data-request-id]")).to_contain_text("POST /binary-upload")
        page.get_by_text("Recorded request data", exact=True).click()
        expect(page.get_by_text(encoded, exact=True)).to_be_visible()
        self.assertEqual(page.request.get(journal, params={"view":"count","bodyPatterns":raw_rule}, headers=auth).json(), {"count":1})
        self.assertEqual(page.request.post(journal + "/remove", params={"bodyPatterns":raw_rule}, headers=auth).json(), {"deleted":1})
        body_filter.fill("")
        self.assertEqual(page.request.post(journal + "/remove", params={"path":"/binary-upload"}, headers=auth).json(), {"deleted":1})

    def check_project_delay(self, page, api, project, other_project):
        page.get_by_role("button", name="Project delay", exact=True).click()
        mode = page.get_by_label("Project delay mode")
        expect(mode).to_have_value("none")
        mode.select_option("fixed")
        page.get_by_label("Fixed distribution delay (ms)").fill("80")
        page.get_by_role("button", name="Save project delay").click()
        expect(page.get_by_text("Project delay saved.")).to_be_visible()
        page.reload()
        page.get_by_role("button", name="Project delay", exact=True).click()
        expect(mode).to_have_value("fixed")
        expect(page.get_by_label("Fixed distribution delay (ms)")).to_have_value("80")
        started = time.monotonic()
        response = page.request.post(f"{api}/projects/{project}/template-status", data="delayed")
        self.assertEqual((response.status, response.text()), (201, "delayed"))
        self.assertGreaterEqual(time.monotonic() - started, 0.080)
        self.assertEqual(page.request.get(f"{api}/projects/{other_project}/cart").status, 200)
        mode.select_option("none")
        page.get_by_role("button", name="Save project delay").click()
        expect(page.get_by_text("Project delay saved.")).to_be_visible()

    def check_rate_limits(self, page, ui, api, project, other_project, auth):
        limits = f"{api}/api/v1/projects/{project}/rate-limits"
        root = f"{api}/projects/{project}"
        page.get_by_role("button", name="Rate limits", exact=True).click()
        page.get_by_role("button", name="Add rate limit").click()
        page.get_by_label("Limit name").fill("shared")
        page.get_by_label("Time unit").select_option("hours")
        page.get_by_label("Extra burst requests").fill("2")
        page.get_by_label("Default rate limit").select_option("shared")
        page.get_by_role("button", name="Save rate limits").click()
        expect(page.get_by_text("Rate limits saved.")).to_be_visible()
        settings = page.request.get(limits, headers=auth).json()
        self.assertEqual(settings, {"default": "shared", "rateLimits": {"shared": {"rate": 1, "unit": "hours", "burst": 2}}})

        def call(i):
            req = Request(root + "/template-status", data=b"ok") if i % 2 else Request(root + "/latency")
            try:
                with urlopen(req, timeout=10) as res:
                    return res.status
            except HTTPError as exc:
                with exc:
                    self.assertGreater(int(exc.headers["Retry-After"]), 0)
                    return exc.code

        with ThreadPoolExecutor(max_workers=8) as clients:
            statuses = list(clients.map(call, range(12)))
        self.assertEqual(statuses.count(429), 9, statuses)
        self.assertEqual(sum(s in (200, 201) for s in statuses), 3, statuses)
        self.assertTrue(page.request.put(limits, headers=auth, data=settings).ok)
        self.assertEqual(page.request.get(root + "/latency").status, 429)
        scenarios = f"{api}/api/v1/projects/{project}/scenarios"
        self.assertTrue(page.request.put(scenarios, headers=auth, data={"name": "Cart", "state": "Started"}).ok)
        self.assertEqual(page.request.post(root + "/cart/add", data="item").status, 429)
        cart = next(s for s in page.request.get(scenarios, headers=auth).json() if s["name"] == "Cart")
        self.assertEqual(cart["state"], "Started")
        self.assertEqual(page.request.get(f"{api}/projects/{other_project}/cart").status, 200)
        def create_named(name):
            body = json.dumps({"rateLimit": {"id": name, "rate": 1, "unit": "hours"}}).encode()
            req = Request(limits, data=body, headers={**auth, "Content-Type": "application/json"})
            try:
                with urlopen(req, timeout=10) as response:
                    return response.status
            except HTTPError as exc:
                with exc:
                    return exc.code

        alias = "reports/daily"
        with ThreadPoolExecutor(max_workers=4) as clients:
            statuses = list(clients.map(create_named, ["independent", "independent", alias, alias]))
        self.assertEqual(sorted(statuses), [201, 201, 409, 409])
        alias_url = api + page.request.get(limits, params={"id": alias}, headers=auth).json()["links"]["self"]
        self.assertEqual(page.request.get(alias_url, headers=auth).json()["rateLimit"]["id"], alias)
        self.assertEqual(page.request.delete(alias_url, headers=auth).status, 204)
        self.assertEqual(page.request.delete(alias_url, headers=auth).status, 404)
        item_url = limits + "/independent"
        self.assertEqual(page.request.get(item_url).status, 401)
        self.assertEqual(page.request.get(item_url.replace(f"/{project}/", f"/{other_project}/"), headers=auth).status, 404)
        self.assertEqual(page.request.put(item_url, headers=auth, data={"rateLimit": {"id": "renamed", "rate": 1, "unit": "hours"}}).status, 400)
        self.assertEqual(page.request.get(item_url, headers=auth).json()["rateLimit"]["rate"], 1)
        self.assertEqual(page.request.get(root + "/latency").status, 429)
        page.get_by_role("link", name=re.compile("Variable latency")).click()
        page.reload()
        page.get_by_label("Stub rate limit").select_option("independent")
        with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as saved:
            page.get_by_role("button", name="Save", exact=True).click()
        self.assertEqual(saved.value.json()["rate_limit_name"], "independent")
        self.assertEqual(page.request.get(root + "/latency").status, 200)
        self.assertEqual(page.request.get(root + "/latency").status, 429)
        self.assertEqual(page.request.get(root + "/rate-limit-catch-all").status, 429)
        def update_independent(rate):
            return page.request.put(item_url, headers=auth, data={"rateLimit": {"rate": rate, "unit": "hours"}})
        self.assertTrue(update_independent(1).ok)
        self.assertEqual(page.request.get(root + "/latency").status, 429)
        self.assertEqual(update_independent(2).json()["rateLimit"]["rate"], 2)
        self.assertEqual(page.request.get(root + "/latency").status, 200)
        self.assertEqual(page.request.delete(item_url, headers=auth).status, 204)
        self.assertEqual(page.request.get(root + "/latency").status, 429)
        self.assertEqual(page.request.delete(limits + "/shared", headers=auth).status, 204)
        self.assertEqual(page.request.get(limits, headers=auth).json(), {"rateLimits": {}})
        self.assertEqual(page.request.get(root + "/latency").status, 200)
        page.reload()
        expect(page.get_by_label("Stub rate limit")).to_have_value("")
        page.goto(f"{ui}/project/{project}/rest/stubs#manage")

    def call_with_new_entry(self, call, entries):
        previous = {row["request_id"] for row in entries()}
        response = call()
        deadline = time.monotonic() + 5
        while True:
            rows = entries()
            fresh = [row for row in rows if row["request_id"] not in previous]
            if fresh or time.monotonic() >= deadline:
                self.assertEqual(len(fresh), 1, rows)
                return response, fresh[0]
            time.sleep(0.05)

    def test_identifies_new_entry_after_delayed_visibility(self):
        older = {"request_id": "1"}
        expected = {"request_id": "2", "validation_issues": ["warning"]}
        snapshots = iter([[older], [older], [older, expected]])
        result, row = self.call_with_new_entry(lambda: "response", lambda: next(snapshots))
        self.assertEqual((result, row), ("response", expected))
        # The clock in a container can move backwards. A just-persisted error
        # may sort behind an older response with the same path and status.
        earlier = {"request_id": "3", "status": 400, "matched": True}
        rejected = {"request_id": "4", "status": 400, "matched": False}
        snapshots = iter([[earlier], [earlier, rejected]])
        _, row = self.call_with_new_entry(lambda: 400, lambda: next(snapshots))
        self.assertEqual(row, rejected)

    def check_stateful_set(self, page, api, project):
        page.get_by_role("button", name="Create stateful set").click()
        page.get_by_label("Collection path").fill("/catalog/items")
        page.get_by_label("Sample POST request").fill('{"card":{"name":"tea","private":1},"active":true,"tags":[]}')
        page.get_by_label("Sample resource response").fill(
            '{"sku":"1","card":{"name":"tea"},"active":true,"tags":[],"note":"{{request.method}}"}')
        page.get_by_label("Response field for the generated UUID").fill("sku")
        def submit():
            with page.expect_response(lambda r: r.url.endswith("/wiremock") and r.request.method == "POST") as result:
                page.get_by_role("button", name="Create selected stubs").click()
            return result.value
        saved = submit()
        self.assertTrue(saved.ok, saved.text())
        expect(page.get_by_text("Created 7 stateful stubs for /catalog/items.")).to_be_visible()
        collection = f"{api}/projects/{project}/catalog/items"
        self.assertEqual(page.request.get(collection).json(), [])
        self.assertEqual(page.request.post(collection, data=["invalid"]).status, 404)
        data = {"sku":"override", "card":{"name":'New "tea" & tea', "private":2}, "active":False, "tags":[1, "x"]}
        def create():
            posted = page.request.post(collection, data=data)
            self.assertEqual(posted.status, 201, posted.text())
            record = posted.json()
            self.assertEqual(record, {"sku":str(uuid.UUID(record["sku"])), "card":{"name":data["card"]["name"]},
                                      "active":False, "tags":data["tags"], "note":"{{request.method}}"})
            return record
        first, second = create(), create()
        self.assertNotEqual(first["sku"], second["sku"])
        self.assertCountEqual(page.request.get(collection).json(), [first, second])
        target = collection + "/" + first["sku"]
        self.assertEqual(page.request.get(target).json(), first)
        update = page.request.put(target, data={"card":{"name":"coffee"}, "active":True})
        expected = {**first, "card":{"name":"coffee"}, "active":True, "tags":None}
        self.assertEqual(update.json(), expected)
        self.assertEqual(page.request.get(target).json(), expected)
        self.assertEqual(page.request.delete(target).status, 204)
        missing = page.request.put(target, data=data)
        self.assertEqual((missing.status, missing.json()), (404, {"message":"Resource not found"}))
        self.assertEqual(page.request.get(collection).json(), [second])
        self.assertEqual(page.request.delete(collection).status, 204)
        self.assertEqual(page.request.get(collection).json(), [])
        page.get_by_role("button", name="Create stateful set").click()
        page.get_by_label("Collection path").fill("/other")
        for name in ["Get resource", "Replace resource", "Delete resource", "Delete collection", "Return 404"]:
            page.get_by_label(name, exact=True).uncheck()
        saved = submit()
        self.assertTrue(saved.ok, saved.text())
        expect(page.get_by_text("Created 2 stateful stubs for /other.")).to_be_visible()
        other = collection.replace("/catalog/items", "/other")
        self.assertEqual(page.request.post(other, data=data).status, 201)
        self.assertEqual(page.request.delete(other).status, 404)
        self.assertEqual(page.request.delete(collection).status, 204)
        self.assertEqual(len(page.request.get(other).json()), 1)

    def test_wiremock_project_upload(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        with sync_playwright() as playwright, tempfile.TemporaryDirectory() as directory:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                name = f"wire-files-{uuid.uuid4().hex}"
                page.get_by_label("Project name").fill(name)
                page.get_by_label("Create project").click()
                page.get_by_role("link").filter(has_text=name).click()
                page.get_by_role("link").filter(has_text="Manage endpoints").click()
                project = re.search(r"/project/(\d+)", page.url).group(1)
                root = Path(directory) / "fixtures"
                (root / "mappings").mkdir(parents=True)
                (root / "__files").mkdir()
                mapping = {"name": "File greeting", "request": {"urlPath": "/from-folder"},
                           "response": {"bodyFileName": "hello.txt", "transformers": ["response-template"]}}
                (root / "mappings" / "one.json").write_text(json.dumps(mapping), encoding="utf-8")
                price = {"name": "Localized total", "request": {"method": "POST", "urlPath": "/total"},
                         "response": {"transformers": ["response-template"],
                                      "headers": {"X-Reference": "{{regexExtract request.headers.X-Order '[A-Z]+-[0-9]+' default='unknown'}}",
                                                  "X-Normalized": "{{regexReplace request.headers.X-Order '([A-Z]+)-([0-9]+)' '$2/$1'}}"},
                                      "body": "{{{numberFormat (jsonPath request.body '$.total') 'currency' request.query.locale.[-1]}}}"}}
                (root / "mappings" / "price.json").write_text(json.dumps(price), encoding="utf-8")
                label_fields = [
                    "slugify request.query.name",
                    "cut (defaultIfEmpty request.query.name 'none') '_'",
                    "substring (replace request.query.name '_' '/') 0 5",
                    "abbreviate request.query.name 5",
                    "center 'x' size=3 pad='.'",
                    "rjust (ljust 'x' size=2 pad='+') size=3 pad='-'",
                    "yesno (eq request.method 'GET')",
                    "stripTags '<b>stock</b>'",
                    "wordWrap 'one two three' 4",
                ]
                label = {"name": "Shipping label", "request": {"urlPath": "/shipping-label"},
                         "response": {"transformers": ["response-template"],
                                      "body": "|".join("{{{" + field + "}}}" for field in label_fields)}}
                (root / "mappings" / "label.json").write_text(json.dumps(label), encoding="utf-8")
                upload = {"name": "Upload receipt", "request": {"method": "POST", "urlPath": "/receipt",
                          "queryParameters": {"tag": {"hasExactly": [{"equalTo": "scan"}, {"contains": "signed"}]}},
                          "multipartPatterns": [{"name": "file"}]}, "response": {"transformers": ["response-template"],
                          "body": "{{#trim}}{{request.parts.caption.body}}{{/trim}}/{{request.parts.file.bodyAsBase64}}",
                          "headers": {"X-File-Type": "{{request.parts.file.headers.content-type}}"}}}
                (root / "mappings" / "receipt.json").write_text(json.dumps(upload), encoding="utf-8")
                (root / "__files" / "hello.txt").write_bytes(b"hello {{request.method}}\r\n")
                page.get_by_label("WireMock project folder").set_input_files(root)
                expect(page.get_by_text("File greeting", exact=True)).to_be_visible()
                self.assertEqual(page.request.get(f"{api}/projects/{project}/from-folder").body(), b"hello GET\r\n")
                label = page.request.get(f"{api}/projects/{project}/shipping-label", params={"name": "Beta_42"})
                self.assertEqual((label.status, label.text()),
                                 (200, "beta_42|Beta42|Beta/|Be...|.x.|-x+|yes|stock|one\ntwo\nthree"))
                total = f"{api}/projects/{project}/total"
                for locale, expected in [("en_GB", "£1,234.56"), ("de_DE", "1.234,56\u00a0€")]:
                    result = page.request.post(total, params={"locale": locale}, headers={"X-Order": "ref INV-42 paid"}, data={"total": 1234.565})
                    self.assertEqual((result.status, result.text(), result.headers["x-reference"]), (200, expected, "INV-42"))
                    self.assertEqual(result.headers["x-normalized"], "ref 42/INV paid")
                result = page.request.post(total + "?locale=en_US&locale=de_DE", data={"total": 7})
                self.assertEqual((result.status, result.text()), (200, "7,00\u00a0€"))
                self.assertEqual(result.headers["x-reference"], "unknown")
                receipt = f"{api}/projects/{project}/receipt?tag=signed-copy&tag=scan"
                parts = {"caption": "  photo  ", "file": {"name": "scan.bin", "mimeType": "application/octet-stream",
                                                      "buffer": bytes([0, 255, 1])}}
                result = page.request.post(receipt, multipart=parts)
                self.assertEqual((result.status, result.text(), result.headers["x-file-type"]),
                                 (200, "photo/AP8B", "application/octet-stream"))
                self.assertEqual(page.request.post(receipt + "&tag=extra", multipart=parts).status, 404)

                archive = Path(directory) / "images.zip"
                binary = bytes([0, 1, 255, 128, 32])
                mapping = {"name": "File image", "request": {"urlPath": "/from-zip"},
                           "response": {"bodyFileName": "images/pic.bin", "status": 203,
                                        "headers": {"Content-Type": "application/octet-stream"}}}
                with zipfile.ZipFile(archive, "w", zipfile.ZIP_DEFLATED) as bundle:
                    bundle.writestr("images/mappings/image.json", json.dumps(mapping))
                    bundle.writestr("images/__files/images/pic.bin", binary)
                page.get_by_label("WireMock JSON or ZIP file").set_input_files(archive)
                expect(page.get_by_text("File image", exact=True)).to_be_visible()
                response = page.request.get(f"{api}/projects/{project}/from-zip")
                self.assertEqual((response.status, response.body()), (203, binary))
                self.check_stateful_set(page, api, project)
                self.check_webhook_editor(page, ui, api, project)
                self.check_expression_diagnostics(page, ui, api, project)
                self.check_openapi_generation(page, ui, api, project)
            finally:
                browser.close()

    def check_journal_data_exists(self, client, api, project, headers):
        endpoint = f"{api}/api/v1/projects/{project}/stub-requests"
        for sku in ("private-sample", "not-in-catalog"):
            self.assertEqual(client.get(f"{api}/projects/{project}/stock/{sku}").status, 404)
        criteria = {"urlPathTemplate": "/stock/{sku}", "customMatcher": {"name": "data-exists",
                    "parameters": {"id": "inventory", "query": "item = '{{request.path.sku}}'"}}}
        listed = client.post(endpoint + "?limit=1", headers=headers, data=criteria)
        self.assertEqual(listed.status, 200)
        self.assertEqual([r["path"] for r in listed.json()], ["/stock/private-sample"])
        self.assertNotIn("request_fields", listed.json()[0])
        invalid = {"customMatcher": {"name": "data-exists", "parameters": {"id": "missing"}}}
        self.assertEqual(client.post(endpoint + "/remove", headers=headers, data=invalid).status, 400)
        self.assertEqual(client.post(endpoint + "?view=count", headers=headers, data=criteria).json()["count"], 1)
        self.assertEqual(client.post(endpoint + "/remove", headers=headers, data=criteria).json()["deleted"], 1)
        self.assertEqual(client.post(endpoint + "?view=count", headers=headers, data=criteria).json()["count"], 0)
        remaining = client.post(endpoint, headers=headers, data={"urlPathTemplate": "/stock/{sku}"}).json()
        self.assertEqual([r["path"] for r in remaining], ["/stock/not-in-catalog"])

    def test_stub_audit_history(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        username = os.environ["SUPERMOCK_E2E_USER"]
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_context().new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(username)
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                name = f"audit-{uuid.uuid4().hex}"
                page.get_by_label("Project name").fill(name)
                page.get_by_label("Create project").click()
                page.get_by_role("link").filter(has_text=name).click()
                page.get_by_text("Project change history", exact=True).click()
                expect(page.get_by_text("No changes recorded.")).to_be_visible()
                project = re.search(r"/project/(\d+)", page.url).group(1)
                token = page.evaluate("localStorage.getItem('auth-token')")
                url = f"{api}/api/v1/projects/{project}/stub"
                headers = {"Authorization": f"Bearer {token}"}
                stub = {"name": "Stock check", "method": "GET", "type": "text", "path": "/stock", "response_body": "ready"}
                created = page.request.post(url, headers=headers, data=stub)
                self.assertTrue(created.ok, created.text())
                item = url + "/" + str(created.json()["id"])
                changed = page.request.put(item, headers=headers, data={**stub, "response_body": "unavailable"})
                self.assertTrue(changed.ok, changed.text())
                self.assertTrue(page.request.delete(item, headers=headers).ok)
                page.get_by_role("button", name="Refresh history").click()
                rows = page.get_by_label("Project changes").get_by_role("listitem")
                expect(rows).to_have_count(3)
                for index, action in enumerate(["deleted", "updated", "created"]):
                    expect(rows.nth(index)).to_contain_text(f"{action} by {username}")
                expect(rows.nth(1)).to_contain_text("response_body")
                source = f"{api}/api/v1/projects/{project}/csv-sources/inventory"
                created = page.request.post(source, headers={**headers, "Content-Type": "text/csv"}, data="item\nprivate-sample\n")
                self.assertTrue(created.ok, created.text())
                page.get_by_role("button", name="Refresh history").click()
                expect(rows).to_have_count(4)
                expect(rows.first).to_contain_text(f"CSV data source · created by {username}")
                expect(rows.first).not_to_contain_text("private-sample")
                self.check_source_access(page, ui, api, project, headers)
                journal = f"{api}/api/v1/projects/{project}/journal-settings"
                self.assertTrue(page.request.put(journal, headers=headers, data={"recordUrl": True}).ok)
                self.check_journal_data_exists(page.request, api, project, headers)
                self.assertTrue(page.request.put(journal, headers=headers, data={"recordUrl": False}).ok)
                page.get_by_role("button", name="Refresh history").click()
                expect(rows).to_have_count(6)
                expect(rows.first).to_contain_text(f"Request journal · Project setting · updated by {username}")
                expect(rows.first).to_contain_text("record_url")
                schema = f"{api}/api/v1/projects/{project}/graphql-schema"
                original = "type Query { hello: String }"
                uploaded = page.request.put(schema + "?revision=0", headers={**headers, "Content-Type": "application/graphql"}, data=original)
                self.assertTrue(uploaded.ok, uploaded.text())
                snapshot = page.request.get(schema + "?view=configuration", headers=headers).json()
                self.assertEqual(snapshot["document"], original)
                revision = int(snapshot["revision"])
                self.assertGreater(revision, 0)
                for invalid in ("-1", "abc", "1&revision=2", ""):
                    self.assertEqual(page.request.put(schema + "?revision=" + invalid, headers=headers, data=original).status, 400)
                self.assertEqual(page.request.put(schema + "?revision=0", headers=headers, data=original).status, 409)
                self.assertEqual(page.request.delete(schema + "?revision=0", headers=headers).status, 400)
                self.assertEqual(page.request.delete(schema + "?revision=" + str(revision + 1), headers=headers).status, 409)
                self.assertEqual(page.request.get(schema, headers=headers).text(), original)
                page.get_by_role("button", name="Refresh history").click()
                expect(rows).to_have_count(7)
                expect(rows.first).to_contain_text(f"GraphQL · API contract · created by {username}")
                with page.expect_download() as pending:
                    page.get_by_role("button", name="Download history (NDJSON)").click()
                download = pending.value
                self.assertEqual(download.suggested_filename, f"project-{project}-audit.ndjson")
                content = download.path().read_text(encoding="utf-8")
                events = [json.loads(line) for line in content.splitlines()]
                self.assertEqual([e["action"] for e in events],
                                 ["CREATE", "UPDATE", "DELETE", "CREATE", "CREATE", "UPDATE", "CREATE"])
                self.assertEqual(len({uuid.UUID(e["eventId"]) for e in events}), 7)
                self.assertEqual({e["parentEntity"]["id"] for e in events}, {project})
                self.assertEqual({e["principal"]["name"] for e in events}, {username})
                self.assertNotIn("private-sample", content)
                page.get_by_text("API versions", exact=True).click()
                versions_url = f"{api}/api/v1/projects/{project}/versions"
                versions = page.request.get(versions_url, headers=headers).json()["versions"]
                self.assertEqual(len(versions), 6)
                page.get_by_label("Version", exact=True).select_option(versions[-2]["id"])
                page.get_by_role("button", name="REST stub · Stock check · updated").click()
                diff = page.get_by_role("table", name="Changed version fields")
                expect(diff.get_by_role("row").filter(has_text="response_body")).to_contain_text("ready")
                expect(diff.get_by_role("row").filter(has_text="response_body")).to_contain_text("unavailable")
                page.get_by_label("Compare with latest").check()
                page.get_by_role("button", name="REST stub · Stock check · deleted").click()
                expect(diff.get_by_role("row").filter(has_text="response_body")).to_contain_text("unavailable")
                expect(diff.get_by_role("columnheader", name="Latest version")).to_be_visible()
                restore = page.get_by_role("button", name="Restore selected state")
                page.once("dialog", lambda dialog: dialog.dismiss())
                restore.click()
                self.assertEqual(page.request.get(versions_url, headers=headers).json()["versions"], versions)
                page.once("dialog", lambda dialog: dialog.accept())
                restore.click()
                expect(page.get_by_text("Restore completed at version #", exact=False)).to_be_visible()
                public = page.request.get(f"{api}/projects/{project}/stock")
                self.assertEqual((public.status, public.text()), (200, "unavailable"))
                after_restore = page.request.get(versions_url, headers=headers).json()["versions"]
                self.assertEqual(len(after_restore), 7)
                self.assertEqual(after_restore[0]["actor"], username)
                page.get_by_label("Compare with latest").uncheck()
                page.get_by_label("Version", exact=True).select_option(versions[1]["id"])
                page.get_by_role("button", name="Journal settings · updated").click()
                expect(diff.get_by_role("row").filter(has_text="record_url")).to_contain_text("true")
                page.once("dialog", lambda dialog: dialog.accept())
                with page.expect_response(lambda r: r.url.endswith("/restore") and r.request.method == "POST") as restored:
                    page.get_by_role("button", name="Restore before state").click()
                self.assertTrue(restored.value.ok)
                self.assertTrue(page.request.get(journal, headers=headers).json()["recordUrl"])
                expect(rows.first).to_contain_text("Request journal · Project setting · updated")

                def restore_previous_state(label):
                    head = page.request.get(versions_url, headers=headers).json()["versions"][0]["id"]
                    page.get_by_role("button", name="Refresh versions").click()
                    page.get_by_label("Version", exact=True).select_option(head)
                    page.get_by_role("button", name=label + " · updated").click()
                    page.once("dialog", lambda dialog: dialog.accept())
                    with page.expect_response(lambda r: r.url.endswith("/restore") and r.request.method == "POST") as result:
                        page.get_by_role("button", name="Restore before state").click()
                    self.assertTrue(result.value.ok)

                graphql = f"{api}/projects/{project}/graphql"
                self.assertTrue(page.request.put(schema, headers=headers, data="type Query { stock: Int! }").ok)
                query = page.request.post(graphql, data={"query": "{stock}"})
                self.assertIn("stock", query.json()["data"])
                restore_previous_state("GraphQL schema")
                query = page.request.post(graphql, data={"query": "{hello}"})
                self.assertIn("hello", query.json()["data"])

                contract = f"{api}/api/v1/projects/{project}/openapi-contract"
                operation = {"responses": {"200": {"description": "Stock level"}}, "parameters": [
                    {"name": "location", "in": "query", "required": True, "schema": {"type": "string"}}]}
                spec = {"openapi": "3.0.3", "info": {"title": "Inventory", "version": "1"}, "paths": {"/stock": {"get": operation}}}
                stock = f"{api}/projects/{project}/stock"
                self.assertTrue(page.request.put(contract, headers=headers, data=spec).ok)
                self.assertEqual(page.request.get(stock).status, 400)
                self.assertTrue(page.request.put(contract, headers=headers, params={"mode": "soft"}, data=spec).ok)
                self.assertEqual(page.request.get(stock).status, 200)
                restore_previous_state("OpenAPI contract")
                self.assertEqual(page.request.get(stock).status, 400)
                self.assertEqual(page.request.get(stock, params={"location": "A"}).text(), "unavailable")

                rate_limits = f"{api}/api/v1/projects/{project}/rate-limits"
                policy = {"rateLimits": {"inventory": {"rate": 1, "unit": "days", "burst": 0}}, "default": "inventory"}
                self.assertTrue(page.request.put(rate_limits, headers=headers, data=policy).ok)
                stock_at_a = stock + "?location=A"
                self.assertEqual(page.request.get(stock_at_a).status, 200)
                self.assertEqual(page.request.get(stock_at_a).status, 429)
                policy["rateLimits"]["inventory"]["burst"] = 3
                self.assertTrue(page.request.put(rate_limits, headers=headers, data=policy).ok)
                self.assertEqual(page.request.get(stock_at_a).status, 200)
                restore_previous_state("Rate limit · inventory")
                self.assertEqual(page.request.get(stock_at_a).status, 200)
                self.assertEqual(page.request.get(stock_at_a).status, 429)

                original = versions[-1]["id"]
                page.get_by_label("Version", exact=True).select_option(original)
                page.get_by_label("Compare with latest").check()
                rollback = page.get_by_role("button", name="Restore all changes")
                before = page.request.get(versions_url, headers=headers).json()["versions"]
                page.once("dialog", lambda dialog: dialog.dismiss())
                rollback.click()
                self.assertEqual(page.request.get(versions_url, headers=headers).json()["versions"], before)
                page.once("dialog", lambda dialog: dialog.accept())
                with page.expect_response(lambda r: r.url.endswith("/restore") and r.request.method == "POST") as done:
                    rollback.click()
                self.assertTrue(done.value.ok, done.value.text())
                expect(page.get_by_text("No differences.", exact=True)).to_be_visible()
                self.assertEqual(page.request.get(stock).text(), "ready")
                self.assertEqual(page.request.get(schema, headers=headers).status, 204)
                self.assertEqual(page.request.get(rate_limits, headers=headers).json()["rateLimits"], {})
                self.assertEqual(page.request.get(source, headers=headers).text(), "item\nprivate-sample\n")
                self.assertEqual(len(page.request.get(versions_url, headers=headers).json()["versions"]), len(before) + 1)
            finally:
                browser.close()

    def test_builtin_template_catalogue(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        name = "Helpdesk " + uuid.uuid4().hex[:12]
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page(viewport={"width": 390, "height": 844})
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                page.get_by_label("Project name").fill(name)
                page.get_by_role("button", name="Start from a template").click()
                options = page.locator('optgroup[label="Built-in examples"] option')
                expect(options.first).to_be_attached()
                self.assertTrue({"jira-cloud", "resend", "discord", "hugging-face", "perplexity",
                                 "snowflake", "elevenlabs", "tavily", "whatsapp-business"}.issubset(
                    {value.removeprefix("builtin.") for value in options.evaluate_all("items => items.map(i => i.value)")}))
                page.get_by_label("Search templates").fill("Atlassian")
                page.get_by_label("API template", exact=True).select_option("builtin.jira-cloud")
                expect(page.get_by_text("/rest/api/3/issue/{issueIdOrKey}", exact=True)).to_be_visible()
                self.assertTrue(page.locator(".project-create").evaluate("e => e.scrollWidth <= e.clientWidth"))
                with page.expect_response(lambda r: "builtin.jira-cloud/projects?" in r.url and r.request.method == "POST") as response:
                    page.get_by_label("Create project").click()
                self.assertEqual(response.value.status, 201)
                project = response.value.json()["id"]
                expect(page.get_by_role("link").filter(has_text=name)).to_be_visible()
                issue = page.request.get(f"{api}/projects/{project}/rest/api/3/issue/DEMO-1")
                self.assertEqual(issue.json()["fields"]["status"]["name"], "In Progress")
            finally:
                browser.close()

    def test_template_catalogue(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        slug = "template-" + uuid.uuid4().hex[:12]
        name = "Orders " + slug
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page(viewport={"width": 390, "height": 844})
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                page.get_by_label("Project name").fill(name)
                headers = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                root = api + "/api/v1/api-templates"
                revision = page.request.get(root, headers=headers).json()["revision"]
                payload = {"revision": revision, "templates": [{
                    "name": "Orders", "slug": slug, "type": "Unstructured", "tags": ["commerce"],
                    "description": "Demo service", "mappings": [{
                        "request": {"method": "GET", "urlPath": "/orders"},
                        "response": {"status": 202, "body": "from catalogue"}}]}]}
                self.assertEqual(page.request.post(root + "/sync", headers=headers, data=payload).status, 200)
                page.get_by_role("button", name="Start from a template").click()
                page.get_by_label("Search templates").fill("commerce")
                page.get_by_label("API template", exact=True).select_option(slug)
                page.get_by_label("Use a custom subdomain").check()
                page.get_by_label("Mock subdomain", exact=True).fill(slug)
                expect(page.get_by_text("/orders", exact=True)).to_be_visible()
                self.assertTrue(page.locator(".project-create").evaluate("e => e.scrollWidth <= e.clientWidth"))
                with page.expect_response(lambda r: slug + "/projects?" in r.url and r.request.method == "POST") as response:
                    page.get_by_label("Create project").click()
                self.assertEqual(response.value.status, 201)
                project = response.value.json()["id"]
                metadata = page.request.get(f"{api}/api/v1/mock-apis/{project}", headers=headers)
                self.assertEqual(metadata.json()["mockApi"]["hostname"], slug)
                expect(page.get_by_role("link").filter(has_text=name)).to_be_visible()
                mock = page.request.get(f"{api}/projects/{project}/orders")
                self.assertEqual((mock.status, mock.text()), (202, "from catalogue"))
            finally:
                browser.close()

    def test_project_subdomain(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        label = "orders-" + uuid.uuid4().hex[:12]
        name = "Shop " + label
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(
                channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"),
                args=["--host-resolver-rules=MAP *.mock.localhost 127.0.0.1"],
            )
            try:
                page = browser.new_page(viewport={"width": 390, "height": 844})
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                page.get_by_label("Project name").fill(name)
                page.get_by_label("Use a custom subdomain").check()
                field = page.get_by_label("Mock subdomain", exact=True)
                field.fill("invalid.example")
                expect(page.get_by_label("Create project")).to_be_disabled()
                field.fill(label.upper())
                self.assertTrue(page.locator(".project-create").evaluate("e => e.scrollWidth <= e.clientWidth"))
                with page.expect_response(lambda r: r.url.endswith("/mock-apis") and r.request.method == "POST") as response:
                    page.get_by_label("Create project").click()
                self.assertEqual(response.value.status, 201)
                entry = response.value.json()["mockApi"]
                self.assertEqual(entry["hostname"], label)
                self.assertEqual(entry["host"], label + ".mock.localhost")
                expect(page.get_by_label("Use a custom subdomain")).not_to_be_checked()
                page.get_by_role("link").filter(has_text=name).click()
                parsed = urlsplit(api)
                port = f":{parsed.port}" if parsed.port else ""
                base = f"{parsed.scheme}://{entry['host']}{port}"
                expect(page.get_by_text(base, exact=True)).to_be_visible()
                page.reload()
                expect(page.get_by_text(base, exact=True)).to_be_visible()
                headers = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                stub = {"name": "probe", "method": "GET", "type": "text", "path": "/orders", "response_body": label}
                saved = page.request.post(f"{api}/api/v1/projects/{entry['id']}/stub", headers=headers, data=stub)
                self.assertTrue(saved.ok, saved.text())
                mock = page.goto(base + "/orders")
                self.assertEqual(mock.status, 200)
                self.assertEqual(mock.text(), label)
            finally:
                browser.close()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_PROXY_ORIGIN"), "requires an allowed origin pointing back to this test API")
    def test_proxy_stub_editor(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        origin = os.environ["SUPERMOCK_E2E_PROXY_ORIGIN"].rstrip("/")
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                expect(page.get_by_label("Project name")).to_be_visible()
                auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                projects = api + "/api/v1/projects"
                project = page.request.post(projects, headers=auth, data={"name": "proxy-" + uuid.uuid4().hex}).json()["id"]
                registry = f"{projects}/{project}/stub"
                upstream = {"name": "Upstream", "path": "/stock/items", "method": "GET", "type": "template",
                            "response_status": 202, "response_body": "{{request.headers.X-Channel}}/{{request.query.sku}}"}
                result = page.request.post(registry, headers=auth, data=upstream)
                self.assertTrue(result.ok, result.text())
                page.goto(f"{ui}/project/{project}/rest/stubs/create")
                page.get_by_label("Stub name").fill("Proxy")
                page.get_by_label("Request path", exact=True).fill("/shop/items")
                page.get_by_label("Response type", exact=True).select_option("proxy")
                page.get_by_label("Proxy base URL").fill(f"{origin}/projects/{project}/stock")
                page.get_by_label("Path prefix to remove").fill("/shop")
                page.get_by_role("button", name="Add request header").click()
                page.get_by_label("Header name 1", exact=True).fill("X-Channel")
                page.get_by_label("Header value 1", exact=True).fill("demo")
                with page.expect_response(lambda r: r.request.method == "POST" and r.url == registry) as created:
                    page.get_by_role("button", name="Create stub", exact=True).click()
                self.assertTrue(created.value.ok, created.value.text())
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                endpoint = f"{api}/projects/{project}/shop/items?sku=42"
                response = page.request.get(endpoint)
                self.assertEqual((response.status, response.text()), (202, "demo/42"))
                value = page.get_by_label("Header value 1", exact=True)
                expect(value).to_have_value("demo")
                value.fill("updated")
                with page.expect_response(lambda r: r.request.method == "PUT" and r.url.startswith(registry + "/")) as saved:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertTrue(saved.value.ok, saved.value.text())
                page.reload()
                expect(value).to_have_value("updated")
                response = page.request.get(endpoint)
                self.assertEqual((response.status, response.text()), (202, "updated/42"))
            finally:
                browser.close()

    @unittest.skipUnless(os.environ.get("SUPERMOCK_E2E_MULTI_USER"), "requires database-backed authentication")
    def test_http_requester_permissions(self):
        root = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
        with sync_playwright() as playwright:
            client = playwright.request.new_context()
            try:
                def login(user, password):
                    response = client.post(root + "/login", data={"user": user, "pwd": password})
                    self.assertTrue(response.ok)
                    return {"Authorization": "Bearer " + response.json()["accessToken"]}

                admin = login(os.environ["SUPERMOCK_E2E_USER"], os.environ["SUPERMOCK_E2E_PASSWORD"])
                user, password = "tester-" + uuid.uuid4().hex, uuid.uuid4().hex
                created = client.post(root + "/users", headers=admin, data={"username": user, "password": password})
                self.assertEqual(created.status, 201)
                member = login(user, password)
                project = client.post(root + "/projects", headers=admin, data={"name": user}).json()["id"]
                target = f"{root}/mock-apis/{project}/request"
                grant = f"{root}/projects/{project}/roles/user/{created.json()['id']}"
                journal = f"{root}/projects/{project}/stub-requests"
                request = {"method": "GET", "path": "/unmatched"}
                self.assertEqual(client.post(target, data=request).status, 401)
                self.assertEqual(client.post(target, headers=member, data=request).status, 403)
                self.assertEqual(client.put(grant, headers=admin, data={"role": "read"}).status, 204)
                self.assertEqual(client.post(target, headers=member, data=request).status, 403)
                self.assertFalse(client.get(journal, headers=admin).json())
                self.assertEqual(client.put(grant, headers=admin, data={"role": "write"}).status, 204)
                result = client.post(target, headers=member, data=request)
                self.assertEqual(result.status, 200)
                self.assertEqual(result.json()["status"], 404)
                entry, = client.get(journal, headers=admin).json()
                self.assertEqual(entry["path"], "/unmatched")
            finally:
                client.dispose()

    def check_run_via_cli(self, page, api, project, auth):
        page.get_by_role("button", name="Run via CLI").click()
        command = page.get_by_label("CLI run command").inner_text()
        directory = ".wiremock-" + project
        pull, run = (shlex.split(part) for part in command.split(" && "))
        self.assertEqual(pull, ["supermock", "mock-apis", "pull", project, "--api",
                                api.removesuffix("/api/v1"), "--wiremock-dir", directory])
        self.assertEqual(run, ["supermock", "run", "--wiremock-dir", directory])
        page.get_by_role("button", name="Run via CLI").click()
        cli = os.environ.get("SUPERMOCK_E2E_RECORD_CLI")
        if not cli:
            return
        with tempfile.TemporaryDirectory() as folder:
            env = {**os.environ, "WMC_CONFIG_DIR": folder, "WMC_RUN_PROFILE": ""}
            subprocess.run([cli, *pull[1:]], cwd=folder, check=True, timeout=30,
                           env={**env, "SUPERMOCK_TOKEN": auth["Authorization"].removeprefix("Bearer ")})
            # Read the actual listening address. A valid manifest may use
            # either flow or block YAML for the generated services map.
            log = Path(folder) / "runner.log"
            with log.open("wb") as output:
                proc = subprocess.Popen([cli, *run[1:]], cwd=folder, env=env, stdout=output)
                try:
                    for _ in range(100):
                        self.assertIsNone(proc.poll(), "CLI runner stopped before serving a request")
                        ready = re.search(r"(?m)^Serving .+ at http://127\.0\.0\.1:(\d+)$", log.read_text(encoding="utf-8"))
                        if ready:
                            break
                        time.sleep(0.1)
                    else:
                        self.fail("CLI runner did not report a local HTTP listener")
                    req = Request(f"http://127.0.0.1:{ready.group(1)}/echo?q=local",
                                  data=b"42", headers={"X-Mode":"cli"})
                    with urlopen(req, timeout=5) as response:
                        self.assertEqual(response.status, 201)
                        self.assertEqual(response.read(), b"local cli 42")
                finally:
                    if proc.poll() is None:
                        proc.terminate()
                    proc.wait(timeout=10)

    def test_http_method_stubs(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                name = "methods-" + uuid.uuid4().hex[:8]
                page.get_by_label("Project name").fill(name)
                page.get_by_label("Create project").click()
                page.get_by_role("link").filter(has_text=name).click()
                project = re.search(r"/project/(\d+)", page.url).group(1)
                auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                root = f"{api}/api/v1/projects/{project}"
                contract = {"openapi": "3.0.3", "info": {"title": "Lab", "version": "1"}, "paths": {
                    "/lookup": {"trace": {"operationId": "inspectLookup", "responses": {"200": {"description": "OK"}}}}
                }}
                saved = page.request.put(root + "/openapi-contract", params={"mode": "none"}, headers=auth, data=contract)
                self.assertEqual(saved.status, 204, saved.text())
                page.get_by_role("link").filter(has_text="REST API").click()
                listing = page.get_by_role("region", name="REST stubs")
                listing.get_by_role("button", name="Tree view").click()
                listing.get_by_role("link", name="Add stub for TRACE /lookup").click()
                for method, payload in [("TRACE", ""), ("QUERY", "city=Omsk")]:
                    if method == "QUERY":
                        page.goto(f"{ui}/project/{project}/rest/stubs")
                        page.get_by_role("link", name="Add stub", exact=True).click()
                        page.get_by_label("Stub name", exact=True).fill("lookupByCity")
                        page.get_by_label("HTTP method", exact=True).select_option(method)
                        page.get_by_label("Request path", exact=True).fill("/lookup")
                    expect(page.get_by_label("HTTP method", exact=True)).to_have_value(method)
                    page.get_by_label("Response type", exact=True).select_option("template")
                    page.get_by_label("Response body", exact=True).fill("mock:{{request.method}}|{{{request.body}}}")
                    page.get_by_role("button", name="Create stub", exact=True).click()
                    page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                    expect(page.get_by_label("HTTP method", exact=True)).to_have_value(method)
                    page.get_by_role("button", name="Test request", exact=True).click()
                    form = page.get_by_role("form", name="Test HTTP request")
                    form.get_by_label("Test method").select_option(method)
                    form.get_by_label("Test path").fill("/lookup")
                    form.get_by_label("Test body").fill(payload)
                    form.get_by_role("button", name="Send request").click()
                    expected = f"mock:{method}|{payload}"
                    expect(page.get_by_role("region", name="HTTP test result")).to_contain_text(expected)
                    direct = Request(f"{api}/projects/{project}/lookup", method=method,
                                     data=payload.encode() if payload else None)
                    with urlopen(direct, timeout=10) as response:
                        self.assertEqual(response.read().decode(), expected)
                    logs = page.request.get(root + "/stub-requests", params={"method": method}, headers=auth).json()
                    self.assertEqual([(row["method"], row["matched"]) for row in logs], [(method, True)] * 2)
            finally:
                browser.close()

    def test_openapi_operation_tree(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                name = "operations-" + uuid.uuid4().hex[:8]
                page.get_by_label("Project name").fill(name)
                page.get_by_label("Create project").click()
                page.get_by_role("link").filter(has_text=name).click()
                project = re.search(r"/project/(\d+)", page.url).group(1)
                auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                contract = f"{api}/projects/{project}/openapi-contract"
                document = """openapi: 3.0.3
info: {title: Orders, version: '1'}
paths:
  /orders/{id}:
    parameters:
      - {name: id, in: path, required: true, schema: {type: string}}
    get:
      operationId: findOrder
      responses:
        '200': {description: OK}
    post:
      operationId: submitOrder
      summary: Submit order
      responses:
        '201': {description: Created}
        '404': {description: Missing}
"""
                saved = page.request.put(contract, params={"mode": "none", "generateStubs": "false"},
                                          headers={**auth, "Content-Type": "application/yaml"}, data=document)
                self.assertEqual(saved.status, 204, saved.text())
                page.get_by_role("link").filter(has_text="Manage endpoints").click()
                listing = page.get_by_role("region", name="REST stubs")
                expect(listing.get_by_text("No request stubs yet")).to_be_visible()
                listing.get_by_role("button", name="Tree view").click()
                expect(listing.get_by_text("findOrder", exact=True)).to_be_visible()
                expect(listing.get_by_text("submitOrder", exact=True)).to_be_visible()
                expect(listing.get_by_text(re.compile("No stub for this method and path"))).to_have_count(2)
                listing.get_by_label("Search HTTP stubs").fill("SUBMITorder")
                expect(listing.get_by_text("findOrder", exact=True)).to_have_count(0)
                expect(listing.get_by_text("Submit order", exact=True)).to_be_visible()
                expect(listing).to_contain_text("201, 404")
                self.assertFalse(page.request.get(f"{api}/projects/{project}/stub", headers=auth).json())
                edit = listing.get_by_role("button", name="Edit operation POST /orders/{id}")
                edit.click()
                editor = page.get_by_label("OpenAPI document", exact=True)
                expect(editor).to_be_focused()
                self.assertEqual(editor.evaluate("el => el.value.slice(el.selectionStart, el.selectionEnd)"), "post")
                changed = document.replace("Submit order", "Create order")
                editor.fill(changed)
                edit.click()
                expect(page.get_by_text(re.compile("Your draft is unchanged"))).to_be_visible()
                expect(editor).to_have_value(changed)
                page.get_by_role("button", name="Save document", exact=True).click()
                expect(listing.get_by_text("Create order", exact=True)).to_be_visible()
                self.assertEqual(page.request.get(contract, headers=auth).text(), changed)
                listing.get_by_role("link", name="Add stub for POST /orders/{id}").click()
                expect(page.get_by_label("Stub name", exact=True)).to_have_value("submitOrder")
                expect(page.get_by_label("Request path", exact=True)).to_have_value("/orders/{id}")
                expect(page.get_by_label("HTTP method", exact=True)).to_have_value("POST")
                expect(page.get_by_label("Status code", exact=True)).to_have_value("201")
                self.assertFalse(page.request.get(f"{api}/projects/{project}/stub", headers=auth).json())
                page.get_by_label("Response body", exact=True).fill('{"submitted":true}')
                page.get_by_role("button", name="Create stub", exact=True).click()
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                response = page.request.post(f"{api.removesuffix('/api/v1')}/projects/{project}/orders/42")
                self.assertEqual((response.status, response.json()), (201, {"submitted": True}))
                page.goto(f"{ui}/project/{project}/rest/stubs#manage")
                listing.get_by_role("button", name="Tree view").click()
                expect(listing.get_by_text("submitOrder", exact=True)).to_have_count(2)
                expect(listing.get_by_text(re.compile("No stub for this method and path"))).to_have_count(1)
            finally:
                browser.close()

    def test_clear_http_stubs(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                name = "clear-" + uuid.uuid4().hex[:8]
                page.get_by_label("Project name").fill(name)
                page.get_by_label("Create project").click()
                page.get_by_role("link").filter(has_text=name).click()
                project = re.search(r"/project/(\d+)", page.url).group(1)
                auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                registry = f"{api}/api/v1/projects/{project}/stub"
                for key in ["alpha", "beta"]:
                    saved = page.request.post(registry, headers=auth, data={
                        "name": key, "method": "GET", "path": "/items/" + key, "type": "text",
                        "response_body": key, "response_status": 200,
                    })
                    self.assertTrue(saved.ok, saved.text())
                target = f"{api}/projects/{project}/items/alpha"
                self.assertEqual(page.request.get(target).text(), "alpha")
                page.get_by_role("link").filter(has_text="Manage endpoints").click()
                listing = page.get_by_role("region", name="REST stubs")
                expect(listing.get_by_role("link")).to_have_count(2)
                tree = listing.get_by_role("button", name="Tree view")
                tree.click()
                branch = listing.locator("summary").filter(has_text="/items")
                expect(branch).to_contain_text("/items 2")
                branch.click()
                expect(listing.get_by_role("link")).to_have_count(0)
                listing.get_by_label("Search HTTP stubs").fill("GET beta")
                expect(listing.get_by_role("link")).to_have_count(1)
                link = listing.get_by_role("link", name=re.compile("beta"))
                self.assertEqual(link.get_attribute("href"), f"/project/{project}/rest/stubs/{saved.json()['id']}")
                link.click()
                expect(page.get_by_role("region", name="Edit response", exact=True)).to_be_visible()
                expect(page.get_by_role("button", name="Delete all HTTP stubs")).to_have_count(0)
                page.go_back()
                expect(listing.get_by_role("link")).to_have_count(2)
                clear = page.get_by_role("button", name="Delete all HTTP stubs")
                page.once("dialog", lambda dialog: dialog.dismiss())
                clear.click()
                self.assertEqual(len(page.request.get(registry, headers=auth).json()), 2)
                page.get_by_role("button", name="Show request log").click()
                log = page.get_by_role("region", name="Request log")
                expect(log.get_by_role("link", name=re.compile("^Open stub #"))).to_have_count(1)
                page.once("dialog", lambda dialog: dialog.accept())
                clear.click()
                expect(listing.get_by_text("No request stubs yet")).to_be_visible()
                expect(clear).to_be_disabled()
                expect(log).to_contain_text("GET /items/alpha")
                expect(log).to_contain_text("Matched stub unavailable")
                self.assertEqual(page.request.get(target).status, 404)
            finally:
                browser.close()

    def test_project_directory(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                directory = page.get_by_role("region", name="Project directory")
                expect(directory).to_be_visible()
                auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                prefix = "list-" + uuid.uuid4().hex[:8]
                for suffix in ["-beta", "-alpha"]:
                    created = page.request.post(f"{api}/api/v1/projects", headers=auth, data={"name": prefix + suffix})
                    self.assertTrue(created.ok, created.text())
                project = created.json()["id"]
                stub = {"name": "Health", "method": "GET", "path": "/health", "type": "text",
                        "response_status": 200, "response_body": "ready"}
                saved = page.request.post(f"{api}/api/v1/projects/{project}/stub", headers=auth, data=stub)
                self.assertTrue(saved.ok, saved.text())
                search = directory.get_by_label("Search projects")
                search.fill(prefix.upper())
                rows = directory.get_by_role("link")
                expect(rows).to_have_count(2)
                directory.get_by_label("Sort projects").select_option("name")
                expect(rows.first).to_contain_text(prefix + "-alpha")
                directory.get_by_label("Project protocol").select_option("http")
                expect(rows).to_have_count(1)
                expect(rows).to_contain_text("HTTP")
                base = rows.locator("code").inner_text()
                self.assertEqual(base, f"{api}/projects/{project}")
                self.assertEqual(page.request.get(base + "/health").text(), "ready")
                directory.get_by_label("My project role").select_option("read")
                expect(directory.get_by_text("No projects match these filters.")).to_be_visible()
                directory.get_by_label("My project role").select_option("admin")
                expect(rows).to_have_count(1)
                page.set_viewport_size({"width": 375, "height": 760})
                self.assertTrue(directory.evaluate("el => el.scrollWidth <= el.clientWidth"))
                page.get_by_label("Project name").fill(prefix + "-new")
                page.get_by_label("Create project").click()
                expect(search).to_have_value("")
                expect(rows.filter(has_text=prefix + "-new")).to_be_visible()
                expect(directory.get_by_label("Project protocol")).to_have_value("")
            finally:
                browser.close()

    def test_http_requester_ui(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/") + "/api/v1"
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                name = "requester-" + uuid.uuid4().hex[:8]
                page.get_by_label("Project name").fill(name)
                page.get_by_label("Create project").click()
                page.get_by_role("link").filter(has_text=name).click()
                expect(page.get_by_role("button", name="Test request")).to_be_visible()
                project = re.search(r"/project/(\d+)", page.url).group(1)
                auth = {"Authorization": "Bearer " + page.evaluate("localStorage.getItem('auth-token')")}
                stub = {"name": "Echo", "method": "POST", "path": "/echo", "type": "template",
                        "response_status": 201, "response_headers": json.dumps({"X-Tag": ["one", "two"]}),
                        "response_body": "{{request.query.q}} {{request.headers.X-Mode}} {{request.body}}"}
                created = page.request.post(f"{api}/projects/{project}/stub", headers=auth, data=stub)
                self.assertTrue(created.ok, created.text())
                self.check_run_via_cli(page, api, project, auth)
                page.get_by_role("link").filter(has_text="Manage endpoints").click()
                page.get_by_role("button", name="Show request log").click()
                expect(page.get_by_text("No requests recorded yet.")).to_be_visible()
                page.keyboard.press("Shift+T")
                form = page.get_by_role("form", name="Test HTTP request")
                expect(form).to_be_visible()
                form.get_by_label("Test method").select_option("POST")
                form.get_by_label("Test path").fill("/echo?q=order")
                form.get_by_label("Test headers (JSON)").fill('{"X-Mode":"preview"}')
                form.get_by_label("Test body").fill("42")
                form.get_by_role("button", name="Send request").click()
                result = page.get_by_role("region", name="HTTP test result")
                expect(result).to_contain_text("HTTP 201")
                expect(result).to_contain_text("order preview 42")
                result.get_by_text("Response headers", exact=False).click()
                expect(result).to_contain_text("X-Tag: one")
                expect(result).to_contain_text("X-Tag: two")
                expect(page.locator("#request-log")).to_contain_text("POST /echo")
                page.set_viewport_size({"width": 390, "height": 840})
                self.assertTrue(form.evaluate("el => el.getBoundingClientRect().right <= innerWidth && el.scrollWidth <= el.clientWidth + 1"))
                page.keyboard.press("Shift+T")
                expect(form).not_to_be_visible()
                page.get_by_role("button", name="Test request").click()
                expect(form.get_by_label("Test body")).to_have_value("42")
                page.keyboard.press("Shift+T")
                log = page.get_by_role("region", name="Request log")
                stub_id = created.json()["id"]
                expect(log.get_by_text("Echo", exact=True)).to_be_visible()
                self.check_filtered_log_refresh(page, log, project)
                log.get_by_role("link", name=f"Open stub #{stub_id}", exact=True).click()
                page.wait_for_url(f"{ui}/project/{project}/rest/stubs/{stub_id}")
                expect(page.get_by_role("region", name="Edit response", exact=True)).to_be_visible()
            finally:
                browser.close()

    def check_filtered_log_refresh(self, page, log, project):
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        refresh = log.get_by_role("button", name="Refresh request log")
        path = log.get_by_label("Log path", exact=True)
        path.fill("invalid")
        expect(refresh).to_be_disabled()
        path.fill("/external")
        expect(log.get_by_text("No requests match this filter.")).to_be_visible()
        response = page.request.get(f"{api}/projects/{project}/external")
        self.assertEqual(response.status, 404)
        refresh.click()
        expect(log).to_contain_text("GET /external")
        # A near miss may mention /echo even when its request is excluded.
        entries = log.locator("[data-request-id]")
        expect(entries).to_have_count(1)
        expect(log.get_by_role("link", name=re.compile("^Open stub #"))).to_have_count(0)
        expect(path).to_have_value("/external")
        path.fill("")
        expect(entries).to_have_count(2)

    def test_workspace_shortcuts(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            try:
                page = browser.new_page()
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                name = page.get_by_label("Project name")
                name.fill("draft")
                name.press("Shift+M")
                expect(name).to_have_value("draftM")
                page.get_by_role("link", name="My profile").click()
                expect(page.get_by_role("heading", name="Continue building")).to_be_visible()
                page.keyboard.press("Shift+/")
                guide = page.get_by_role("dialog", name="Keyboard shortcuts")
                expect(guide).to_be_visible()
                expect(guide).to_contain_text("Go to data sources")
                page.keyboard.press("Shift+D")
                expect(guide).to_be_visible()
                page.keyboard.press("Escape")
                expect(guide).not_to_be_visible()
                page.keyboard.press("Shift+D")
                expect(page.get_by_role("region", name="Data source access")).to_be_visible()
                page.get_by_role("button", name="Data source access").click()
                page.keyboard.press("Shift+D")
                expect(page.get_by_role("region", name="Data source access")).to_be_visible()
                page.keyboard.press("Shift+M")
                page.wait_for_url(f"{ui}/projects")
            finally:
                browser.close()

    def test_project_navigation_and_operations(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        name = "navigation-" + uuid.uuid4().hex[:10]
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome"))
            page = browser.new_page()
            page.goto(ui + "/login?redirect=/projects")
            page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
            page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
            page.get_by_role("button", name="Sign in", exact=True).click()

            def check_layout(screen):
                for width in (1360, 390):
                    page.set_viewport_size({"width": width, "height": 900})
                    self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"),
                                    f"{screen} overflows at {width}px")
                page.set_viewport_size({"width": 1360, "height": 900})

            page.get_by_label("Project name").fill(name)
            page.get_by_label("Create project").click()
            link = page.get_by_role("link").filter(has_text=name)
            expect(link).to_be_visible()
            check_layout("projects")
            link.click()
            expect(page.get_by_role("heading", name=name)).to_be_visible()
            project_id = page.url.split("/")[-1]
            check_layout("overview")
            with page.expect_response("**/api/v1/operations") as response:
                page.get_by_role("button", name="API explorer").click()
            catalog = response.value.json()
            dialog = page.get_by_role("dialog", name="Management API explorer")
            rows = dialog.locator(".operation-results button")
            expect(rows).to_have_count(len(catalog))
            self.assertEqual(rows.all_text_contents(), [op["method"] + op["path"] for op in catalog])
            for op in catalog:
                self.assertRegex(op["path"], r"^/(?:[a-zA-Z0-9_./-]|\{\w+\})+$")
            dialog.get_by_role("searchbox").fill("GET /mock-apis/{project_id}/requests")
            rows.filter(has_text="GET/mock-apis/{project_id}/requests").first.click()
            expect(dialog.get_by_label("project id")).to_have_value(project_id)
            dialog.get_by_role("button", name="Send request").click()
            expect(dialog.get_by_text("HTTP 200", exact=True)).to_be_visible()
            check_layout("explorer")
            page.keyboard.press("Escape")

            page.get_by_role("link").filter(has_text="GraphQL").click()
            expect(page.get_by_label("GraphQL schema file")).to_be_visible()
            check_layout("graphql")
            tabs = page.get_by_role("navigation", name="Project sections")
            tabs.get_by_text("Overview").click()
            page.get_by_role("link").filter(has_text="Request log").click()
            expect(page.get_by_role("region", name="Request log")).to_be_focused()
            check_layout("journal")
            tabs.get_by_text("State & scenarios").click()
            expect(page.get_by_label("Default state context")).to_be_visible()
            check_layout("state")
            tabs.get_by_text("Manage endpoints").click()
            expect(page.get_by_role("heading", name="Traffic & stubs")).to_be_visible()
            page.get_by_text("Endpoint tools").click()
            expect(page.get_by_role("heading", name="Traffic & stubs")).to_be_hidden()
            page.get_by_text("Endpoint tools").click()
            expect(page.get_by_role("heading", name="Traffic & stubs")).to_be_visible()
            page.get_by_role("link", name="Add stub").click()
            expect(page.get_by_label("Stub name")).to_be_visible()
            check_layout("create")
            page.get_by_label("Stub name").fill("Health")
            page.get_by_label("Request path").fill("/health")
            page.get_by_label("Response body", exact=True).fill('{"ok":true}')
            page.locator('form.stub-form button[type="submit"]').click()
            page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
            expect(page.get_by_role("button", name="Save", exact=True)).to_be_visible()
            check_layout("edit")
            page.get_by_role("navigation", name="Project shortcuts").get_by_role("link", name="All projects").click()
            expect(link).to_be_visible()
            page.get_by_role("link", name="My profile").click()
            page.get_by_role("button", name="View usage").click()
            expect(page.get_by_text("Matched requests", exact=True)).to_be_visible()
            page.get_by_role("button", name="Switch to dark theme").click()
            check_layout("profile")
            page.goto(f"{ui}/portal/{project_id}")
            expect(page.get_by_text("This API reference is unavailable.")).to_be_visible()
            check_layout("portal")
            browser.close()

    def test_first_stub_and_request_log(self):
        ui = os.environ["SUPERMOCK_E2E_UI"].rstrip("/")
        api = os.environ["SUPERMOCK_E2E_API"].rstrip("/")
        project = f"browser-test-{uuid.uuid4().hex}"
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(
                channel=os.environ.get("SUPERMOCK_E2E_BROWSER", "chrome")
            )

            context = browser.new_context()
            page = context.new_page()
            try:
                page.goto(f"{ui}/login?redirect=/projects")
                page.get_by_label("Username", exact=True).fill(os.environ["SUPERMOCK_E2E_USER"])
                page.get_by_label("Password", exact=True).fill(os.environ["SUPERMOCK_E2E_PASSWORD"])
                page.get_by_role("button", name="Sign in", exact=True).click()
                page.get_by_label("Project name").fill(project)
                page.get_by_label("Create project").click()
                page.get_by_role("link").filter(has_text=project).click()
                expect(page.get_by_role("button", name="gRPC stubs")).to_be_visible()
                page.keyboard.press("Shift+R")
                expect(page.get_by_role("region", name="Request log")).to_be_focused()
                page.go_back()
                expect(page.get_by_role("button", name="gRPC stubs")).to_be_visible()
                self.check_grpc_status_editor(page, api)
                page.get_by_role("link").filter(has_text="REST API").click()
                expect(page.get_by_text("No request stubs yet")).to_be_visible()
                project_id = re.search(r"/project/(\d+)/", page.url).group(1)
                page.get_by_role("link", name="Add stub").click()
                page.get_by_label("Stub name").fill("Hello")
                page.get_by_role("heading", name="Request", exact=True).click()
                page.keyboard.press("Shift+P")
                expect(page.get_by_role("heading", name="Response", exact=True)).to_be_focused()
                page.keyboard.press("Shift+O")
                expect(page.get_by_role("heading", name="Request", exact=True)).to_be_focused()
                for key, region in [("R", "Request log"), ("S", "REST stubs"), ("R", "Request log")]:
                    page.keyboard.press(f"Shift+{key}")
                    expect(page.get_by_role("region", name=region)).to_be_focused()
                page.get_by_role("button", name="Back to stub").click()
                expect(page.get_by_label("Stub name")).to_have_value("Hello")
                page.get_by_label("Request path").fill("/hello")
                page.get_by_label("Priority (1 is highest)").fill("9")
                page.get_by_label("Response body", exact=True).fill('{"hello":"world"}')
                with page.expect_response(lambda response: response.request.method == "POST" and response.url.endswith("/stub")) as added:
                    page.locator('form.stub-form button[type="submit"]').click()
                created_stub = added.value.json()
                self.assertGreater(created_stub["id"], 0)
                self.assertIsNotNone(datetime.fromisoformat(created_stub["created_at"].replace("Z", "+00:00")).tzinfo)
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                save_button = page.get_by_role("button", name="Save", exact=True)
                expect(save_button).to_be_visible()
                priority = page.get_by_label("Priority (1 is highest)")
                expect(priority).to_have_value("9")
                priority.fill("7")
                page.locator(".stub-form h3").first.click()
                for key, section in [("P", "Response"), ("O", "Request")]:
                    page.keyboard.press(f"Shift+{key}")
                    expect(page.locator(".stub-form h3").filter(has_text=section)).to_be_focused()
                page.keyboard.press("Shift+R")
                expect(page.get_by_role("region", name="Request log")).to_be_focused()
                page.keyboard.press("Shift+S")
                expect(page.get_by_role("region", name="REST stubs")).to_be_focused()
                expect(priority).to_have_value("7")
                with page.expect_response(lambda response: response.request.method == "PUT" and "/stub/" in response.url) as saved:
                    save_button.click()
                self.assertTrue(saved.value.ok)
                self.assertEqual(saved.value.request.post_data_json["priority"], 7)
                self.assertEqual(saved.value.json()["priority"], 7)
                self.assertEqual(saved.value.json()["created_at"], created_stub["created_at"])

                mock = browser.new_page()
                response = mock.goto(f"{api}/projects/{project_id}/hello")
                self.assertEqual(response.status, 200)
                self.assertEqual(response.json(), {"hello": "world"})
                mock.close()

                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                page.get_by_role("button", name="Show request log").click()
                expect(page.locator(".request-log [data-request-id]")).to_contain_text(re.compile(r"GET /hello\s*·\s*200\s+(?:·\s*)?matched\b"))
                missing = page.request.get(f"{api}/projects/{project_id}/missing")
                self.assertEqual(missing.status, 404)
                page.get_by_label("Show requests").select_option("false")
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("GET /missing")
                page.get_by_text("Closest stubs", exact=True).click()
                expect(page.locator(".request-log li")).to_contain_text("Hello · GET /hello · Mismatch: path")
                page.get_by_label("Search log").fill("hElLo")
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("GET /missing")
                page.get_by_label("Search log").fill("missing%_")
                expect(page.get_by_text("No requests match this filter.")).to_be_visible()
                page.get_by_label("Search log").fill("")
                page.get_by_label("Show requests").select_option("true")
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("GET /hello")
                journal = f"{api}/api/v1/projects/{project_id}/stub-requests"
                token = page.evaluate("localStorage.getItem('auth-token')")
                auth = {"Authorization": f"Bearer {token}"}
                for filters, count in [
                    ({"limit": "1"}, 2),
                    ({"method": "get", "path": "/hello", "status": "200", "matched": "true"}, 1),
                    ({"path": "/hello", "matched": "false"}, 0),
                    ({"search": "hElLo"}, 2),
                    ({"search": "missing", "matched": "true"}, 0),
                ]:
                    result = page.request.get(journal, params={"view": "count", **filters}, headers=auth)
                    self.assertEqual(result.status, 200)
                    self.assertEqual(result.json(), {"count": count})

                refused = page.request.delete(journal, params={"matched": "true"}, headers=auth)
                self.assertEqual(refused.status, 400)
                other = page.request.post(f"{api}/api/v1/projects", data={"name": project + "-other"}, headers=auth)
                self.assertTrue(other.ok)
                created = other.json()
                other_id = created["id"]
                self.assertGreater(other_id, 0)
                self.assertIsNotNone(datetime.fromisoformat(created["created_at"].replace("Z", "+00:00")).tzinfo)
                persisted = page.request.get(f"{api}/api/v1/projects/{other_id}", headers=auth)
                self.assertEqual(persisted.json(), created)
                self.assertEqual(page.request.get(f"{api}/projects/{other_id}/other").status, 404)
                missing_entry, = page.request.get(journal, params={"matched": "false"}, headers=auth).json()
                entry_id = missing_entry["request_id"]
                self.assertEqual(entry_id, str(missing_entry["id"]))
                entry_url = f"{journal}/{entry_id}"
                fetched = page.request.get(entry_url, headers=auth)
                self.assertEqual(fetched.status, 200)
                self.assertEqual(fetched.json(), missing_entry)
                self.assertEqual(page.request.get(f"{entry_url}?limit=1", headers=auth).status, 400)
                self.assertEqual(page.request.get(f"{journal}/invalid", headers=auth).status, 400)
                self.assertEqual(page.request.get(f"{api}/api/v1/projects/{other_id}/stub-requests/{entry_id}", headers=auth).status, 404)
                self.assertEqual(page.request.delete(f"{api}/api/v1/projects/{other_id}/stub-requests/{entry_id}", headers=auth).status, 404)
                page.get_by_label("Show requests").select_option("false")
                remove = page.get_by_role("button", name=f"Delete request {entry_id}", exact=True)
                page.once("dialog", lambda dialog: dialog.dismiss())
                remove.click()
                expect(remove).to_be_visible()
                page.once("dialog", lambda dialog: dialog.accept())
                remove.click()
                expect(page.get_by_text("No requests match this filter.")).to_be_visible()
                self.assertEqual(page.request.delete(f"{journal}/{entry_id}", headers=auth).status, 404)
                self.assertEqual(page.request.get(entry_url, headers=auth).status, 404)
                self.assertEqual([entry["path"] for entry in page.request.get(journal, headers=auth).json()], ["/hello"])
                for _ in range(2):
                    self.assertEqual(page.request.get(f"{api}/projects/{project_id}/bulk").status, 404)
                page.get_by_label("Log method").fill("get")
                page.get_by_label("Log status").fill("404")
                page.get_by_label("Log path").fill("/bulk")
                expect(page.locator(".request-log [data-request-id]")).to_have_count(2)
                bulk = page.get_by_role("button", name="Delete filtered requests")
                page.once("dialog", lambda dialog: dialog.dismiss())
                bulk.click()
                expect(page.locator(".request-log [data-request-id]")).to_have_count(2)
                page.once("dialog", lambda dialog: dialog.accept())
                bulk.click()
                expect(page.get_by_text("Deleted 2 matching requests.")).to_be_visible()
                expect(page.get_by_text("No requests match this filter.")).to_be_visible()
                self.assertEqual([entry["path"] for entry in page.request.get(journal, headers=auth).json()], ["/hello"])
                page.get_by_label("Log method").fill("")
                page.get_by_label("Log path").fill("")
                page.get_by_label("Log status").fill("")
                page.get_by_label("Show requests").select_option("true")
                page.once("dialog", lambda dialog: dialog.dismiss())
                page.get_by_role("button", name="Clear request log").click()
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("GET /hello")
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Clear request log").click()
                expect(page.get_by_text("No requests match this filter.")).to_be_visible()
                self.assertEqual(page.request.get(journal, params={"view": "count"}, headers=auth).json(), {"count": 0})
                self.assertEqual(page.request.delete(journal, headers=auth).status, 204)
                recording = page.get_by_role("checkbox", name="Record text request bodies", exact=False)
                expect(recording).not_to_be_checked()
                def set_recording(enabled):
                    with page.expect_response(lambda res: res.url.endswith("/journal-settings") and res.request.method == "PUT") as saved_setting:
                        recording.set_checked(enabled)
                    self.assertEqual(saved_setting.value.json(), {"recordBodies": enabled})
                set_recording(True)
                payload = "Warehouse: Tea_% <pick>"
                incoming = f"{api}/projects/{project_id}/body-search"
                self.assertEqual(page.request.post(incoming, data=payload).status, 404)
                self.assertEqual(page.request.post(incoming, data={"sku": "tea", "qty": 1.0}).status, 404)
                set_recording(False)
                self.assertEqual(page.request.post(incoming, data=payload).status, 404)
                page.get_by_label("Show requests").select_option("")
                page.get_by_label("Search log").fill("tea_%")
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("POST /body-search")
                page.get_by_text("Request body", exact=True).click()
                expect(page.locator(".request-log pre")).to_have_text(payload)
                self.assertEqual(page.request.get(journal, params={"view": "count", "bodyContains": "Tea_%"}, headers=auth).json(), {"count": 1})
                self.assertEqual(page.request.get(journal, params={"view": "count", "bodyContains": "tea_%"}, headers=auth).json(), {"count": 0})
                self.assertEqual(page.request.get(f"{api}/api/v1/projects/{other_id}/stub-requests", params={"search": "Tea_%"}, headers=auth).json(), [])
                page.get_by_label("Search log").fill("")
                body_patterns = page.get_by_label("Recorded body patterns")
                body_patterns.fill("[]")
                expect(page.get_by_text("Enter a nonempty JSON array of body matchers.")).to_be_visible()
                patterns = json.dumps([{"equalToJson": {"qty": 1, "sku": "tea"}}])
                body_patterns.fill(patterns)
                expect(page.locator(".request-log [data-request-id]")).to_have_count(1)
                self.assertEqual(page.request.get(journal, params={"view": "count", "bodyPatterns": patterns}, headers=auth).json(), {"count": 1})
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Delete filtered requests").click()
                expect(page.get_by_text("Deleted 1 matching requests.")).to_be_visible()
                body_patterns.fill("")
                self.assertEqual(page.request.post(journal + "/remove", params={"path": "/body-search"}, headers=auth).json(), {"deleted": 2})
                page.get_by_text("Choose request fields to record", exact=True).click()
                page.get_by_label("Header names (one per line)").fill("x-zone\nX-Absent")
                page.get_by_label("Query parameter names (one per line)").fill("tag")
                def save_fields():
                    with page.expect_response(lambda res: res.url.endswith("/journal-settings") and res.request.method == "PUT") as saved_fields:
                        page.get_by_role("button", name="Save recorded fields").click()
                    self.assertTrue(saved_fields.value.ok, saved_fields.value.text())
                save_fields()
                no_zone = f"{api}/projects/{project_id}/no-zone"
                self.assertEqual(page.request.get(no_zone+"?tag=green&tag=blue&secret=omit", headers={"X-Zone": "west", "X-Other": "omit"}).status, 404)
                page.get_by_label("Header names (one per line)").fill("")
                page.get_by_label("Query parameter names (one per line)").fill("")
                save_fields()
                self.assertEqual(page.request.get(no_zone+"?tag=blue", headers={"X-Zone": "west"}).status, 404)
                header_rule = json.dumps({"x-zone": {"equalTo": "west"}, "X-Absent": {"absent": True}})
                query_rule = json.dumps({"tag": {"equalTo": "blue"}})
                page.get_by_label("Recorded header patterns").fill(header_rule)
                page.get_by_label("Recorded query patterns").fill(query_rule)
                expect(page.locator(".request-log [data-request-id]")).to_have_count(1)
                page.get_by_text("Recorded request data", exact=True).click()
                pre = page.locator(".request-log pre")
                expect(pre).to_contain_text("green")
                self.assertEqual(json.loads(pre.inner_text()), {"headers":{"X-Zone":["west"],"X-Absent":[]}, "queryParameters":{"tag":["green","blue"]}})
                self.assertEqual(page.request.get(journal, params={"view": "count", "headers": header_rule, "queryParameters": query_rule}, headers=auth).json(), {"count": 1})
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Delete filtered requests").click()
                expect(page.get_by_text("Deleted 1 matching requests.")).to_be_visible()
                page.get_by_label("Recorded header patterns").fill("")
                page.get_by_label("Recorded query patterns").fill("")
                self.assertEqual(page.request.post(journal + "/remove", params={"path": "/no-zone"}, headers=auth).json(), {"deleted": 1})
                header_names = page.get_by_label("Header names (one per line)")
                set_recording(True)
                header_names.fill("Content-Type")
                save_fields()
                form_url = f"{api}/projects/{project_id}/form-log"
                self.assertEqual(page.request.post(form_url, form={"sku":"A+B C"}).status, 404)
                header_names.fill("")
                save_fields()
                self.assertEqual(page.request.post(form_url, form={"sku":"A+B C"}).status, 404)
                set_recording(False)
                form_rule = json.dumps({"sku":{"equalTo":"A+B C"}, "missing":{"absent":True}})
                form_filter = page.get_by_label("Recorded form parameters")
                form_filter.fill(form_rule)
                expect(page.locator(".request-log [data-request-id]")).to_have_count(1)
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("POST /form-log")
                self.assertEqual(page.request.get(journal, params={"view":"count","formParameters":form_rule}, headers=auth).json(), {"count":1})
                self.assertEqual(page.request.post(journal + "/remove", params={"formParameters":form_rule}, headers=auth).json(), {"deleted":1})
                form_filter.fill("")
                self.assertEqual(page.request.post(journal + "/remove", params={"path":"/form-log"}, headers=auth).json(), {"deleted":1})
                set_recording(True)
                header_names.fill("Content-Type")
                save_fields()
                self.check_binary_journal(page, f"{api}/projects/{project_id}/binary-upload", journal, auth)
                upload_url = f"{api}/projects/{project_id}/upload-log"
                self.assertEqual(page.request.post(upload_url, multipart={"receipt":"tea", "memo":"coffee"}).status, 404)
                self.assertEqual(page.request.post(upload_url, multipart={"receipt":"coffee", "memo":"tea"}).status, 404)
                header_names.fill("")
                save_fields()
                set_recording(False)
                part_rule = json.dumps([{"name":"receipt","bodyPatterns":[{"equalTo":"tea"}]}])
                part_filter = page.get_by_label("Recorded multipart patterns")
                part_filter.fill(part_rule)
                expect(page.locator(".request-log [data-request-id]")).to_have_count(1)
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("POST /upload-log")
                self.assertEqual(page.request.get(journal, params={"view":"count","multipartPatterns":part_rule}, headers=auth).json(), {"count":1})
                self.assertEqual(page.request.post(journal + "/remove", params={"multipartPatterns":part_rule}, headers=auth).json(), {"deleted":1})
                part_filter.fill("")
                self.assertEqual(page.request.post(journal + "/remove", params={"path":"/upload-log"}, headers=auth).json(), {"deleted":1})
                cookie_names = page.get_by_label("Cookie names (one per line)")
                cookie_names.fill("tier\nmissing")
                save_fields()
                cookie_url = f"{api}/projects/{project_id}/cookie-check"
                self.assertEqual(page.request.get(cookie_url, headers={"Cookie": "tier=gold; tier=silver; unrelated=omit"}).status, 404)
                cookie_names.fill("")
                save_fields()
                self.assertEqual(page.request.get(cookie_url, headers={"Cookie": "tier=silver"}).status, 404)
                cookie_rule = json.dumps({"tier":{"equalTo":"silver"}, "missing":{"absent":True}})
                page.get_by_label("Recorded cookie patterns").fill(cookie_rule)
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("GET /cookie-check")
                page.get_by_text("Recorded request data", exact=True).click()
                expect(pre).to_contain_text("silver")
                self.assertEqual(json.loads(pre.inner_text()), {"cookies":{"tier":["gold","silver"],"missing":[]}})
                self.assertEqual(page.request.get(journal, params={"view":"count","cookies":cookie_rule}, headers=auth).json(), {"count":1})
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Delete filtered requests").click()
                expect(page.get_by_text("Deleted 1 matching requests.")).to_be_visible()
                page.get_by_label("Recorded cookie patterns").fill("")
                self.assertEqual(page.request.post(journal + "/remove", params={"path":"/cookie-check"}, headers=auth).json(), {"deleted":1})
                record_url = page.get_by_label("Record request URL including query string")
                def set_url_capture(enabled):
                    with page.expect_response(lambda res: res.url.endswith("/journal-settings") and res.request.method == "PUT") as changed:
                        record_url.set_checked(enabled)
                    self.assertEqual(changed.value.json().get("recordUrl", False), enabled)
                set_url_capture(True)
                target = f"{api}/projects/{project_id}/url-check"
                for suffix in ["?a=1&a=2", "?a=2&a=1"]:
                    self.assertEqual(page.request.get(target+suffix).status, 404)
                set_url_capture(False)
                self.assertEqual(page.request.get(target+"?a=1&a=2").status, 404)
                url_filter = page.get_by_label("Recorded URL filter")
                url_filter.fill("/url-check?a=1&a=2")
                expect(page.locator(".request-log [data-request-id]")).to_have_count(1)
                page.get_by_text("Recorded request data", exact=True).click()
                expect(pre).to_contain_text("/url-check?a=1&a=2")
                self.assertEqual(page.request.get(journal, params={"view":"count","urlPath":"/url-check"}, headers=auth).json(), {"count":2})
                page.get_by_label("Recorded URL match").select_option("urlPattern")
                url_filter.fill(r"/url-check\?a=\d&a=\d")
                expect(page.locator(".request-log [data-request-id]")).to_have_count(2)
                page.get_by_label("Recorded URL match").select_option("urlPathTemplate")
                url_filter.fill("/{name}")
                path_params = page.get_by_label("Recorded path parameters")
                path_params.fill('{"name":{"equalTo":"missing-url"}}')
                expect(page.locator(".request-log [data-request-id]")).to_have_count(0)
                path_params.fill('{"name":{"equalTo":"url-check"}}')
                expect(page.locator(".request-log [data-request-id]")).to_have_count(2)
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Delete filtered requests").click()
                expect(page.get_by_text("Deleted 2 matching requests.")).to_be_visible()
                path_params.fill("")
                page.get_by_label("Recorded URL match").select_option("url")
                url_filter.fill("")
                self.assertEqual(page.request.post(journal + "/remove", params={"path":"/url-check"}, headers=auth).json(), {"deleted":1})
                origin_toggle = page.get_by_label("Record scheme, host and port")
                def set_origin(enabled):
                    with page.expect_response(lambda res: res.url.endswith("/journal-settings") and res.request.method == "PUT") as saved:
                        origin_toggle.set_checked(enabled)
                    self.assertEqual(saved.value.json().get("recordOrigin", False), enabled)
                set_origin(True)
                origin_url = f"{api}/projects/{project_id}/origin-check?private=no-log"
                self.assertEqual(page.request.get(origin_url).status, 404)
                set_origin(False)
                self.assertEqual(page.request.get(origin_url).status, 404)
                origin = urlsplit(api)
                port = origin.port or (443 if origin.scheme == "https" else 80)
                page.get_by_label("Recorded host", exact=True).fill(origin.hostname)
                page.get_by_label("Recorded scheme").select_option(origin.scheme)
                page.get_by_label("Recorded port").fill(str(port))
                expect(page.locator(".request-log [data-request-id]")).to_contain_text("GET /origin-check")
                page.get_by_text("Recorded request data", exact=True).click()
                expect(pre).to_contain_text(origin.hostname)
                self.assertEqual(json.loads(pre.inner_text()), {"scheme":origin.scheme,"host":origin.hostname,"port":port})
                self.assertEqual(page.request.get(journal, params={"view":"count","scheme":origin.scheme,"host":origin.hostname,"port":str(port)}, headers=auth).json(), {"count":1})
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Delete filtered requests").click()
                expect(page.get_by_text("Deleted 1 matching requests.")).to_be_visible()
                page.get_by_label("Recorded host", exact=True).fill("")
                page.get_by_label("Recorded scheme").select_option("")
                page.get_by_label("Recorded port").fill("")
                self.assertEqual(page.request.post(journal + "/remove", params={"path":"/origin-check"}, headers=auth).json(), {"deleted":1})
                other_log = page.request.get(f"{api}/api/v1/projects/{other_id}/stub-requests", headers=auth)
                self.assertEqual([entry["path"] for entry in other_log.json()], ["/other"])

                with page.expect_download() as event:
                    page.get_by_role("button", name="Export WireMock").click()
                with open(event.value.path(), encoding="utf-8") as file:
                    exported = json.load(file)
                mapping, = exported["mappings"]
                self.assertEqual(mapping["request"]["urlPath"], "/hello")
                self.assertEqual(mapping["priority"], 7)
                self.assertEqual(mapping["response"]["jsonBody"], {"hello": "world"})
                mapping["name"] = "Imported hello"
                mapping["request"]["urlPath"] = "/imported"
                upload = page.get_by_label("WireMock JSON or ZIP file")
                upload.set_input_files({
                    "name": "wiremock.json", "mimeType": "application/json",
                    "buffer": json.dumps(exported).encode(),
                })
                expect(page.get_by_text("Imported hello", exact=True)).to_be_visible()
                imported = browser.new_page()
                response = imported.goto(f"{api}/projects/{project_id}/imported")
                self.assertEqual(response.status, 200)
                self.assertEqual(response.json(), {"hello": "world"})

                override = {"name": "Priority override", "priority": 1, "request": dict(mapping["request"]),
                            "response": {"status": 202, "body": "queued"}}
                with page.expect_response(lambda response: response.url.endswith("/wiremock") and response.request.method == "POST") as applied:
                    upload.set_input_files({
                        "name": "priority.json", "mimeType": "application/json",
                        "buffer": json.dumps(override).encode(),
                    })
                self.assertTrue(applied.value.ok, applied.value.text())
                expect(page.get_by_text("Priority override", exact=True)).to_be_visible()
                response = imported.goto(f"{api}/projects/{project_id}/imported")
                self.assertEqual(response.status, 202)
                self.assertEqual(response.text(), "queued")

                template = {
                    "name": "Greeting template",
                    "request": {"method": "GET", "urlPathTemplate": "/greet/{name}",
                                "pathParameters": {"name":{"matches":"[A-Z][a-z]+"}}},
                    "response": {"body": "Hello {{request.path.name}}!",
                                 "headers": {"X-Greeting": "{{request.path.name}}"},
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

                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/greet/123").status, 404)
                page.get_by_text("Greeting template", exact=True).click()
                expect(page.get_by_label("URL match")).to_have_value("pathTemplate")
                path_editor = page.get_by_label(re.compile(r"^Request conditions"))
                expect(path_editor).to_have_value(re.compile("pathParameters"))
                page.locator("details.request-conditions > summary").click()
                path_editor.fill(json.dumps({"pathParameters":{"name":{"equalTo":"Zoe"}}}))
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as saved_template:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertTrue(saved_template.value.ok)
                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/greet/Ada").status, 404)
                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/greet/Zoe").text(), "Hello Zoe!")
                self.check_dynamic_state(page, api, project_id, auth)
                page.goto(f"{ui}/project/{project_id}/rest/stubs")

                page.get_by_role("link", name="Add stub").click()
                page.get_by_label("Stub name").fill("Project fallback")
                page.get_by_label("Request path", exact=True).fill("*")
                page.get_by_label("HTTP method").select_option("ANY")
                page.get_by_label("Priority (1 is highest)").fill("10")
                page.get_by_label("Response body", exact=True).fill('{"fallback":true}')
                page.locator('form.stub-form button[type="submit"]').click()
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                expect(page.get_by_role("button", name="Save", exact=True)).to_be_visible()
                self.assertEqual(page.request.post(f"{api}/projects/{project_id}/new/deep?x=1").json(), {"fallback": True})
                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/hello").json(), {"hello": "world"})
                self.assertEqual(page.request.get(f"{api}/projects/{other_id}/new/deep").status, 404)

                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                page.get_by_role("link", name="Add stub").click()
                page.get_by_label("Stub name").fill("Preview hello")
                page.get_by_label("Request path", exact=True).fill("/hello")
                page.get_by_label("Priority (1 is highest)").fill("7")
                conditions = {"headers": {"X-Mode": {"equalTo": "preview"}}, "cookies": {"tier": {"equalTo": "gold"}}}
                page.locator("details.request-conditions > summary").click()
                editor = page.get_by_label(re.compile(r"^Request conditions"))
                editor.fill(json.dumps(conditions))
                page.get_by_label("Response body", exact=True).fill('{"preview":true}')
                page.locator('form.stub-form button[type="submit"]').click()
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                save = page.get_by_role("button", name="Save", exact=True)
                expect(save).to_be_visible()
                expect(editor).to_have_value(re.compile(r'"gold"'))
                target = f"{api}/projects/{project_id}/hello"
                for mode, tier, expected in [
                    ("preview", "gold", {"preview": True}),
                    ("preview", "silver", {"hello": "world"}),
                    ("standard", "gold", {"hello": "world"}),
                ]:
                    result = page.request.get(target, headers={"X-Mode": mode, "Cookie": f"tier={tier}"})
                    self.assertEqual(result.json(), expected)
                page.locator("details.request-conditions > summary").click()
                conditions["cookies"]["tier"] = {"equalTo": "silver"}
                editor.fill(json.dumps(conditions))
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as changed:
                    save.click()
                self.assertEqual(changed.value.json()["request_conditions"], conditions)
                self.assertEqual(page.request.get(target, headers={"X-Mode": "preview", "Cookie": "tier=silver"}).json(), {"preview": True})

                page.get_by_role("button", name="Tools", exact=True).click()
                echo = {"name": "Conditional echo", "request": {"method": "POST", "urlPath": "/echo",
                        "bodyPatterns": [{"contains": "marker"}, {"matches": "start.*end"}]},
                        "response": {"status": 201, "body": "{{{request.body}}}", "transformers": ["response-template"]}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as written:
                    upload.set_input_files({"name": "echo.json", "mimeType": "application/json", "buffer": json.dumps(echo).encode()})
                self.assertTrue(written.value.ok, written.value.text())
                target = f"{api}/projects/{project_id}/echo"
                echoed = page.request.post(target, data="start marker\nend")
                self.assertEqual(echoed.status, 201)
                self.assertEqual(echoed.text(), "start marker\nend")
                self.assertEqual(page.request.post(target, data="start end").json(), {"fallback": True})

                combined = {"name": "Order rules", "request": {"method": "POST", "urlPath": "/order-rules",
                    "queryParameters": {"region": {"or": [{"absent": True}, {"and": [
                        {"matches": "eu-[a-z]+"}, {"not": {"equalTo": "eu-test"}}]}]}},
                    "headers": {"X-Mode": {"and": [{"contains": "order"}, {"not": {"contains": "draft"}}]}},
                    "bodyPatterns": [{"or": [{"matchesJsonPath": "$.sku"}, {"equalToXml": "<order/>"}]}]},
                    "response": {"status": 202, "body": "accepted"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as written:
                    upload.set_input_files({"name": "rules.json", "mimeType": "application/json", "buffer": json.dumps(combined).encode()})
                self.assertTrue(written.value.ok, written.value.text())
                rules_url = f"{api}/projects/{project_id}/order-rules"
                for query, mode, body, code in [
                    ("", "order-live", '{"sku":"42"}', 202),
                    ("?region=us&region=eu-west", "order-live", "<order/>", 202),
                    ("?region=eu-test", "order-live", "<order/>", 200),
                    ("", "order-draft", "<order/>", 200),
                    ("", "order-live", "<other/>", 200),
                ]:
                    response = page.request.post(rules_url + query, data=body, headers={"X-Mode": mode})
                    self.assertEqual(response.status, code)
                    if code == 202:
                        self.assertEqual(response.text(), "accepted")
                    else:
                        self.assertEqual(response.json(), {"fallback": True})
                mappings_url = f"{api}/api/v1/projects/{project_id}/wiremock"
                exported_rules, = [m for m in page.request.get(mappings_url, headers=auth).json()["mappings"] if m["name"] == combined["name"]]
                self.assertEqual(exported_rules["request"], combined["request"])
                date_rule = {"name": "Calendar cutoff", "request": {"method": "GET", "urlPath": "/cutoff",
                    "queryParameters": {"at": {"before": "2027-01-01T00:00:00Z"}}},
                    "response": {"status": 203, "body": "before cutoff"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as dates:
                    upload.set_input_files({"name": "dates.json", "mimeType": "application/json", "buffer": json.dumps(date_rule).encode()})
                self.assertTrue(dates.value.ok, dates.value.text())
                cutoff = f"{api}/projects/{project_id}/cutoff"
                self.assertEqual(page.request.get(cutoff, params={"at": "2027-01-01T00:30:00+01:00"}).status, 203)
                self.assertEqual(page.request.get(cutoff, params={"at": "2027-01-01T01:00:00+01:00"}).status, 200)
                month_rule = {"name": "Billing month", "request": {"method": "GET", "urlPath": "/billing-month",
                    "queryParameters": {"at": {"equalToDateTime": "2024-02-01", "truncateActual": "first day of month"}}},
                    "response": {"status": 203, "body": "February"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as months:
                    upload.set_input_files({"name": "months.json", "mimeType": "application/json", "buffer": json.dumps(month_rule).encode()})
                self.assertTrue(months.value.ok, months.value.text())
                billing = f"{api}/projects/{project_id}/billing-month"
                self.assertEqual(page.request.get(billing, params={"at": "2024-02-29T23:55:00"}).status, 203)
                self.assertEqual(page.request.get(billing, params={"at": "2024-03-01"}).status, 200)
                quantity = {"name": "Quantity range", "request": {"method": "GET", "urlPath": "/quantity",
                    "queryParameters": {"n": {"and": [{"greaterThanNumber": "9007199254740992"},
                                                       {"lessThanEqualNumber": "9007199254740994"}]}}},
                    "response": {"status": 203, "body": "in range"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as numbers:
                    upload.set_input_files({"name": "quantity.json", "mimeType": "application/json", "buffer": json.dumps(quantity).encode()})
                self.assertTrue(numbers.value.ok, numbers.value.text())
                quantities = f"{api}/projects/{project_id}/quantity"
                for value, status in [("9007199254740992", 200), ("9007199254740993", 203), ("9007199254740994.0001", 200)]:
                    self.assertEqual(page.request.get(quantities, params={"n": value}).status, status)

                form_mapping = {"name": "Form order", "request": {"method": "POST", "urlPath": "/submit-form",
                    "formParameters": {"sku": {"equalTo": "A+B C"}, "draft": {"absent": True}}},
                    "response": {"status": 202, "body": "{{{request.body}}}", "transformers": ["response-template"]}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as written:
                    upload.set_input_files({"name": "form.json", "mimeType": "application/json", "buffer": json.dumps(form_mapping).encode()})
                self.assertTrue(written.value.ok, written.value.text())
                form_url = f"{api}/projects/{project_id}/submit-form?sku=A%2BB+C"
                form_headers = {"Content-Type": "application/x-www-form-urlencoded"}
                encoded = "sku=other&sku=A%2BB+C"
                submitted = page.request.post(form_url, headers=form_headers, data=encoded)
                self.assertEqual((submitted.status, submitted.text()), (202, encoded))
                self.assertEqual(page.request.post(form_url, headers=form_headers, data="draft=").json(), {"fallback": True})
                saved_form, = [m for m in page.request.get(mappings_url, headers=auth).json()["mappings"] if m["name"] == form_mapping["name"]]
                self.assertEqual(saved_form["request"], form_mapping["request"])

                part_mapping = {"name": "Multipart upload", "request": {"method": "POST", "urlPath": "/upload-file",
                    "multipartPatterns": [
                        {"matchingType": "ALL", "headers": {"Content-Disposition": {"contains": "form-data"}}},
                        {"name": "info", "bodyPatterns": [{"equalToJson": '{"sku":"A"}'}]},
                        {"matchingType": "ANY", "name": "file", "headers": {"Content-Type": {"equalTo": "application/octet-stream"}},
                         "bodyPatterns": [{"binaryEqualTo": "AP8="}]}]},
                    "response": {"status": 201, "body": "file received"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as written:
                    upload.set_input_files({"name": "multipart.json", "mimeType": "application/json", "buffer": json.dumps(part_mapping).encode()})
                self.assertTrue(written.value.ok, written.value.text())
                upload_url = f"{api}/projects/{project_id}/upload-file"
                file_data = {"name": "sample.bin", "mimeType": "application/octet-stream", "buffer": bytes([0, 255])}
                posted = page.request.post(upload_url, multipart={"info": '{"sku":"A"}', "file": file_data})
                self.assertEqual((posted.status, posted.text()), (201, "file received"))
                swapped = page.request.post(upload_url, multipart={"file": '{"sku":"A"}', "info": file_data})
                self.assertEqual(swapped.json(), {"fallback": True})
                saved_parts, = [m for m in page.request.get(mappings_url, headers=auth).json()["mappings"] if m["name"] == part_mapping["name"]]
                self.assertEqual(saved_parts["request"], part_mapping["request"])

                semantic = {"name": "Match order", "request": {"method": "POST", "urlPath": "/order",
                            "bodyPatterns": [{"equalToJson": '{"id":9007199254740993,"items":[1,2],"sku":"${json-unit.regex}SKU-[0-9]+"}',
                                              "ignoreExtraElements": True, "ignoreArrayOrder": True}]},
                            "response": {"status": 201, "body": "{{jsonPath request.body '$.sku'}}",
                                         "headers": {"X-Order": "{{jsonPath request.body '$.id'}}"},
                                         "transformers": ["response-template"]}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as written:
                    upload.set_input_files({"name": "order.json", "mimeType": "application/json", "buffer": json.dumps(semantic).encode()})
                self.assertTrue(written.value.ok, written.value.text())
                target = f"{api}/projects/{project_id}/order"
                accepted = page.request.post(target, data='{"items":[1.0,2],"id":9007199254740993,"sku":"SKU-42"}')
                self.assertEqual(accepted.status, 201)
                self.assertEqual(accepted.text(), "SKU-42")
                self.assertEqual(accepted.headers["x-order"], "9007199254740993")
                self.assertEqual(page.request.post(target, data='{"items":[1,2,3],"id":9007199254740993,"sku":"SKU-8","rev":2}').status, 201)
                self.assertEqual(page.request.post(target, data='{"items":[2,3,1],"id":9007199254740993,"sku":"SKU-8"}').status, 201)
                self.assertEqual(page.request.post(target, data='{"items":[2,3,2],"id":9007199254740993,"sku":"SKU-8"}').json(), {"fallback": True})
                self.assertEqual(page.request.post(target, data='{"items":[1,2],"id":9007199254740992,"sku":"SKU-42"}').json(), {"fallback": True})
                self.assertEqual(page.request.post(target, data='{"items":[1,2],"id":9007199254740993,"sku":"SKU-X"}').json(), {"fallback": True})

                query = {"name": "Orders awaiting shipment", "request": {"method": "POST", "urlPath": "/shipping",
                         "bodyPatterns": [{"matchesJsonPath": "$.orders[?(@.status == 'paid')].address.zip"},
                                          {"matchesJsonPath": {"expression": "$.orders[?(@.status == 'paid')].address.zip",
                                                               "matches": "[0-9]{6}"}}]},
                         "response": {"status": 202, "body": "ready"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as written:
                    upload.set_input_files({"name": "shipping.json", "mimeType": "application/json", "buffer": json.dumps(query).encode()})
                self.assertTrue(written.value.ok, written.value.text())
                target = f"{api}/projects/{project_id}/shipping"
                order = {"status": "paid", "address": {"zip": "101000"}}
                self.assertEqual(page.request.post(target, data={"orders": [order]}).status, 202)
                order["address"]["zip"] = "XX"
                self.assertEqual(page.request.post(target, data={"orders": [order]}).json(), {"fallback": True})
                order["address"]["zip"] = "101000"
                order["status"] = "draft"
                self.assertEqual(page.request.post(target, data={"orders": [order]}).json(), {"fallback": True})

                mappings = [
                    {"scenarioName": "Cart", "requiredScenarioState": state,
                     "request": {"method": "GET", "urlPath": "/cart"}, "response": {"body": body}}
                    for state, body in [("Started", "empty"), ("Full", "filled")]
                ]
                mappings.append({"scenarioName": "Cart", "requiredScenarioState": "Started", "newScenarioState": "Full",
                                 "request": {"method": "POST", "urlPath": "/cart/add", "bodyPatterns": [{"equalTo": "item"}]},
                                 "response": {"status": 201, "body": "added"}})
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as written:
                    upload.set_input_files({"name": "cart.json", "mimeType": "application/json",
                                            "buffer": json.dumps({"mappings": mappings}).encode()})
                self.assertTrue(written.value.ok, written.value.text())
                other_import = page.request.post(f"{api}/api/v1/projects/{other_id}/wiremock", data={"mappings": mappings}, headers=auth)
                self.assertTrue(other_import.ok, other_import.text())
                cart = f"{api}/projects/{project_id}/cart"
                self.assertEqual(page.request.get(cart).text(), "empty")
                self.assertEqual(page.request.post(cart + "/add", data="invalid").json(), {"fallback": True})
                self.assertEqual(page.request.get(cart).text(), "empty")
                def add_item(_):
                    with urlopen(Request(cart + "/add", data=b"item"), timeout=10) as result:
                        return result.status
                with ThreadPoolExecutor(max_workers=8) as clients:
                    self.assertEqual(sorted(clients.map(add_item, range(8))), [200] * 7 + [201])
                self.assertEqual(page.request.get(cart).text(), "filled")
                self.assertEqual(page.request.get(f"{api}/projects/{other_id}/cart").text(), "empty")
                scenarios = f"{api}/api/v1/projects/{project_id}/scenarios"
                self.assertEqual(page.request.get(scenarios).status, 401)
                snapshot = page.request.get(scenarios, headers=auth).json()
                self.assertEqual(snapshot, [{"name": "Cart", "state": "Full", "possibleStates": ["Full", "Started"]}])
                for change, status in [({"name": "Cart", "state": "unknown"}, 400),
                                       ({"name": "Missing", "state": "Started"}, 404),
                                       ({"name": "Cart"}, 400)]:
                    self.assertEqual(page.request.put(scenarios, headers=auth, data=change).status, status)
                self.assertEqual(page.request.post(scenarios + "/reset?name=Cart", headers=auth).status, 400)
                self.assertEqual(page.request.post(scenarios + "/reset", headers=auth, data={"name": "Cart"}).status, 400)
                self.assertEqual(page.request.get(cart).text(), "filled")
                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                page.get_by_role("button", name="Show scenarios").click()
                state = page.get_by_label("State of Cart")
                expect(state).to_have_value("Full")
                with page.expect_response(lambda r: r.request.method == "PUT" and r.url.endswith("/scenarios")) as updated:
                    state.select_option("Started")
                self.assertEqual(updated.value.status, 204)
                self.assertEqual(page.request.get(cart).text(), "empty")
                self.assertEqual(page.request.post(cart + "/add", data="item").status, 201)
                page.get_by_role("button", name="Refresh states").click()
                expect(state).to_have_value("Full")
                other_cart = f"{api}/projects/{other_id}/cart"
                self.assertEqual(page.request.post(other_cart + "/add", data="item").status, 201)
                page.once("dialog", lambda dialog: dialog.accept())
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/scenarios/reset")) as reset:
                    page.get_by_role("button", name="Reset all scenarios").click()
                self.assertEqual(reset.value.status, 204)
                expect(state).to_have_value("Started")
                self.assertEqual(page.request.get(other_cart).text(), "filled")
                page.get_by_role("link", name="Add stub").click()
                page.get_by_label("Stub name").fill("Exact search")
                page.get_by_label("URL match").select_option("equalTo")
                page.get_by_label("Request path", exact=True).fill("/search?tag=a&tag=b")
                page.get_by_label("Response body", exact=True).fill('{"exact":true}')
                page.locator('form.stub-form button[type="submit"]').click()
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                save = page.get_by_role("button", name="Save", exact=True)
                expect(save).to_be_visible()
                expect(page.get_by_label("URL match")).to_have_value("equalTo")
                path_field = page.get_by_label("Request path", exact=True)
                expect(path_field).to_have_value("/search?tag=a&tag=b")
                search = f"{api}/projects/{project_id}/search"
                self.assertEqual(page.request.get(search + "?tag=a&tag=b").json(), {"exact": True})
                self.assertEqual(page.request.get(search + "?tag=b&tag=a").json(), {"fallback": True})
                path_field.fill("/search?q=updated")
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as edited:
                    save.click()
                self.assertTrue(edited.value.ok)
                self.assertEqual(page.request.get(search + "?q=updated").json(), {"exact": True})
                exported = page.request.get(f"{api}/api/v1/projects/{project_id}/wiremock", headers=auth).json()["mappings"]
                exact = next(mapping for mapping in exported if mapping.get("name") == "Exact search")
                self.assertEqual(exact["request"], {"method": "GET", "url": "/search?q=updated"})
                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                rule = {"name": "Numeric report", "request": {"method": "GET", "urlPathPattern": "/reports/[0-9]+"},
                        "response": {"body": "report"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as loaded:
                    upload.set_input_files({"name": "report.json", "mimeType": "application/json", "buffer": json.dumps(rule).encode()})
                self.assertTrue(loaded.value.ok)
                report = f"{api}/projects/{project_id}/reports/42"
                self.assertEqual(page.request.get(report + "?view=long").text(), "report")
                page.get_by_role("link", name=re.compile("Numeric report")).click()
                expect(page.get_by_label("URL match")).to_have_value("pathMatches")
                page.get_by_label("URL match").select_option("matches")
                page.get_by_label("Request path", exact=True).fill(r"/reports/[0-9]+\?view=short")
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as edited:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertTrue(edited.value.ok)
                self.assertEqual(page.request.get(report + "?view=short").text(), "report")
                self.assertEqual(page.request.get(report + "?view=long").json(), {"fallback": True})
                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                invoice = {"name": "Approved XML invoice", "request": {"method": "POST", "urlPath": "/invoices",
                           "bodyPatterns": [{"equalToXml": "<invoice xmlns='urn:billing' xmlns:xsi='http://www.w3.org/2001/XMLSchema-instance' xsi:schemaLocation='urn:billing expected.xsd' rev='${xmlunit.isNumber}'><id>42</id><id>57</id><paid/></invoice>",
                                             "enablePlaceholders": True, "ignoreOrderOfSameNode": True,
                                             "exemptedComparisons": ["SCHEMA_LOCATION"]}]},
                           "response": {"status": 201, "body": "accepted"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as imported:
                    upload.set_input_files({"name": "invoice.json", "mimeType": "application/json", "buffer": json.dumps(invoice).encode()})
                self.assertTrue(imported.value.ok, imported.value.text())
                target = f"{api}/projects/{project_id}/invoices"
                payload = '<b:invoice xmlns:b="urn:billing" xmlns:s="http://www.w3.org/2001/XMLSchema-instance" s:schemaLocation="urn:billing actual.xsd" rev="7">\n<b:paid/><b:id>57</b:id><b:id>42</b:id></b:invoice>'
                self.assertEqual(page.request.post(target, data=payload, headers={"Content-Type": "application/xml"}).status, 201)
                self.assertEqual(page.request.post(target, data=payload.replace(">42<", ">24<")).json(), {"fallback": True})
                self.assertEqual(page.request.post(target, data=payload.replace('rev="7"', 'rev="new"')).json(), {"fallback": True})
                dispatch = {"name": "Dispatch XML parcel", "request": {"method": "POST", "urlPath": "/dispatch",
                            "bodyPatterns": [{"matchesXPath": {"expression": "//p:line[@ready='yes']/@code", "matches": "X[0-9]+"},
                                              "xPathNamespaces": {"p": "urn:parcels"}}]},
                            "response": {"status": 202, "body": "queued"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as imported:
                    upload.set_input_files({"name": "parcel.json", "mimeType": "application/json", "buffer": json.dumps(dispatch).encode()})
                self.assertTrue(imported.value.ok, imported.value.text())
                target = f"{api}/projects/{project_id}/dispatch"
                parcel = '<parcel xmlns="urn:parcels"><line ready="yes" code="X42"/></parcel>'
                self.assertEqual(page.request.post(target, data=parcel).status, 202)
                self.assertEqual(page.request.post(target, data=parcel.replace("X42", "42")).json(), {"fallback": True})
                self.assertEqual(page.request.post(target, data=parcel.replace("yes", "no")).json(), {"fallback": True})
                soap_ns = "http://schemas.xmlsoap.org/soap/envelope/"
                soap = {"name": "SOAP order", "request": {"method": "POST", "urlPath": "/orders-soap",
                        "headers": {"SOAPAction": {"equalTo": '"lookup"'}},
                        "bodyPatterns": [{"matchesXPath": "/s:Envelope/s:Body/m:order",
                                          "xPathNamespaces": {"s": soap_ns, "m": "urn:orders"}}]},
                        "response": {"transformers": ["response-template"], "headers": {"Content-Type": "text/xml",
                                     "X-Order": "{{xPath request.body '//@ref'}}",
                                     "X-Lines": "{{#if (soapXPath request.body '/order/line[2]')}}many{{else if (soapXPath request.body '/order/line')}}one{{else}}none{{/if}}"},
                                     "body": ("<reply>{{soapXPath request.body '/order/id/text()'}}"
                                              "{{#each (soapXPath request.body '/order/line') as |line|}}"
                                              "<item ref='{{line.attributes.ref}}'>{{line.text}}</item>{{/each}}</reply>")}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as imported:
                    upload.set_input_files({"name": "soap.json", "mimeType": "application/json", "buffer": json.dumps(soap).encode()})
                self.assertTrue(imported.value.ok, imported.value.text())
                target = f"{api}/projects/{project_id}/orders-soap"
                envelope = (f'<e:Envelope xmlns:e="{soap_ns}" xmlns:o="urn:orders"><e:Header><o:id>other</o:id></e:Header>'
                            '<e:Body><o:order ref="42"><o:id>A&amp;B</o:id><o:line ref="A">Tea</o:line>'
                            '<o:line ref="B">Coffee</o:line></o:order></e:Body></e:Envelope>')
                reply = page.request.post(target, data=envelope, headers={"Content-Type": "text/xml", "SOAPAction": '"lookup"'})
                self.assertEqual((reply.status, reply.headers.get("x-order"), reply.text()), (200, "42",
                                 "<reply>A&amp;B<item ref='A'>Tea</item><item ref='B'>Coffee</item></reply>"))
                self.assertEqual(reply.headers["x-lines"], "many")
                for lines, expected in [('<o:line ref="A">Tea</o:line>', "one"), ("", "none")]:
                    changed = re.sub(r"<o:line.*</o:line>", lines, envelope)
                    response = page.request.post(target, data=changed, headers={"Content-Type": "text/xml", "SOAPAction": '"lookup"'})
                    self.assertEqual((response.status, response.headers.get("x-lines")), (200, expected))
                self.assertEqual(page.request.post(target, data=envelope, headers={"SOAPAction": '"cancel"'}).json(), {"fallback": True})
                packing = {"name": "Packing list", "request": {"method": "POST", "urlPath": "/packing"},
                           "response": {"transformers": ["response-template"],
                                        "headers": {"X-Packing-Id": "{{randomValue type='UUID'}}",
                                                    "X-Batch": "{{randomInt lower=10 upper=11}}/{{lt (randomDecimal lower=0 upper=1) 1}}",
                                                    "X-Currency": "{{random 'Currency.code'}}",
                                                    "X-Chosen": "{{#each (pickRandom (jsonPath request.body '$.lines') count=1) as |item|}}{{item.id}}{{else}}empty{{/each}}",
                                                    "X-Bins": "{{#each (jsonPath request.body '$.bins') as |v k|}}{{k}}{{#unless @last}},{{/unless}}{{/each}}",
                                                    "X-Priority": "{{#and (gte (jsonPath request.body '$.priority') 10) (not request.query.preview)}}high{{else eq (jsonPath request.body '$.priority') 5}}medium{{else}}low{{/and}}"},
                                        "body": "{{#each (jsonPath request.body '$.lines') as |line|}}{{line.id}}={{line.qty}};{{else}}empty{{/each}}"}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as imported:
                    upload.set_input_files({"name": "packing.json", "mimeType": "application/json", "buffer": json.dumps(packing).encode()})
                self.assertTrue(imported.value.ok, imported.value.text())
                packing_url = f"{api}/projects/{project_id}/packing"
                response = page.request.post(packing_url, data={"lines": [{"id": "tea", "qty": 3}, {"id": "milk", "qty": 2}],
                                                                "bins": {"west": 1, "east": 2}, "priority": 11})
                self.assertEqual((response.status, response.text(), response.headers.get("x-bins"),
                                  response.headers.get("x-priority")), (200, "tea=3;milk=2;", "west,east", "high"))
                packing_id = uuid.UUID(response.headers["x-packing-id"])
                self.assertEqual(response.headers["x-batch"], "10/true")
                self.assertRegex(response.headers["x-currency"], r"^[A-Z]{3}$")
                self.assertIn(response.headers["x-chosen"], {"tea", "milk"})
                self.assertEqual(packing_id.version, 4)
                for priority, expected in [(5, "medium"), (0, "low")]:
                    response = page.request.post(packing_url, data={"lines": [], "priority": priority})
                    self.assertEqual((response.text(), response.headers.get("x-priority")), ("empty", expected))
                    self.assertNotEqual(uuid.UUID(response.headers["x-packing-id"]), packing_id)
                    self.assertEqual(response.headers["x-chosen"], "empty")
                preview = page.request.post(packing_url + "?preview=1", data={"lines": [], "priority": 11})
                self.assertEqual((preview.status, preview.headers.get("x-priority")), (200, "low"))
                page.get_by_role("button", name="Show CSV sources").click()
                page.get_by_label("Source name", exact=True).fill("catalog")
                csv_file = {"name": "catalog.csv", "mimeType": "text/csv", "buffer": b"SKU,Title\n001,Tea\n002,Coffee\n"}
                page.get_by_label("CSV file", exact=True).set_input_files(csv_file)
                page.get_by_role("button", name="Add CSV source").click()
                expect(page.get_by_text("catalog · 2 rows · sku, title")).to_be_visible()
                csv_url = f"{api}/api/v1/projects/{project_id}/csv-sources/catalog"
                self.assertEqual(page.request.get(csv_url.replace(f"/{project_id}/", f"/{other_id}/"), headers=auth).status, 404)
                self.assertEqual(page.request.post(csv_url, data="a\nb", headers=auth).status, 409)
                self.assertEqual(page.request.put(csv_url, data="sku,SKU", headers=auth).status, 400)
                with page.expect_download() as downloaded:
                    page.get_by_role("button", name="Download catalog").click()
                self.assertEqual(downloaded.value.suggested_filename, "catalog.csv")
                with open(downloaded.value.path(), "rb") as saved_csv:
                    self.assertEqual(saved_csv.read(), csv_file["buffer"])
                csv_file["buffer"] = b"sku,title\n001,Black tea\n"
                page.get_by_label("Replace catalog").set_input_files(csv_file)
                expect(page.get_by_text("catalog · 1 row · sku, title")).to_be_visible()
                self.assertEqual(page.request.get(csv_url, headers=auth).body(), csv_file["buffer"])
                page.get_by_role("link", name="Add stub").click()
                page.get_by_label("Stub name").fill("CSV product lookup")
                page.get_by_label("Request path", exact=True).fill("/product")
                page.get_by_label("Response type", exact=True).select_option("template")
                page.get_by_label("Response body", exact=True).fill("{{{data.items}}}")
                page.get_by_label("Response headers", exact=True).fill('{"X-SKU":"{{data.items.0.sku}}"}')
                page.get_by_label("Attached data source").select_option("catalog")
                page.get_by_label("Data row filter").fill("sku = '{{request.query.sku}}'")
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/stub")) as bound:
                    page.locator('form.stub-form button[type="submit"]').click()
                self.assertTrue(bound.value.ok, bound.value.text())
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                product = f"{api}/projects/{project_id}/product"
                selected = page.request.get(product + "?sku=001")
                self.assertEqual(selected.json(), [{"sku": "001", "title": "Black tea"}])
                self.assertEqual(selected.headers["x-sku"], "001")
                self.assertEqual(page.request.get(product + "?sku=999").json(), {"fallback": True})
                page.get_by_label("Data row filter").fill("(sku = '{{request.query.sku}}' OR title = '{{request.headers.X-Product}}') AND NOT title = 'Retired'")
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as changed_filter:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertTrue(changed_filter.value.ok)
                self.assertEqual(page.request.get(product, headers={"X-Product": "Black tea"}).json(), selected.json())
                self.assertEqual(page.request.get(product, headers={"X-Product": "Missing"}).json(), {"fallback": True})
                page.get_by_label("Match when no rows are found").check()
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as edited:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertTrue(edited.value.ok)
                self.assertEqual(page.request.get(product + "?sku=999").json(), [])
                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                page.get_by_role("button", name="Show CSV sources").click()
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Delete catalog").click()
                expect(page.get_by_text("No CSV sources in this project.")).to_be_visible()
                expect(page.get_by_role("link", name=re.compile("CSV product lookup"))).to_contain_text("CSV source catalog is unavailable.")
                self.check_typed_csv(page, api, project_id, auth, other_id)
                for driver in ("postgresql", "mysql", "sqlserver", "oracle"):
                    self.check_external_database(page, api, project_id, auth, driver, other_id)
                self.assertEqual(page.request.get(csv_url, headers=auth).status, 404)
                self.assertEqual(page.request.get(product + "?sku=001").json(), [])
                delay = {"name": "Variable latency", "request": {"method": "GET", "urlPath": "/latency"},
                         "response": {"body": "ready", "delayDistribution": {"type": "uniform", "lower": 8, "upper": 15}}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/wiremock")) as loaded:
                    upload.set_input_files({"name": "latency.json", "mimeType": "application/json", "buffer": json.dumps(delay).encode()})
                self.assertTrue(loaded.value.ok, loaded.value.text())
                page.get_by_role("link", name=re.compile("Variable latency")).click()
                expect(page.get_by_label("Response delay mode")).to_have_value("uniform")
                expect(page.get_by_label("Minimum delay (ms)")).to_have_value("8")
                page.get_by_label("Response delay mode").select_option("lognormal")
                page.get_by_label("Median delay (ms)").fill("5")
                page.get_by_label("Sigma", exact=True).fill("0.2")
                page.get_by_label("Maximum delay (ms, optional)").fill("12")
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as updated:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertTrue(updated.value.ok)
                self.assertEqual(updated.value.json()["delay_distribution"], {"type": "lognormal", "median": 5, "sigma": 0.2, "maxValue": 12})
                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/latency").text(), "ready")
                page.reload()
                expect(page.get_by_label("Response delay mode")).to_have_value("lognormal")
                page.get_by_label("Deliver body in chunks").check()
                page.get_by_label("Number of chunks").fill("3")
                page.get_by_label("Delivery duration (ms)").fill("30")
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as paced:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertTrue(paced.value.ok)
                self.assertEqual(paced.value.json()["chunked_delay"], {"numberOfChunks": 3, "totalDuration": 30})
                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/latency").text(), "ready")
                page.reload()
                expect(page.get_by_label("Number of chunks")).to_have_value("3")
                page.get_by_label("Network fault").select_option("EMPTY_RESPONSE")
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as failed:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertEqual(failed.value.json()["fault"], "EMPTY_RESPONSE")
                page.reload()
                expect(page.get_by_label("Network fault")).to_have_value("EMPTY_RESPONSE")
                with self.assertRaises(RemoteDisconnected):
                    urlopen(f"{api}/projects/{project_id}/latency", timeout=5)
                page.get_by_label("Network fault").select_option("")
                with page.expect_response(lambda r: r.request.method == "PUT" and "/stub/" in r.url) as restored:
                    page.get_by_role("button", name="Save", exact=True).click()
                self.assertTrue(restored.value.ok)
                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/latency").text(), "ready")
                body_echo = {"name": "Template status", "method": "POST", "path": "/template-status", "type": "template",
                             "response_body": "{{request.body}}", "response_status": 201}
                created = page.request.post(f"{api}/api/v1/projects/{project_id}/stub", headers=auth, data=body_echo)
                self.assertTrue(created.ok, created.text())
                target = f"{api}/projects/{project_id}/template-status"
                self.assertEqual(page.request.post(target, data="ok").status, 201)
                self.assertEqual(page.request.post(target, data="x" * (2**20 + 1)).status, 413)
                recorded = page.request.get(journal, params={"path": "/template-status", "matched": "true"}, headers=auth)
                self.assertEqual([item["status"] for item in recorded.json()], [413, 201])
                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                page.get_by_role("button", name="Project chaos").click()
                page.get_by_label("Enable chaos").check()
                page.get_by_label("Affected requests (%)").fill("100")
                for label in ["Close socket", "Reset socket", "Invalid HTTP headers", "Long delay"]:
                    page.get_by_role("checkbox", name=label, exact=True).uncheck()
                page.get_by_label("HTTP error codes").fill("503")
                page.get_by_role("button", name="Save chaos settings").click()
                expect(page.get_by_text("Chaos settings saved.")).to_be_visible()
                self.assertEqual(page.request.post(target, data="ok").status, 503)
                chaos_url = f"{api}/api/v1/projects/{project_id}/chaos"
                self.assertEqual(page.request.get(chaos_url, headers=auth).json()["modes"], ["http_error"])
                page.reload()
                page.get_by_role("button", name="Project chaos").click()
                expect(page.get_by_label("Enable chaos")).to_be_checked()
                expect(page.get_by_label("HTTP error codes")).to_have_value("503")
                page.get_by_label("Enable chaos").uncheck()
                page.get_by_role("button", name="Save chaos settings").click()
                expect(page.get_by_text("Chaos settings saved.")).to_be_visible()
                self.assertEqual(page.request.post(target, data="ok").status, 201)
                self.check_rate_limits(page, ui, api, project_id, other_id, auth)
                self.check_project_delay(page, api, project_id, other_id)
                page.get_by_role("button", name="OpenAPI validation", exact=True).click()
                expect(page.get_by_text("Request validation is off.")).to_be_visible()
                contract = {"openapi": "3.0.3", "info": {"title": "Echo", "version": "1"}, "paths": {
                    "/template-status": {"post": {
                        "requestBody": {"required": True, "content": {"application/json": {"schema": {
                            "type": "object", "required": ["count"], "properties": {"count": {"type": "integer"}}}}}},
                        "responses": {"201": {"description": "Created"}}}}}}
                source = json.dumps(contract).encode()
                page.get_by_label("OpenAPI 3.0 or 3.1 contract").set_input_files({"name": "echo.json", "mimeType": "application/json", "buffer": source})
                page.get_by_role("button", name="Apply contract").click()
                expect(page.get_by_text("Requests must match the project contract.")).to_be_visible()
                contract_url = f"{api}/api/v1/projects/{project_id}/openapi-contract"
                self.assertEqual(page.request.get(contract_url, headers=auth).body(), source)
                page.get_by_role("button", name="Edit saved document").click()
                document = page.get_by_label("OpenAPI document", exact=True)
                expect(document).to_have_value(source.decode())
                document.fill("invalid OpenAPI")
                with page.expect_response(lambda r: r.url.split("?")[0] == contract_url and r.request.method == "PUT") as invalid:
                    page.get_by_role("button", name="Save document").click()
                self.assertEqual(invalid.value.status, 400)
                expect(document).to_have_value("invalid OpenAPI")
                self.assertEqual(page.request.get(contract_url, headers=auth).body(), source)
                yaml_comment = "# Draft in the browser\n"
                document.fill(yaml_comment + source.decode())
                with page.expect_response(lambda r: r.url.split("?")[0] == contract_url and r.request.method == "PUT") as edited:
                    page.get_by_role("button", name="Save document").click()
                self.assertEqual(edited.value.status, 204)
                self.assertEqual(page.request.get(contract_url, headers=auth).text(), yaml_comment + source.decode())
                page.get_by_role("button", name="Close document editor", exact=True).click()
                accepted = page.request.post(target, data={"count": 1})
                self.assertEqual(accepted.status, 201)
                self.assertIn("count", accepted.text())
                rejected = page.request.post(target, data={"count": "one"})
                self.assertEqual(rejected.status, 400)
                self.assertEqual(rejected.json()["errors"][0]["code"], 103)
                self.assertEqual(page.request.put(contract_url, data={}, headers=auth).status, 400)
                self.assertEqual(page.request.post(target, data={}).status, 400)
                self.assertEqual(page.request.get(contract_url.replace(f"/{project_id}/", f"/{other_id}/"), headers=auth).status, 204)
                contract["paths"]["/template-status"]["post"]["requestBody"]["content"]["application/json"]["schema"]["properties"]["count"]["type"] = "string"
                page.get_by_role("button", name="Edit saved document").click()
                document.fill("# Unpublished draft\n" + source.decode())
                self.assertEqual(page.request.put(contract_url, data=contract, headers=auth).status, 204)
                with page.expect_response(lambda r: r.url.split("?")[0] == contract_url and r.request.method == "PUT") as conflict:
                    page.get_by_role("button", name="Save document").click()
                self.assertEqual(conflict.value.status, 409)
                expect(document).to_have_value("# Unpublished draft\n" + source.decode())
                expect(page.get_by_role("alert")).to_contain_text("saved contract changed")
                page.get_by_role("button", name="Discard draft and reload saved version").click()
                expect(document).to_have_value(page.request.get(contract_url, headers=auth).text())
                page.get_by_role("button", name="Close document editor", exact=True).click()
                self.assertEqual(page.request.post(target, data={"count": "one"}).status, 201)
                contract["openapi"] = "3.1.1"
                contract["paths"]["/latency"] = {"get": {"responses": {"2XX": {"description": "Delivery",
                    "content": {"text/plain": {"schema": {"type": "string", "const": "ready"}}}}}}}
                contract["paths"]["/template-status"]["post"]["responses"] = {"202": {"description": "Accepted"}}
                page.get_by_label("OpenAPI 3.0 or 3.1 contract").set_input_files({"name": "responses.json", "mimeType": "application/json", "buffer": json.dumps(contract).encode()})
                page.get_by_label("Also validate stub responses").check()
                page.get_by_role("button", name="Apply contract").click()
                expect(page.get_by_text("Requests and stub responses must match the project contract.")).to_be_visible()
                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/latency").text(), "ready")
                self.assertEqual(page.request.get(contract_url, headers=auth).json()["openapi"], "3.1.1")
                bad_response = page.request.post(target, data={"count": "one"})
                self.assertEqual(bad_response.status, 500)
                self.assertIn("201", bad_response.json()["errors"][0]["detail"])
                recorded = page.request.get(journal, params={"path": "/template-status", "status": "500", "matched": "true"}, headers=auth)
                self.assertEqual(len(recorded.json()), 1)
                self.assertEqual(recorded.json()[0]["validation_issues"], [{"httpMessage": "response", "within": "status", "rule": "undeclared"}])
                page.reload()
                page.get_by_role("button", name="OpenAPI validation", exact=True).click()
                expect(page.get_by_label("Also validate stub responses")).to_be_checked()
                page.get_by_label("Validation mode").select_option("none")
                page.get_by_role("button", name="Apply contract").click()
                expect(page.get_by_text("Validation is off. The OpenAPI document is saved.")).to_be_visible()
                self.assertEqual(page.request.post(target, data={}).status, 201)
                page.reload()
                page.get_by_role("button", name="OpenAPI validation", exact=True).click()
                expect(page.get_by_label("Validation mode")).to_have_value("none")
                expect(page.get_by_label("Also validate stub responses")).to_be_checked()
                page.get_by_role("button", name="Delete saved contract").click()
                expect(page.get_by_text("Request validation is off.")).to_be_visible()
                self.assertEqual(page.request.post(target, data={}).status, 201)
                shared = {"openapi": "3.0.3", "paths": {"/shared-example": {"get": {"responses": {
                    "200": {"$ref": "#/components/responses/Job"}}}}}, "components": {
                    "responses": {"Job": {"content": {"application/json": {"examples": {
                        "queued": {"$ref": "#/components/examples/Queued"}}}}}},
                    "examples": {"Queued": {"value": {"state": "queued", "id": "001"}}}}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/openapi")) as loaded:
                    page.get_by_text("Import OpenAPI", exact=True).locator("input").set_input_files({
                        "name": "shared.json", "mimeType": "application/json", "buffer": json.dumps(shared).encode()})
                self.assertTrue(loaded.value.ok, loaded.value.text())
                self.assertEqual(page.request.get(f"{api}/projects/{project_id}/shared-example").json(), {"state": "queued", "id": "001"})
                variants = {"openapi": "3.0.3", "paths": {"/delivery/{id}": {
                    "parameters": [{"in": "path", "name": "id", "required": True}],
                    "get": {"operationId": "delivery", "parameters": [{"in": "query", "name": "view", "required": True}],
                            "responses": {"200": {"content": {"application/json": {"examples": {
                                "short": {"x-parameter-values": {"id": "001", "view": "short"}, "value": {"count": 2}},
                                "full": {"x-parameter-values": {"id": "001", "view": "full"}, "value": {"count": 2, "unit": "kg"}}}}}}}}}}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/openapi")) as routed:
                    page.get_by_text("Import OpenAPI", exact=True).locator("input").set_input_files({
                        "name": "delivery.json", "mimeType": "application/json", "buffer": json.dumps(variants).encode()})
                self.assertTrue(routed.value.ok, routed.value.text())
                delivery = f"{api}/projects/{project_id}/delivery/001"
                self.assertEqual(page.request.get(delivery + "?view=short").json(), {"count": 2})
                self.assertEqual(page.request.get(delivery + "?view=full").json(), {"count": 2, "unit": "kg"})
                # Other stubs in this project include a catch-all. Check it cannot serve either example.
                self.assertNotIn('"count"', page.request.get(delivery + "?view=other").text())
                page.get_by_role("button", name="Show request log").click()
                page.get_by_label("Log path").fill("/template-status")
                page.get_by_label("Log status").fill("500")
                page.get_by_text("OpenAPI validation issues", exact=True).first.click()
                expect(page.get_by_text("Response · status · undeclared", exact=True)).to_be_visible()
                page.get_by_label("OpenAPI 3.0 or 3.1 contract").set_input_files({"name": "warn.json", "mimeType": "application/json", "buffer": json.dumps(contract).encode()})
                page.get_by_label("Validation mode").select_option("soft")
                page.get_by_label("Also validate stub responses").check()
                page.get_by_role("button", name="Apply contract").click()
                expect(page.get_by_text("Contract violations are logged as warnings.")).to_be_visible()
                options = page.request.get(contract_url, headers=auth, params={"view": "settings"}).json()
                self.assertEqual(options, {"enabled": True, "mode": "soft", "validateResponses": True})
                self.assertEqual(page.request.get(contract_url, headers=auth).json(), contract)
                def call_with_entry(journal_url, call, path, status):
                    def entries():
                        result = page.request.get(journal_url, headers=auth, params={"path": path, "status": status, "limit": 500})
                        self.assertTrue(result.ok, result.text())
                        return result.json()
                    return self.call_with_new_entry(call, entries)

                original, warnings = call_with_entry(journal, lambda: page.request.post(target, data={"count": 10}), "/template-status", 201)
                self.assertEqual(original.status, 201)
                self.assertIn("10", original.text())
                self.assertTrue(warnings["matched"])
                self.assertEqual(warnings["status"], 201)
                self.assertEqual([issue["httpMessage"] for issue in warnings["validation_issues"]], ["request", "response"])
                self.assertEqual(page.request.get(contract_url, headers=auth, params={"view": "settings"}).json()["mode"], "soft")
                self.assertEqual(page.request.put(contract_url + "?mode=unknown", headers=auth, data=contract).status, 400)
                responses = contract["paths"]["/template-status"]["post"]["responses"]
                responses["422"] = {"description": "Invalid request", "content": {
                    "text/plain": {"example": "{{request.method}} {{message}} ({{response.status}})"},
                    "application/problem+json": {"example": {"issues": "{{errors}}"}}}}
                responses["5XX"] = {"description": "Invalid stub response", "content": {
                    "application/json": {"schema": {"type": "string", "enum": ["invalid reply"]}}}}
                page.get_by_label("OpenAPI 3.0 or 3.1 contract").set_input_files({"name": "errors.json", "mimeType": "application/json", "buffer": json.dumps(contract).encode()})
                page.get_by_label("Validation mode").select_option("hard-spec")
                page.get_by_role("button", name="Apply contract").click()
                expect(page.get_by_text("Contract violations return errors defined in the OpenAPI document.")).to_be_visible()
                page.reload()
                page.get_by_role("button", name="OpenAPI validation", exact=True).click()
                expect(page.get_by_label("Validation mode")).to_have_value("hard-spec")
                failed = page.request.post(target, data={})
                self.assertEqual((failed.status, failed.text()), (422, "POST Request failed OpenAPI validation (422)"))
                failed = page.request.post(target, data={}, headers={"Accept": "application/problem+json"})
                self.assertEqual((failed.status, failed.headers["content-type"]), (422, "application/problem+json"))
                self.assertGreater(len(failed.json()["issues"]), 0)
                failed = page.request.post(target, data={"count": "one"})
                self.assertEqual((failed.status, failed.json()), (500, "invalid reply"))
                shape = {"type": "object", "required": ["id", "pieces"], "properties": {
                    "id": {"type": "string", "format": "uuid"},
                    "recipient": {"type": "string", "x-faker": "name.first_name"},
                    "country": {"type": "string", "pattern": "^[A-Z]{3}$", "x-faker": "country.code3"},
                    "pieces": {"type": "array", "minItems": 2, "maxItems": 2,
                               "items": {"type": "integer", "minimum": 2, "maximum": 8, "multipleOf": 2}}}}
                shipment = {"openapi": "3.0.3", "info": {"title": "Shipment", "version": "1"},
                            "paths": {"/generated-shipment": {"get": {"responses": {"201": {
                                "description": "Shipment", "content": {"application/json": {
                                    "schema": {"$ref": "#/components/schemas/Shipment"}}}}}}}},
                            "components": {"schemas": {"Shipment": shape}}}
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/openapi")) as generated:
                    page.get_by_text("Import OpenAPI", exact=True).locator("input").set_input_files({
                        "name": "shipment.json", "mimeType": "application/json", "buffer": json.dumps(shipment).encode()})
                self.assertTrue(generated.value.ok, generated.value.text())
                self.assertEqual(page.request.put(contract_url + "?scope=requests-and-responses", data=shipment, headers=auth).status, 204)
                shipment_url = f"{api}/projects/{project_id}/generated-shipment"
                result = page.request.get(shipment_url)
                self.assertEqual(result.status, 201, result.text())
                self.assertEqual(uuid.UUID(result.json()["id"]).version, 4)
                self.assertTrue(result.json()["recipient"].strip())
                self.assertRegex(result.json()["country"], r"^[A-Z]{3}$")
                self.assertEqual(len(result.json()["pieces"]), 2)
                self.assertTrue(all(n in (2, 4, 6, 8) for n in result.json()["pieces"]))
                self.assertEqual(page.request.get(shipment_url).body(), result.body())
                shipment["paths"]["/shipment-route/{id}"] = shipment["paths"].pop("/generated-shipment")
                operation = shipment["paths"]["/shipment-route/{id}"]["get"]
                operation["operationId"] = "generatedShipmentRoute"
                operation["parameters"] = [
                    {"in": "path", "name": "id", "required": True, "schema": {"type": "string", "x-faker": "id.uuid"}},
                    {"in": "query", "name": "region", "required": True, "schema": {"type": "string", "enum": ["west"]}},
                    {"in": "query", "name": "label", "required": True,
                     "schema": {"type": "array", "items": {"type": "string"}, "default": ["box", "tea", "tea"]}}]
                page.get_by_label("Generate OpenAPI path and query values").check()
                with page.expect_response(lambda r: r.request.method == "POST" and "generateParameters=true" in r.url) as routes:
                    page.get_by_text("Import OpenAPI", exact=True).locator("input").set_input_files({
                        "name": "routes.json", "mimeType": "application/json", "buffer": json.dumps(shipment).encode()})
                self.assertTrue(routes.value.ok, routes.value.text())
                saved_stubs = page.request.get(f"{api}/api/v1/projects/{project_id}/stub", headers=auth).json()
                saved_route, = [stub for stub in saved_stubs if stub["name"] == "generatedShipmentRoute"]
                self.assertEqual(uuid.UUID(saved_route["path"].rsplit("/", 1)[1]).version, 4)
                self.assertEqual(json.loads(saved_route["query_params"]), {"region": "west"})
                self.assertEqual(page.request.put(contract_url + "?scope=requests-and-responses", data=shipment, headers=auth).status, 204)
                response_url = f"{api}/projects/{project_id}" + saved_route["path"]
                self.assertEqual(page.request.get(response_url + "?region=west&label=tea&label=box&label=tea").status, 201)

                self.assertEqual(page.request.delete(contract_url, headers=auth).status, 204)
                missing_label = page.request.get(response_url + "?region=west&label=tea&label=box")
                self.assertEqual((missing_label.status, missing_label.json()), (200, {"fallback": True}))
                shipment["paths"]["/parcel-groups/{group}"] = shipment["paths"].pop("/shipment-route/{id}")
                operation["operationId"] = "parcelGroup"
                operation["parameters"] = [{"name": "group", "in": "path", "required": True,
                    "style": "matrix", "explode": True, "schema": {
                        "type": "array", "items": {"type": "string"}, "default": ["tea,box", "a/b"]}}]
                with page.expect_response(lambda r: r.request.method == "POST" and "generateParameters=true" in r.url) as groups:
                    page.get_by_text("Import OpenAPI", exact=True).locator("input").set_input_files({
                        "name": "groups.json", "mimeType": "application/json", "buffer": json.dumps(shipment).encode()})
                self.assertTrue(groups.value.ok, groups.value.text())
                group_url = f"{api}/projects/{project_id}/parcel-groups/;group=tea%2Cbox;group=a%2Fb"
                self.assertEqual(page.request.get(group_url + "?page=1").status, 201)
                self.assertEqual(page.request.get(group_url.replace("%2C", ",")).json(), {"fallback": True})
                capture_url = f"{api}/api/v1/projects/{project_id}/journal-settings"
                saved_headers = page.request.get(capture_url, headers=auth).json().get("headerNames", [])
                self.assertTrue(page.request.put(capture_url, headers=auth, data={"headerNames": ["Authorization"]}).ok)
                basic = "Basic " + base64.b64encode(b"journal:example").decode()
                self.assertEqual(page.request.get(group_url, headers={"Authorization": basic}).status, 201)
                self.assertEqual(page.request.get(group_url).status, 201)
                criteria = {"method": "GET", "basicAuthCredentials": {"username": "journal", "password": "example"}}
                journal = f"{api}/api/v1/projects/{project_id}/stub-requests"
                self.assertEqual(len(page.request.post(journal, headers=auth, data=criteria).json()), 1)
                self.assertEqual(page.request.post(journal + "?view=count", headers=auth, data=criteria).json(), {"count": 1})
                self.assertEqual(page.request.post(journal + "/remove", headers=auth, data=criteria).json(), {"deleted": 1})
                self.assertEqual(page.request.post(journal + "?view=count", headers=auth, data=criteria).json(), {"count": 0})
                self.assertTrue(page.request.put(capture_url, headers=auth, data={"headerNames": saved_headers}).ok)
                imposter = {"protocol": "http", "name": "Dispatch", "port": 4545,
                    "stubs": [{"predicates": [{"equals": {"method": "GET", "path": "/mb-dispatch",
                        "query": {"zone": "north"}}}], "responses": [
                            {"is": {"statusCode": 201, "body": {"queued": True}}, "repeat": 2,
                             "behaviors": [{"wait": 80}, {"wait": 40}]},
                            {"is": {"statusCode": 202, "body": "AP8=", "_mode": "binary"}}]}],
                    "defaultResponse": {"statusCode": 404, "body": "no dispatch"}}
                imposters = {"imposters": [{"protocol": "tcp", "stubs": []}, imposter]}
                page.get_by_label("Mountebank JSON file").set_input_files({
                    "name": "imposters.json", "mimeType": "application/json", "buffer": json.dumps(imposters).encode()})
                page.get_by_label("Service to import").select_option(value="1")
                with page.expect_response(lambda r: r.request.method == "POST" and r.url.endswith("/mountebank")) as selected:
                    page.get_by_role("button", name="Import selected service").click()
                self.assertEqual(selected.value.request.post_data_json, imposter)
                self.assertEqual(selected.value.json(), {"imported": 2}, selected.value.text())
                dispatch = f"{api}/projects/{project_id}/MB-DISPATCH?ZONE=NORTH"
                for status in (201, 201, 202, 201):
                    started = time.monotonic()
                    reply = page.request.get(dispatch)
                    self.assertEqual(reply.status, status, reply.body())
                    if status == 201:
                        self.assertGreaterEqual(time.monotonic() - started, 0.115)
                        self.assertEqual(reply.json(), {"queued": True})
                    else:
                        self.assertEqual(reply.body(), bytes([0, 255]))
                repeated = page.request.post(f"{api}/api/v1/projects/{project_id}/mountebank", headers=auth, data=imposter)
                self.assertEqual(repeated.status, 409)
                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                page.get_by_role("link", name="Add stub").click()
                page.get_by_label("Stub name").fill("Find book")
                page.get_by_label("Request path", exact=True).fill("/graphql")
                page.get_by_label("HTTP method").select_option("ANY")
                page.get_by_label("Priority (1 is highest)").fill("1")
                page.locator("details.request-conditions > summary").click()
                editor.fill(json.dumps({"graphqlQuery": "query Book { book(id:42){ title isbn } }"}))
                page.get_by_label("Response body", exact=True).fill('{"data":{"book":{"title":"SQL","isbn":"42"}}}')
                page.locator('form.stub-form button[type="submit"]').click()
                page.wait_for_url(re.compile(r"/rest/stubs/\d+$"))
                expect(page.get_by_role("button", name="Save", exact=True)).to_be_visible()
                expect(editor).to_have_value(re.compile("graphqlQuery"))
                url = f"{api}/projects/{project_id}/graphql"
                query = "query Other {id} query Book($n: ID){book(id:$n){isbn title}}"
                request = {"query": query, "operationName": "Book", "variables": {"n": 42}}
                reply = page.request.post(url, data=request)
                self.assertEqual(reply.json()["data"]["book"]["title"], "SQL")
                get = page.request.get(url, params={**request, "variables": '{"n":42}'})
                self.assertEqual(get.json(), reply.json())
                miss = page.request.post(url, data={**request, "operationName": "Other"})
                self.assertNotEqual(miss.body(), reply.body())
                page.goto(f"{ui}/project/{project_id}/rest/stubs#manage")
                page.get_by_role("button", name="GraphQL schema", exact=True).click()
                schema_url = f"{api}/api/v1/projects/{project_id}/graphql-schema"
                self.assertEqual(page.request.get(schema_url, headers=auth).status, 204)
                sdl = "type Query { book(id: ID!): Book }\ntype Book { title: String! isbn: ID! }\n"
                page.get_by_label("GraphQL schema file").set_input_files({
                    "name": "books.graphql", "mimeType": "application/graphql", "buffer": sdl.encode()})
                schema_editor = page.get_by_label("Schema definition (SDL)")
                expect(schema_editor).to_have_value(sdl)
                page.get_by_role("button", name="Save schema").click()
                expect(page.get_by_text("Schema saved.", exact=True)).to_be_visible()
                self.assertEqual(page.request.get(schema_url, headers=auth).text(), sdl)
                oversized = page.request.put(schema_url, headers=auth, data=b" " * (2 * 1024 * 1024 + 1))
                self.assertEqual(oversized.status, 413)
                self.assertEqual(page.request.get(f"{api}/api/v1/projects/{other_id}/graphql-schema", headers=auth).status, 204)
                schema_editor.fill("type Query { broken: Missing }")
                page.get_by_role("button", name="Save schema").click()
                expect(page.get_by_role("alert").filter(has_text="Missing")).to_be_visible()
                page.reload()
                page.get_by_role("button", name="GraphQL schema", exact=True).click()
                expect(schema_editor).to_have_value(sdl)
                mine = "type Query { mine: String }"
                theirs = "type Query { theirs: Int }"
                schema_editor.fill(mine)
                self.assertEqual(page.request.put(schema_url, headers=auth, data=theirs).status, 204)
                page.get_by_role("button", name="Save schema").click()
                expect(page.get_by_role("alert").filter(has_text="saved schema or its settings changed")).to_be_visible()
                expect(schema_editor).to_have_value(mine)
                expect(page.get_by_role("button", name="Remove schema")).to_be_disabled()
                self.assertEqual(page.request.get(schema_url, headers=auth).text(), theirs)
                page.once("dialog", lambda dialog: dialog.dismiss())
                page.get_by_role("button", name="Reload saved schema").click()
                expect(schema_editor).to_have_value(mine)
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Reload saved schema").click()
                expect(schema_editor).to_have_value(theirs)
                page.once("dialog", lambda dialog: dialog.accept())
                page.get_by_role("button", name="Remove schema").click()
                expect(page.get_by_text("Schema removed.", exact=True)).to_be_visible()
                self.assertEqual(page.request.get(schema_url, headers=auth).status, 204)
                mock_project = page.request.post(f"{api}/api/v1/projects", headers=auth, data={"name": project + "-graphql"})
                self.assertTrue(mock_project.ok, mock_project.text())
                mock_id = mock_project.json()["id"]
                management = f"{api}/api/v1/projects/{mock_id}"
                endpoint = f"{api}/projects/{mock_id}/graphql"
                self.assertEqual(page.request.get(endpoint, params={"query": "{__typename}"}).status, 404)
                schema = sdl + "extend type Query { books: [Book!]! } type Mutation { rename: Book }"
                self.assertEqual(page.request.put(management + "/graphql-schema", headers=auth, data=schema).status, 204)
                result = page.request.post(endpoint, data={"query": "{ shelf: books { __typename isbn title } }"})
                self.assertEqual(result.status, 200, result.text())
                books = result.json()["data"]["shelf"]
                self.assertEqual(len(books), 3)
                self.assertTrue(all(book["__typename"] == "Book" and book["title"] and book["isbn"] for book in books))
                root = page.request.post(f"{api}/projects/{mock_id}/", data={"query": "mutation { rename { isbn } }"})
                self.assertEqual(root.status, 200, root.text())
                self.assertTrue(root.json()["data"]["rename"]["isbn"])
                wrong_method = page.request.get(endpoint, params={"query": "mutation { rename { isbn } }"})
                self.assertEqual(wrong_method.status, 405)
                self.assertEqual(wrong_method.headers["allow"], "POST")
                self.assertEqual(page.request.post(endpoint, data=b"x" * (1024*1024+1)).status, 413)
                journal = management + "/stub-requests"
                inspect, inspected = call_with_entry(journal, lambda: page.request.get(
                    endpoint, params={"query": '{__type(name:"Book"){fields{name}}}'}), "/graphql", 200)
                self.assertEqual({f["name"] for f in inspect.json()["data"]["__type"]["fields"]}, {"isbn", "title"})
                invalid, rejected = call_with_entry(journal, lambda: page.request.post(
                    endpoint, data={"query": "{books{missing}}"}), "/graphql", 400)
                self.assertEqual(invalid.status, 400)
                self.assertIn("missing", invalid.json()["errors"][0]["message"])
                self.assertEqual((inspected["status"], inspected["matched"]), (200, True))
                self.assertEqual((rejected["status"], rejected["matched"]), (400, False))
                log = page.request.get(journal, headers=auth).json()
                page.goto(f"{ui}/project/{mock_id}/rest/stubs#manage")
                page.get_by_role("button", name="GraphQL schema", exact=True).click()
                recording = page.get_by_label("Record GraphQL queries and responses for stub conversion")
                expect(recording).not_to_be_checked()
                self.assertFalse(any(e.get("can_convert") for e in log))
                self.assertEqual(page.request.post(journal + "/" + rejected["request_id"] + "/convert", headers=auth).status, 409)
                with page.expect_response(lambda r: r.request.method == "PUT" and "view=recording" in r.url):
                    recording.check()
                query = {"query": "query Archived { books { title isbn } }"}
                captured, capture_log = call_with_entry(journal, lambda: page.request.post(endpoint, data=query), "/graphql", 200)
                self.assertEqual(captured.status, 200)
                captured_id = capture_log["request_id"]
                with page.expect_response(lambda r: r.request.method == "PUT" and "view=recording" in r.url):
                    recording.uncheck()
                page.get_by_role("button", name="Show request log").click()
                with page.expect_response(lambda r: r.url.endswith("/convert")) as converted:
                    page.get_by_role("button", name="Convert to stub").click()
                self.assertEqual(converted.value.status, 201, converted.value.text())
                saved = converted.value.json()
                expect(page.get_by_text(saved["name"], exact=True)).to_be_visible()
                replay, replay_log = call_with_entry(
                    journal, lambda: page.request.post(endpoint, data={"query": "query Archived { books { isbn title } }"}), "/graphql", 200)
                self.assertEqual(replay.body(), captured.body())
                self.assertEqual(replay_log["stub_id"], saved["id"])
                self.assertEqual(page.request.post(journal + "/" + captured_id + "/convert", headers=auth).status, 409)
                self.assertTrue(page.request.delete(management + "/stub/" + str(saved["id"]), headers=auth).ok)
                page.get_by_role("button", name="Hide request log").click()
                page.get_by_text("Generated values", exact=True).click()
                page.get_by_label("String generation").select_option("fixed")
                page.get_by_label("Fixed String", exact=True).fill("Warehouse")
                page.get_by_label("ID generation").select_option("pattern")
                page.get_by_label("ID pattern").fill("[A-Z]{2}[0-9]{4}")
                page.get_by_label("Items per list").fill("2")
                page.get_by_role("button", name="Save generation settings").click()
                expect(page.get_by_text("Generation settings saved.", exact=True)).to_be_visible()
                def generated_books():
                    return page.request.get(endpoint, params={"query": "{books{title isbn}}"}).json()["data"]["books"]
                configured = generated_books()
                self.assertEqual([b["title"] for b in configured], ["Warehouse"] * 2)
                self.assertTrue(all(re.fullmatch(r"[A-Z]{2}[0-9]{4}", b["isbn"]) for b in configured))
                settings_url = management + "/graphql-schema?view=generation"
                self.assertEqual(page.request.put(settings_url, headers=auth, data={"listSize": -2}).status, 400)
                self.assertEqual(page.request.get(settings_url, headers=auth).json()["listSize"], 2)
                self.assertEqual(page.request.put(management + "/graphql-schema", headers=auth, data=schema).status, 204)
                self.assertEqual([b["title"] for b in generated_books()], ["Warehouse"] * 2)
                # The external schema update advanced the revision. Never overwrite it silently.
                restore = page.get_by_role("button", name="Restore defaults")
                with page.expect_response(lambda r: r.request.method == "PUT" and "view=generation" in r.url) as stale:
                    restore.click()
                self.assertEqual(stale.value.status, 409)
                page.get_by_role("button", name="Reload saved settings").click()
                with page.expect_response(lambda r: r.request.method == "PUT" and "view=generation" in r.url) as restored:
                    restore.click()
                self.assertTrue(restored.value.ok, restored.value.text())
                self.assertEqual(len(generated_books()), 3)
                manual = {"name": "Chosen response", "request": {"urlPath": "/graphql", "method": "POST"},
                          "response": {"status": 202, "body": "queued"}}
                self.assertTrue(page.request.post(management + "/wiremock", headers=auth, data=manual).ok)
                self.assertEqual(page.request.post(endpoint, data={"query": "{books{title}}"}).status, 202)
                modes = management + "/graphql-schema?view=validation"
                self.assertEqual(page.request.get(modes, headers=auth).json(), {"mode": "off"})
                def select_validation(mode):
                    with page.expect_response(lambda r: r.request.method == "PUT" and "view=validation" in r.url) as saved:
                        page.get_by_label("GraphQL validation mode").select_option(mode)
                    self.assertEqual(saved.value.status, 204)
                select_validation("soft")
                warned, warning_log = call_with_entry(journal, lambda: page.request.post(endpoint, data={"query": "{missing}"}), "/graphql", 202)
                self.assertEqual((warned.status, warned.text()), (202, "queued"))
                self.assertEqual([(i["httpMessage"], i["within"]) for i in warning_log["validation_issues"]],
                                 [("request", "GraphQL"), ("response", "GraphQL")])
                oversized = {"query": "{books{title}}", "padding": "x" * (1 << 20)}
                warned = page.request.post(endpoint, data=oversized)
                self.assertEqual((warned.status, warned.text()), (202, "queued"))
                select_validation("hard")
                self.assertEqual(page.request.post(endpoint, data=oversized).status, 413)
                invalid, invalid_log = call_with_entry(journal, lambda: page.request.post(endpoint, data={"query": "{missing}"}), "/graphql", 400)
                self.assertEqual(invalid.status, 400)
                self.assertIn("missing", invalid.json()["errors"][0]["message"])
                invalid_reply, reply_log = call_with_entry(journal, lambda: page.request.post(endpoint, data={"query": "{books{title}}"}), "/graphql", 500)
                self.assertEqual(invalid_reply.status, 500)
                self.assertIn("JSON", invalid_reply.json()["errors"][0]["message"])
                self.assertEqual([(e["status"], e["matched"]) for e in (reply_log, invalid_log)], [(500, True), (400, False)])
                self.assertEqual(reply_log["validation_issues"][0]["httpMessage"], "response")
                step = {"name": "GraphQL transition", "priority": 1, "scenarioName": "GraphQL workflow",
                        "requiredScenarioState": "Started", "newScenarioState": "Done",
                        "request": {"method": "POST", "urlPath": "/graphql",
                                    "headers": {"X-Graph-Flow": {"equalTo": "apply"}}},
                        "response": {"status": 200, "jsonBody": {"data": {"books": []}}}}
                self.assertTrue(page.request.post(management + "/wiremock", headers=auth, data=step).ok)
                flow = {"X-Graph-Flow": "apply"}
                self.assertEqual(page.request.post(endpoint, headers=flow, data={"query": "{missing}"}).status, 400)
                advanced = page.request.post(endpoint, headers=flow, data={"query": "{books{title}}"})
                self.assertEqual((advanced.status, advanced.json()), (200, {"data": {"books": []}}))
                self.assertEqual(page.request.post(endpoint, headers=flow, data={"query": "{books{title}}"}).status, 500)
                self.assertEqual(page.request.get(endpoint, params={"query": "{books{title}}"}).status, 200)
                self.assertEqual(page.request.put(modes, headers=auth, data={"mode":"unknown"}).status, 400)
                self.assertEqual(page.request.get(modes, headers=auth).json(), {"mode":"hard"})
                self.assertEqual(page.request.put(management + "/graphql-schema", headers=auth, data="type Query { stock: Int! }").status, 204)
                self.assertEqual(page.request.get(modes, headers=auth).json(), {"mode":"hard"})
                self.assertIsInstance(page.request.get(endpoint, params={"query": "{stock}"}).json()["data"]["stock"], int)
                self.assertEqual(page.request.delete(management + "/graphql-schema", headers=auth).status, 204)
                self.assertEqual(page.request.get(endpoint, params={"query": "{stock}"}).status, 404)
                link = 'extend schema @link(url:"https://specs.apollo.dev/federation/v2.3", import:["@key"])'
                catalog = link + ' type Query { featured: Product! } type Product @key(fields:"sku"){sku:ID! title:String!}'
                reviews = link + ' type Product @key(fields:"sku"){sku:ID! score:Int!}'
                page.reload()
                page.get_by_role("button", name="GraphQL schema", exact=True).click()
                page.get_by_label("Apollo Federation subgraph").check()
                page.get_by_label("Schema definition (SDL)").fill(catalog)
                page.get_by_role("button", name="Save schema").click()
                expect(page.get_by_text("Schema saved.", exact=True)).to_be_visible()
                page.reload()
                page.get_by_role("button", name="GraphQL schema", exact=True).click()
                expect(page.get_by_label("Apollo Federation subgraph")).to_be_checked()
                product_endpoint = f"{api}/projects/{mock_id}/"
                review_endpoint = f"{api}/projects/{other_id}/"
                review_schema = f"{api}/api/v1/projects/{other_id}/graphql-schema"
                self.assertEqual(page.request.put(review_schema + "?federation=true", headers=auth, data=reviews).status, 204)
                self.assertEqual(page.request.put(review_schema + "?federation=true", headers=auth, data=reviews.replace('fields:"sku"', 'fields:"missing"')).status, 400)
                discovered = page.request.post(review_endpoint, data={"query":"{ _service { sdl } }"})
                self.assertEqual(discovered.json()["data"]["_service"]["sdl"], reviews)
                for url, settings in [(management + "/graphql-schema", {"id":{"fixed":"P42"}, "string":{"fixed":"Atlas"}}),
                                      (review_schema, {"int":{"min":7, "max":7}})]:
                    self.assertEqual(page.request.put(url + "?view=generation", headers=auth, data=settings).status, 204)
                ref = page.request.post(product_endpoint, data={"query":"{featured {__typename sku}}"}).json()["data"]["featured"]
                self.assertEqual(ref, {"__typename":"Product", "sku":"P42"})
                entity = page.request.post(review_endpoint, data={"query": "query($r:[_Any!]!){_entities(representations:$r){... on Product{sku score}}}",
                                                                  "variables": {"r":[ref]}})
                self.assertEqual(entity.json()["data"]["_entities"], [{"sku":"P42", "score":7}])
                har_route = "/har-orders"
                entries = [{"request":{"method":"POST","url":"https://recorded.example"+har_route,
                                       "postData":{"mimeType":"application/json","text":json.dumps({"item":item,"qty":1})}},
                            "response":{"status":201,"content":{"mimeType":"text/plain","text":item}}}
                           for item in ("tea","coffee")]
                har = {"log":{"entries":entries}}
                with page.expect_response(lambda res: res.url.endswith("/har") and res.request.method == "POST") as imported_har:
                    page.locator('input[type=file][accept=".har"]').set_input_files({
                        "name":"orders.har","mimeType":"application/json","buffer":json.dumps(har).encode()})
                self.assertEqual(imported_har.value.json(), {"imported":2})
                for item in ("coffee", "tea"):
                    replay = page.request.post(product_endpoint.rstrip("/") + har_route, data={"qty":1.0,"item":item})
                    self.assertEqual((replay.status, replay.text()), (201,item))
                self.check_proxy_recording(page, api, mock_id, other_id, auth)
                if os.environ.get("SUPERMOCK_APOLLO_TEST_DIR"):
                    subprocess.run(["node", str(Path(__file__).with_name("federation_gateway.cjs")),
                                    product_endpoint, review_endpoint], check=True, timeout=30)
            finally:
                browser.close()


if __name__ == "__main__":
    unittest.main()
