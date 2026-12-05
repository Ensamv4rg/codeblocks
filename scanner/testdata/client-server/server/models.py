from pydantic import BaseModel


class LineItem(BaseModel):
    sku: str
    qty: int
    price: float


class Order(BaseModel):
    id: int
    customer: str
    items: list[LineItem]
    total: float = 0
