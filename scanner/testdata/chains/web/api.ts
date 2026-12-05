import axios from 'axios';

const api = axios.create({ baseURL: import.meta.env.VITE_PAYMENTS_URL, timeout: 4000 });

export async function pay(amount: number) {
  return api.post('/charges', { amount });
}
