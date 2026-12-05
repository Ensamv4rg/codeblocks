def score(item, q):
    return sum(1 for word in q.split() if word in item["name"])


def rank_results(items, q):
    scored = [(score(item, q), item) for item in items]
    return [item for _, item in sorted(scored, key=lambda s: s[0], reverse=True)]


def find_price_bucket(buckets, price, lo, hi):
    if lo >= hi:
        return lo
    mid = (lo + hi) // 2
    if buckets[mid] < price:
        return find_price_bucket(buckets, price, mid + 1, hi)
    return find_price_bucket(buckets, price, lo, mid)
