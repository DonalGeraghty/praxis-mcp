"""Praxis MCP: authenticated, read-only nutrition tools for external LLMs."""
import os
import secrets

import uvicorn
from mcp.server.fastmcp import FastMCP
from mcp.types import ToolAnnotations
from mcp.server.transport_security import TransportSecuritySettings
from starlette.responses import JSONResponse

from janus_client import nutrition, parse_day
from oauth_gate import OAuthGate, SCOPE

AUTH_MODE = os.environ.get("PRAXIS_AUTH_MODE", "bearer")
if AUTH_MODE not in ("bearer", "oauth"):
    raise ValueError("Invalid PRAXIS_AUTH_MODE")
TOOL_META = {"securitySchemes": [{"type": "oauth2", "scopes": [SCOPE]}]} if AUTH_MODE == "oauth" else None

mcp = FastMCP(
    "Praxis",
    instructions="Read recorded Nyx nutrition. Empty days mean no entries, not fasting. Values are estimates.",
    stateless_http=True,
    json_response=True,
    # Cloud Run terminates HTTPS. Explicitly protect the entire ASGI app below.
    transport_security=TransportSecuritySettings(enable_dns_rebinding_protection=False),
)
READ_ONLY = ToolAnnotations(readOnlyHint=True, destructiveHint=False, idempotentHint=True, openWorldHint=True)


@mcp.tool(annotations=READ_ONLY, meta=TOOL_META)
async def get_today_nutrition() -> dict:
    """Get today's recorded food, calories and protein in Europe/Dublin."""
    return await nutrition("today")


@mcp.tool(annotations=READ_ONLY, meta=TOOL_META)
async def get_daily_nutrition(date: str) -> dict:
    """Get recorded food, calories and protein for a Dublin calendar date (YYYY-MM-DD)."""
    return await nutrition("daily", {"date": parse_day(date).isoformat()})


@mcp.tool(annotations=READ_ONLY, meta=TOOL_META)
async def get_nutrition_history(start: str, end: str) -> dict:
    """Get daily calorie and protein totals, inclusive dates, at most 31 days."""
    first, last = parse_day(start), parse_day(end)
    if not 1 <= (last - first).days + 1 <= 31:
        raise ValueError("History requires 1–31 inclusive days")
    return await nutrition("history", {"start": first.isoformat(), "end": last.isoformat()})


class BearerGate:
    """Single-owner HTTP access for clients supporting a custom bearer header."""
    def __init__(self, app):
        self.app = app

    async def __call__(self, scope, receive, send):
        if scope["type"] == "http":
            expected = os.environ.get("PRAXIS_ACCESS_TOKEN", "")
            headers = [value for key, value in scope["headers"] if key.lower() == b"authorization"]
            valid = (len(expected) >= 32 and len(headers) == 1
                     and secrets.compare_digest(headers[0], b"Bearer " + expected.encode()))
            if not valid:
                response = JSONResponse({"error": "Unauthorized"}, status_code=401,
                                        headers={"Cache-Control": "no-store", "WWW-Authenticate": "Bearer"})
                return await response(scope, receive, send)

            async def no_store(message):
                if message["type"] == "http.response.start":
                    message["headers"] = [(k, v) for k, v in message.get("headers", [])
                                          if k.lower() != b"cache-control"] + [(b"cache-control", b"no-store")]
                await send(message)
            return await self.app(scope, receive, no_store)
        return await self.app(scope, receive, send)


app = OAuthGate(mcp.streamable_http_app()) if AUTH_MODE == "oauth" else BearerGate(mcp.streamable_http_app())

if __name__ == "__main__":
    if (AUTH_MODE == "bearer" and len(os.environ.get("PRAXIS_ACCESS_TOKEN", "")) < 32) or not os.environ.get("JANUS_NUTRITION_TOKEN"):
        raise SystemExit("Configure both secrets before starting Praxis")
    uvicorn.run(app, host="0.0.0.0", port=int(os.environ.get("PORT", "8080")), access_log=False)
