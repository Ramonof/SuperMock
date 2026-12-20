"""Build the frontend Dockerfile, then set SUPERMOCK_UI_IMAGE to its local image tag."""
import gzip
import os
import re
import subprocess
import time
import unittest
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen


@unittest.skipUnless(os.environ.get("SUPERMOCK_UI_IMAGE"), "set SUPERMOCK_UI_IMAGE to a built image")
class ProductionImage(unittest.TestCase):
    def test_render_failure_does_not_expose_stack(self):
        # Hide the SSR entrypoint in just this container to force the error path.
        container = subprocess.check_output([
            "docker", "run", "--detach", "--read-only", "--publish", "127.0.0.1::5173",
            "--tmpfs", "/app/dist/server:ro", os.environ["SUPERMOCK_UI_IMAGE"],
        ], text=True).strip()
        self.addCleanup(subprocess.run, ["docker", "rm", "--force", container],
                        stdout=subprocess.DEVNULL, check=True)
        address = subprocess.check_output(["docker", "port", container, "5173/tcp"], text=True).strip()
        deadline = time.monotonic() + 30
        while True:
            try:
                with urlopen("http://" + address + "/login", timeout=2):
                    self.fail("expected SSR failure")
            except HTTPError as err:
                self.assertEqual(err.code, 500)
                self.assertEqual(err.read(), b"Internal Server Error")
                return
            except (URLError, ConnectionError, TimeoutError):
                if time.monotonic() >= deadline:
                    self.fail("production UI did not start within 30 seconds")
                time.sleep(0.2)

    def test_production_routes_and_assets(self):
        container = subprocess.check_output([
            "docker", "run", "--detach", "--read-only", "--publish", "127.0.0.1::5173",
            os.environ["SUPERMOCK_UI_IMAGE"],
        ], text=True).strip()
        self.addCleanup(subprocess.run, ["docker", "rm", "--force", container],
                        stdout=subprocess.DEVNULL, check=True)
        address = subprocess.check_output(["docker", "port", container, "5173/tcp"], text=True).strip()
        base = "http://" + address
        deadline = time.monotonic() + 30
        while True:
            try:
                with urlopen(base + "/", timeout=2) as response:
                    self.assertEqual(response.status, 200)
                break
            except HTTPError:
                raise
            except (URLError, ConnectionError, TimeoutError):
                if time.monotonic() >= deadline:
                    self.fail("production UI did not start within 30 seconds")
                time.sleep(0.2)

        with urlopen(base + "/login", timeout=10) as response:
            html = response.read().decode()
            self.assertEqual(response.headers.get_content_type(), "text/html")
        self.assertIn('id="app"', html)
        self.assertNotIn("<!--app-html-->", html)
        script = re.search(r'<script[^>]+src="(/assets/[^"]+\.js)"', html)
        self.assertIsNotNone(script)
        asset = base + script.group(1)
        with urlopen(asset, timeout=10) as response:
            self.assertIn("javascript", response.headers.get_content_type())
            contents = response.read()
            self.assertGreater(len(contents), 0)
        compressed = Request(asset, headers={"Accept-Encoding": "gzip"})
        with urlopen(compressed, timeout=10) as response:
            self.assertEqual(response.headers.get("Content-Encoding"), "gzip")
            self.assertIn("accept-encoding", response.headers.get("Vary", "").lower())
            self.assertEqual(gzip.decompress(response.read()), contents)

        verify_modules = """
            import fs from 'node:fs';
            const buildOnly = ['src', 'e2e', 'node_modules/vitest',
                               'node_modules/@tanstack/router-plugin', 'node_modules/tailwindcss'];
            for (const path of buildOnly) {
                if (fs.existsSync(path)) throw Error(path + ' present in runtime');
            }
            const directory = './dist/server/assets/';
            for (const file of fs.readdirSync(directory)) {
                if (file.endsWith('.js')) await import(directory + file);
            }
        """
        subprocess.run(["docker", "exec", container, "node", "--input-type=module",
                        "-e", verify_modules], check=True)


if __name__ == "__main__":
    unittest.main()
