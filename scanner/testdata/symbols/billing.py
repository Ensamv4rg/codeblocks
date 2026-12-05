import requests
from config import settings


class Billing:
    def charge(self, amount):
        return requests.post(settings.payments_url + "/charges", json={"amount": amount})

    def refund(self, charge_id):
        return requests.post(f"{settings.payments_url}/refunds/{charge_id}")

    def book(self, entry):
        return requests.post(settings.ledger_url + "/entries", json=entry)
