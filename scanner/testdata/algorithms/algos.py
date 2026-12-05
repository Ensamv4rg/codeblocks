def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)


def depth(node):
    if node is None:
        return 0
    return 1 + max(depth(node.left), depth(node.right))


def binary_search(xs, x):
    lo, hi = 0, len(xs)
    while lo < hi:
        mid = (lo + hi) // 2
        if xs[mid] < x:
            lo = mid + 1
        else:
            hi = mid
    return lo


def pairs(xs):
    out = []
    for a in xs:
        for b in xs:
            out.append((a, b))
    return out


def poll(queue_client):
    while True:
        queue_client.receive()


def fixed():
    total = 0
    for i in range(10):
        total += i
    return total


def factorial(n):
    if n <= 1:
        return 1
    return n * factorial(n - 1)
