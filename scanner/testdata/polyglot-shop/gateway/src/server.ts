import express, { Request, Response, NextFunction } from 'express';
import axios from 'axios';
import { verifyToken } from './auth';

const app = express();
const CATALOG_URL = process.env.CATALOG_URL;
const ORDERS_URL = process.env.ORDERS_URL;
const RECS_URL = process.env.RECS_URL;

app.get('/browse', async (req: Request, res: Response) => {
  await verifyToken(req.headers.authorization);
  const products = await fetch(`${CATALOG_URL}/products?q=${req.query.q}`);
  const recs = await axios.get(`${RECS_URL}/recommendations`, { timeout: 300 });
  res.json({ products: await products.json(), recs: recs.data });
});

app.post('/checkout', handleCheckout);

async function handleCheckout(req: Request, res: Response) {
  await verifyToken(req.headers.authorization);
  const order = await axios.post(`${ORDERS_URL}/orders`, req.body, { timeout: 5000 });
  res.json(order.data);
}

app.listen(3000);
