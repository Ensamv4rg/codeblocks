import json
import redis
from fastapi import FastAPI

from app.repo import query_products
from app.search import rank_results

app = FastAPI()
cache = redis.Redis(host="redis")


@app.get("/products")
def get_products(q: str = ""):
    try:
        cached = cache.get(f"products:{q}")
        if cached:
            return json.loads(cached)
    except redis.RedisError:
        pass  # cache is optional
    items = query_products(q)
    return rank_results(items, q)


@app.get("/products/{product_id}")
def get_product(product_id: int):
    return query_products(str(product_id))[0]
