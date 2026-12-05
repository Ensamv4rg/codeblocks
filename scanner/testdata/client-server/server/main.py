from fastapi import FastAPI

app = FastAPI()


@app.get("/items/{item_id}")
def get_item(item_id: int):
    return {"id": item_id}


@app.post("/orders")
def create_order(order: dict):
    return order
