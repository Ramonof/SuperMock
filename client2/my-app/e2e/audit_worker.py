"""Exercise the real worker and AWS CLI against loopback STS and S3 only."""
import json
import os
import subprocess
import tempfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from threading import Thread
from urllib.parse import parse_qs


def deliver(test, bucket, role, member):
    objects = {}

    class Receiver(BaseHTTPRequestHandler):
        def log_message(self, *args):
            pass

        def do_POST(self):
            fields = parse_qs(self.rfile.read(int(self.headers["Content-Length"])).decode())
            if fields.get("Action") != ["AssumeRole"] or fields.get("RoleArn") != [role]:
                self.send_error(400)
                return
            self.send_response(200)
            self.send_header("Content-Type", "text/xml")
            self.end_headers()
            self.wfile.write(b"""<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/">
              <AssumeRoleResult><Credentials><AccessKeyId>temporary</AccessKeyId>
              <SecretAccessKey>fixture</SecretAccessKey><SessionToken>local</SessionToken>
              <Expiration>2030-01-01T00:00:00Z</Expiration></Credentials></AssumeRoleResult>
              </AssumeRoleResponse>""")

        def do_PUT(self):
            if not self.path.startswith("/" + bucket + "/") or self.headers.get("X-Amz-Security-Token") != "local":
                self.send_error(403)
                return
            objects[self.path.split("/", 2)[2]] = self.rfile.read(int(self.headers["Content-Length"]))
            self.send_response(200)
            self.send_header("ETag", '"example"')
            self.end_headers()

    with ThreadingHTTPServer(("127.0.0.1", 0), Receiver) as server, tempfile.TemporaryDirectory() as folder:
        thread = Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            endpoint = "http://127.0.0.1:" + str(server.server_port)
            env = {k: v for k, v in os.environ.items() if not k.upper().startswith("AWS_")}
            env.update(AWS_ACCESS_KEY_ID="test", AWS_SECRET_ACCESS_KEY="test", AWS_EC2_METADATA_DISABLED="true",
                       AWS_DEFAULT_REGION="us-east-1", AWS_ENDPOINT_URL=endpoint,
                       AWS_ENDPOINT_URL_S3=endpoint, AWS_ENDPOINT_URL_STS=endpoint,
                       AWS_REQUEST_CHECKSUM_CALCULATION="when_required", AWS_CONFIG_FILE=folder + "/config",
                       AWS_SHARED_CREDENTIALS_FILE=folder + "/credentials", NO_PROXY="localhost,127.0.0.1",
                       HTTPS_PROXY="http://127.0.0.1:1", HTTP_PROXY="http://127.0.0.1:1",
                       SUPERMOCK_AUDIT_DATABASE_URL=os.environ["SUPERMOCK_E2E_AUDIT_DATABASE_URL"])
            subprocess.run([os.environ["SUPERMOCK_E2E_AUDIT_CLI"], "-workspace", "-once"],
                           env=env, check=True, timeout=45)
        finally:
            server.shutdown()
            thread.join()
    test.assertEqual(objects.pop("test-supermock-integration.txt"), b"SuperMock audit delivery test\n")
    events = [json.loads(line) for body in objects.values() for line in body.splitlines()]
    test.assertTrue(any(e["entity"]["name"] == "audit-example" for e in events))
    test.assertTrue(any(e["entity"]["entityType"] == "USER" and e["action"] == "LOGIN" and
                        e["principal"]["name"] == os.environ["SUPERMOCK_E2E_USER"] for e in events))
    access = [e for e in events if e.get("subject", {}).get("name") == member]
    test.assertEqual([e["action"] for e in access], ["ACL_GRANT", "ACL_REVOKE"])
    for event in access:
        test.assertEqual(event["permission"]["permissions"], [{"id": "MOCK_API:read", "friendlyId": "read"}])
        test.assertEqual(event["principal"]["name"], os.environ["SUPERMOCK_E2E_USER"])
    for kind in ("MOCK_API", "S3_AUDIT_SINK"):
        test.assertTrue(any(e["entity"]["entityType"] == kind and e["action"] == "CREATE" and
                            e["principal"]["name"] == os.environ["SUPERMOCK_E2E_USER"] for e in events))
