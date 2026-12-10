"""Read-only Janus nutrition client."""
import os
import re
from datetime import date
from urllib.parse import urlsplit

import httpx


def parse_day(value):
    if not re.fullmatch(r"\d{4}-\d{2}-\d{2}", value):
        raise ValueError("Use YYYY-MM-DD")
    return date.fromisoformat(value)


async def nutrition(path, params=None):
    base = os.environ["JANUS_API_URL"].rstrip("/")
    url = urlsplit(base)
    if url.scheme != "https" or not url.hostname or url.username or url.password or url.query or url.fragment:
        raise RuntimeError("JANUS_API_URL must be an HTTPS URL")
    token = os.environ["JANUS_NUTRITION_TOKEN"]
    if not token:
        raise RuntimeError("Janus token missing")
    try:
        async with httpx.AsyncClient(timeout=15, follow_redirects=False) as client:
            response = await client.get(
                f"{base}/api/v1/external-llm/nutrition/{path}",
                params=params,
                headers={"Authorization": f"Bearer {token}"},
            )
            if response.status_code != 200:
                raise RuntimeError(f"Janus nutrition unavailable (HTTP {response.status_code})")
            result = response.json()
            if not isinstance(result, dict):
                raise ValueError("Invalid response")
            return result
    except (httpx.HTTPError, ValueError):
        raise RuntimeError("Janus nutrition unavailable") from None
