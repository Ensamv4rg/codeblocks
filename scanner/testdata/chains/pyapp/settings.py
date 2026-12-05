import os
from dataclasses import dataclass


@dataclass
class Settings:
    api_base: str = "https://booking.example-air.com/api"
    chat_api_url: str = "https://chat.example.com"
    timeout_s: int = 30

    @classmethod
    def from_env(cls):
        return cls(
            api_base=os.environ.get("AIR_API_BASE", "https://booking.example-air.com/api"),
            chat_api_url=os.environ.get("CHAT_API_URL", "https://chat.example.com"),
        )


@dataclass
class Fare:
    deep_link_url: str = "https://decoy.example.org/deal"
    price: float = 0
