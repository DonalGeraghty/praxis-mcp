import os
import time
import unittest
from unittest.mock import patch, Mock

import jwt
from cryptography.hazmat.primitives.asymmetric import rsa
from starlette.responses import JSONResponse
from starlette.testclient import TestClient
from oauth_gate import OAuthGate

ENV = {
    "PRAXIS_OAUTH_ISSUER": "https://tenant.example/",
    "PRAXIS_OAUTH_RESOURCE": "https://praxis.example/mcp",
    "PRAXIS_OAUTH_SUBJECT": "auth0|owner",
    "PRAXIS_OAUTH_CLIENT_ID": "chat-client",
}


class OAuthTests(unittest.TestCase):
    def test_owner_only_and_discovery(self):
        async def upstream(scope, receive, send):
            await JSONResponse({"ok": True})(scope, receive, send)

        key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        with patch.dict(os.environ, ENV):
            gate = OAuthGate(upstream)
        gate.keys = Mock()
        gate.keys.get_signing_key_from_jwt.return_value.key = key.public_key()
        claims = {"iss": ENV["PRAXIS_OAUTH_ISSUER"], "aud": ENV["PRAXIS_OAUTH_RESOURCE"],
                  "sub": ENV["PRAXIS_OAUTH_SUBJECT"], "azp": ENV["PRAXIS_OAUTH_CLIENT_ID"],
                  "scope": "nutrition:read", "iat": int(time.time()), "exp": int(time.time()) + 300}

        def token(overrides=None, signing_key=key):
            return jwt.encode({**claims, **(overrides or {})}, signing_key,
                              algorithm="RS256", headers={"kid": "test"})

        client = TestClient(gate)
        discovery = client.get("/.well-known/oauth-protected-resource/mcp")
        self.assertEqual(discovery.status_code, 200)
        self.assertEqual(discovery.json()["resource"], ENV["PRAXIS_OAUTH_RESOURCE"])
        rejected = client.get("/mcp")
        self.assertEqual(rejected.status_code, 401)
        self.assertIn("resource_metadata=", rejected.headers["WWW-Authenticate"])
        def call(value):
            return client.get("/mcp", headers={"Authorization": "Bearer " + value})
        self.assertEqual(call(token()).status_code, 200)
        for override in [{"sub": "auth0|other"}, {"aud": "https://other.example"},
                         {"iss": "https://other.example/"}, {"scope": "openid"},
                         {"azp": "other-client"}, {"exp": 1}, {"gty": "client-credentials"}]:
            with self.subTest(override=override):
                self.assertEqual(call(token(override)).status_code, 401)
        wrong_key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        self.assertEqual(call(token(signing_key=wrong_key)).status_code, 401)
        self.assertEqual(call("x" * 40).status_code, 401)

    def test_missing_owner_fails_closed(self):
        with patch.dict(os.environ, {**ENV, "PRAXIS_OAUTH_SUBJECT": ""}):
            with self.assertRaises(ValueError):
                OAuthGate(None)
