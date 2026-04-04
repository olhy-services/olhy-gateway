import { FastifyInstance, FastifyReply, FastifyRequest } from 'fastify';
import { dbClient } from '../../config/database/client';
import { routingTable } from '../../core/proxy';

export const PluginModule = async (app: FastifyInstance) => {
  app.get('/plugins', async (request: FastifyRequest, reply: FastifyReply) => {
    const plugins = await dbClient.plugin.findMany({
       include: {
          service: true,
          route: true,
          consumer: true
       }
    });
    return plugins;
  });

  app.post('/plugins', async (request: FastifyRequest, reply: FastifyReply) => {
    const { name, config, enabled, serviceId, routeId, consumerId } = request.body as any;
    const plugin = await dbClient.plugin.create({
      data: { name, config: JSON.stringify(config), enabled, serviceId, routeId, consumerId }
    });
    await routingTable.refresh();
    reply.status(201).send(plugin);
  });
};
