from fastapi import FastAPI

from models import LineItem, Order

app = FastAPI()


def price(order: Order) -> float:
    return sum(i.price * i.qty for i in order.items)


@app.post("/checkout")
def checkout(order: Order):
    order.total = price(order)
    return {"id": order.id, "total": order.total}


def receipt(order: Order):
    return f"{order.customer}: {order.total}"
