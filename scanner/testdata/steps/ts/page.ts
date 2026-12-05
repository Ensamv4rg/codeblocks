async function getUser(id: string) { return fetch(`https://users.example.com/u/${id}`); }
async function getOrders(id: string) { return fetch(`https://orders.example.com/o/${id}`); }
async function save(a: unknown, b: unknown) { return fetch('https://store.example.com/save', { method: 'POST' }); }

export async function load(id: string) {
  const [user, orders] = await Promise.all([getUser(id), getOrders(id)]);
  await save(user, orders);
}
