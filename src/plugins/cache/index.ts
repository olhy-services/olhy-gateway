import { FastifyRequest, FastifyReply } from 'fastify';
import { PluginInterface } from '../../core/plugin-engine';
import { redisClient } from '../../config/redis';

export const cachePlugin: PluginInterface = {
  name: 'cache',
  preHandler: async (request: FastifyRequest, reply: FastifyReply, config: any) => {
    if (request.method !== 'GET') return;

    const cacheKey = `cache:${request.url}`;
    const cached = await redisClient.get(cacheKey);

    if (cached) {
      const { body, headers, statusCode } = JSON.parse(cached);
      reply.status(statusCode).headers(headers).send(body);
    }
  },
  onSend: async (request: FastifyRequest, reply: FastifyReply, payload: any, config: any) => {
    if (request.method !== 'GET' || reply.statusCode !== 200) return payload;

    const cacheKey = `cache:${request.url}`;
    const ttl = config.ttl || 60;

    const cacheData = {
      body: payload,
      headers: reply.getHeaders(),
      statusCode: reply.statusCode
    };

    await redisClient.set(cacheKey, JSON.stringify(cacheData), 'EX', ttl);
    return payload;
  }
};
