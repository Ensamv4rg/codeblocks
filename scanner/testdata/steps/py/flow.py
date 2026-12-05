import requests


def get_token():
    return requests.post("https://auth.example.com/token", timeout=3).json()["token"]


def quote(order, token):
    return requests.get("https://pricing.example.com/quote", headers={"t": token}, timeout=3).json()


def check_fraud(order):
    return requests.post("https://fraud.example.com/check", json=order, timeout=3)


def charge(token, amount):
    return requests.post("https://pay.example.com/charge", json={"t": token, "a": amount}, timeout=3)


def notify(order_id):
    return requests.post("https://notify.example.com/send", json={"id": order_id}, timeout=3)


def checkout(order):
    token = get_token()
    q = quote(order, token)
    total = q["total"]
    if total > 100:
        check_fraud(order)
    receipt = charge(token, total)
    notify(order["id"])
    return receipt
