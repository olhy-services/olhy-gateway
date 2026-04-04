import { FastifyInstance, FastifyReply, FastifyRequest } from 'fastify';
import { dbClient } from '../../config/database/client';
import { routingTable } from '../../core/proxy';

export const ServiceModule = async (app: FastifyInstance) => {
  app.get('/services', async (request, reply) => {
    return await dbClient.service.findMany({
      include: { routes: true, upstreams: true, plugins: true }
    });
  });

  app.post('/services', async (request, reply) => {
    const { name, protocol, host, port, path } = request.body as any;
    const service = await dbClient.service.create({
      data: { name, protocol, host, port, path }
    });
    // Refresh routing table in memory
    await routingTable.refresh();
    reply.status(201).send(service);
  });
};
