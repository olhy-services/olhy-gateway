import { FastifyRequest, FastifyReply } from 'fastify';
import { PluginInterface } from '../../core/plugin-engine';
import { redisClient } from '../../config/redis';

export const rateLimitPlugin: PluginInterface = {
  name: 'rate-limit',
  preHandler: async (request: FastifyRequest, reply: FastifyReply, config: any) => {
    const limit = config.limit || 100;
    const window = config.window || 60;

    // Rate limit by: API Key, User (if auth), then IP
    let key = request.ip;
    const apiKey = request.headers['x-api-key'];
    const user = (request as any).user;

    if (user && user.id) {
      key = `user:${user.id}`;
    } else if (apiKey) {
      key = `apikey:${apiKey}`;
    }

    const currentCount = await redisClient.incr(key);
    if (currentCount === 1) {
      await redisClient.expire(key, window);
    }

    if (currentCount > limit) {
      reply.status(429).send({ error: 'Too Many Requests' });
    }
  }
};
