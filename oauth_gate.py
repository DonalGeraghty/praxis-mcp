"""Single-owner OAuth resource server; Auth0 issues tokens, Praxis verifies them."""
import asyncio
import os
from urllib.parse import urlsplit

import jwt
from starlette.responses import JSONResponse

SCOPE = "nutrition:read"


def config():
    issuer = os.environ.get("PRAXIS_OAUTH_ISSUER", "")
    resource = os.environ.get("PRAXIS_OAUTH_RESOURCE", "")
    subject = os.environ.get("PRAXIS_OAUTH_SUBJECT", "")
    client = os.environ.get("PRAXIS_OAUTH_CLIENT_ID", "")
    for value in (issuer, resource):
        u = urlsplit(value)
        if u.scheme != "https" or not u.hostname or u.username or u.password or u.query or u.fragment:
            raise ValueError("OAuth URLs must be HTTPS")
    if urlsplit(issuer).path != "/" or not resource.endswith("/mcp") or not subject or not client:
        raise ValueError("Configure issuer (with trailing slash), resource, subject and client ID")
    return issuer, resource, subject, client


class OAuthGate:
    def __init__(self, app):
        self.app = app
        self.issuer, self.resource, self.subject, self.client = config()
        self.keys = jwt.PyJWKClient(self.issuer + ".well-known/jwks.json", timeout=5)
        u = urlsplit(self.resource)
        self.metadata_path = "/.well-known/oauth-protected-resource" + u.path
        self.metadata_url = f"{u.scheme}://{u.netloc}{self.metadata_path}"

    def verify(self, token):
        if len(token) > 16384:
            return False
        try:
            header = jwt.get_unverified_header(token)
            if header.get("alg") != "RS256" or not isinstance(header.get("kid"), str):
                return False
            key = self.keys.get_signing_key_from_jwt(token).key
            claims = jwt.decode(token, key, algorithms=["RS256"], issuer=self.issuer,
                                audience=self.resource,
                                options={"require": ["exp", "iat", "iss", "aud", "sub"]})
            return (claims["sub"] == self.subject and claims.get("azp") == self.client
                    and SCOPE in claims.get("scope", "").split()
                    and claims.get("gty") != "client-credentials")
        except (jwt.PyJWTError, ValueError, TypeError, AttributeError, OSError):
            return False

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            return await self.app(scope, receive, send)
        if scope["method"] == "GET" and scope["path"] in (
            self.metadata_path, "/.well-known/oauth-protected-resource"
        ):
            response = JSONResponse({
                "resource": self.resource,
                "authorization_servers": [self.issuer],
                "scopes_supported": [SCOPE],
                "bearer_methods_supported": ["header"],
            }, headers={"Cache-Control": "no-store"})
            return await response(scope, receive, send)
        headers = [v for k, v in scope["headers"] if k.lower() == b"authorization"]
        token = ""
        if len(headers) == 1 and headers[0].startswith(b"Bearer "):
            try:
                token = headers[0][7:].decode("ascii")
            except UnicodeError:
                pass
        if not token or not await asyncio.to_thread(self.verify, token):
            response = JSONResponse({"error": "Unauthorized"}, status_code=401, headers={
                "Cache-Control": "no-store",
                "WWW-Authenticate": f'Bearer resource_metadata="{self.metadata_url}", scope="{SCOPE}"',
            })
            return await response(scope, receive, send)

        async def no_store(message):
            if message["type"] == "http.response.start":
                message["headers"] = [(k, v) for k, v in message.get("headers", [])
                                      if k.lower() != b"cache-control"] + [(b"cache-control", b"no-store")]
            await send(message)
        return await self.app(scope, receive, no_store)
