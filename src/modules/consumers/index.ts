import { FastifyInstance, FastifyReply, FastifyRequest } from 'fastify';
import { dbClient } from '../../config/database/client';

export const ConsumerModule = async (app: FastifyInstance) => {
  app.get('/consumers', async (request: FastifyRequest, reply: FastifyReply) => {
    const consumers = await dbClient.consumer.findMany({
       include: {
          plugins: true
       }
    });
    return consumers;
  });

  app.post('/consumers', async (request: FastifyRequest, reply: FastifyReply) => {
    const { username, customId } = request.body as any;
    const consumer = await dbClient.consumer.create({
      data: { username, customId }
    });
    reply.status(201).send(consumer);
  });
};
