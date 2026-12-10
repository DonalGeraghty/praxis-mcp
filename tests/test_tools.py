import unittest
from unittest.mock import AsyncMock, patch

from starlette.testclient import TestClient
from server import app, get_daily_nutrition, get_nutrition_history


class PraxisTests(unittest.IsolatedAsyncioTestCase):
    async def test_daily_and_history(self):
        with patch("server.nutrition", new_callable=AsyncMock) as call:
            call.return_value = {"totals": {"calories": 100}}
            self.assertEqual(await get_daily_nutrition("2026-12-10"), call.return_value)
            call.assert_awaited_once_with("daily", {"date": "2026-12-10"})
            with self.assertRaises(ValueError):
                await get_nutrition_history("2026-01-01", "2026-02-01")

    def test_http_gate(self):
        with patch.dict("os.environ", {"PRAXIS_ACCESS_TOKEN": "x" * 40}):
            with TestClient(app) as client:
                self.assertEqual(client.get("/mcp").status_code, 401)
                self.assertEqual(client.get("/mcp", headers={"Authorization": "Bearer wrong"}).status_code, 401)
                response = client.post("/mcp", headers={
                    "Authorization": "Bearer " + "x" * 40,
                    "Accept": "application/json, text/event-stream",
                }, json={"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}})
                self.assertEqual(response.status_code, 200)
                self.assertEqual({t["name"] for t in response.json()["result"]["tools"]},
                                 {"get_today_nutrition", "get_daily_nutrition", "get_nutrition_history"})
