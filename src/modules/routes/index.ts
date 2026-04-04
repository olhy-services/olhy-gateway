import { FastifyInstance, FastifyReply, FastifyRequest } from 'fastify';
import { dbClient } from '../../config/database/client';
import { routingTable } from '../../core/proxy';

export const RouteModule = async (app: FastifyInstance) => {
  app.get('/routes', async (request: FastifyRequest, reply: FastifyReply) => {
    const routes = await dbClient.route.findMany({
       include: {
          service: true,
          plugins: true
       }
    });
    return routes;
  });

  app.post('/routes', async (request: FastifyRequest, reply: FastifyReply) => {
    const { name, protocols, methods, hosts, paths, stripPath, preserveHost, serviceId } = request.body as any;
    const route = await dbClient.route.create({
      data: { name, protocols, methods, hosts, paths, stripPath, preserveHost, serviceId }
    });
    await routingTable.refresh();
    reply.status(201).send(route);
  });
};
