"""Set SUPERMOCK_UI_TEST_IMAGE to a locally built frontend image to run this test."""

import os
import subprocess
import time
import unittest
import urllib.error
import urllib.request


@unittest.skipUnless(os.getenv("SUPERMOCK_UI_TEST_IMAGE"), "set SUPERMOCK_UI_TEST_IMAGE to the frontend image")
class ContainerShutdownTest(unittest.TestCase):
    def test_serves_ui_and_stops_cleanly(self):
        def docker(*args):
            return subprocess.check_output(["docker", *args], text=True, timeout=45).strip()

        container = docker("run", "-d", "-p", "127.0.0.1::5173", os.environ["SUPERMOCK_UI_TEST_IMAGE"])
        self.addCleanup(docker, "rm", "-f", container)
        port = docker("port", container, "5173/tcp").rsplit(":", 1)[1]
        deadline = time.monotonic() + 25
        while time.monotonic() < deadline:
            try:
                with urllib.request.urlopen(f"http://127.0.0.1:{port}/", timeout=2) as response:
                    self.assertEqual(response.status, 200)
                    self.assertIn("text/html", response.headers.get("Content-Type", ""))
                    break
            except (OSError, urllib.error.URLError):
                time.sleep(0.2)
        else:
            self.fail("Frontend did not serve HTML: " + docker("logs", "--tail", "15", container))
        docker("stop", "--time", "10", container)
        self.assertEqual(docker("inspect", "-f", "{{.State.ExitCode}}", container), "0")


if __name__ == "__main__":
    unittest.main()
