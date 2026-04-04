import { FastifyRequest, FastifyReply } from 'fastify';
import { PluginInterface } from '../../core/plugin-engine';

export const authPlugin: PluginInterface = {
  name: 'auth',
  preHandler: async (request: FastifyRequest, reply: FastifyReply, config: any) => {
    const type = config.type || 'jwt';

    if (type === 'jwt') {
      try {
        await request.jwtVerify();
      } catch (err) {
        reply.status(401).send({ error: 'Unauthorized' });
      }
    } else if (type === 'api-key') {
      const apiKey = request.headers['x-api-key'];
      if (!apiKey || apiKey !== config.validKey) {
        reply.status(401).send({ error: 'Unauthorized' });
      }
    }
  }
};
