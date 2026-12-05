import requests

from settings import Settings


class AirClient:
    def __init__(self, settings: Settings, session: requests.Session | None = None):
        self.settings = settings
        self.session = session or requests.Session()

    def search(self, origin: str):
        return self._get("/search", {"from": origin})

    def _get(self, path: str, params: dict):
        url = f"{self.settings.api_base}{path}"
        return self.session.get(url, params=params, timeout=self.settings.timeout_s).json()
