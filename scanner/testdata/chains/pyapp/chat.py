import requests


class ChatNotifier:
    def __init__(self, api_url: str, instance_id: str, token: str):
        self.base = f"{api_url.rstrip('/')}/waInstance{instance_id}"
        self.token = token
        self.session = requests.Session()

    def _url(self, method: str) -> str:
        return f"{self.base}/{method}/{self.token}"

    def send(self, text: str):
        return self.session.post(self._url("sendMessage"), json={"message": text}, timeout=30)
