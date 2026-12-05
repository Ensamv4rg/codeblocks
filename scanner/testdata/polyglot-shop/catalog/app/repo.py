import psycopg2

conn = psycopg2.connect("postgresql://postgres@postgres/shop")


def query_products(q):
    cur = conn.cursor()
    cur.execute("SELECT id, name, price FROM products WHERE name ILIKE %s", (f"%{q}%",))
    rows = []
    for row in cur.fetchall():
        rows.append({"id": row[0], "name": row[1], "price": row[2]})
    return rows
