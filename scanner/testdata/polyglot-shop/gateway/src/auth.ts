import Redis from 'ioredis';

const redis = new Redis(process.env.REDIS_URL);

export async function verifyToken(token: string | undefined): Promise<string> {
  if (!token) throw new Error('unauthorized');
  const session = await redis.get(`session:${token}`);
  if (!session) throw new Error('unauthorized');
  return session;
}
