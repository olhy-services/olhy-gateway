import { FastifyRequest, FastifyReply } from 'fastify';
import { PluginInterface } from '../../core/plugin-engine';

export const loggingPlugin: PluginInterface = {
  name: 'logging',
  onRequest: async (request: FastifyRequest) => {
    (request as any).startTime = Date.now();
  },
  onResponse: async (request: FastifyRequest, reply: FastifyReply) => {
    const latency = Date.now() - ((request as any).startTime || Date.now());
    request.log.info({
      method: request.method,
      url: request.url,
      statusCode: reply.statusCode,
      latency: `${latency}ms`
    }, 'Request processed');
  }
};
