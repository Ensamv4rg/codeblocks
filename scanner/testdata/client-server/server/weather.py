import os
import requests

WEATHER_API = os.environ.get("WEATHER_API_URL")


def today():
    return requests.get(f"{WEATHER_API}/today", timeout=3).json()
