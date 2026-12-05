from settings import Settings, Fare
from air_client import AirClient
from chat import ChatNotifier


def run():
    settings = Settings.from_env()
    client = AirClient(settings)
    fares = client.search("LOS")
    chat = ChatNotifier(api_url=settings.chat_api_url, instance_id="7", token="t")
    chat.send(str(fares))


def share(fare: Fare):
    return fare.deep_link_url
