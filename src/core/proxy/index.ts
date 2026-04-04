import { FastifyInstance, FastifyReply, FastifyRequest } from "fastify";
import { dbClient } from "../../config/database/client";
import { pluginEngine } from "../plugin-engine";
import replyFrom from "@fastify/reply-from";

class RoutingTable {
  private routes: any[] = [];

  async refresh() {
    this.routes = await dbClient.route.findMany({
      include: {
        service: {
          include: {
            upstreams: true,
            plugins: true
          }
        },
        plugins: true
      }
    });
    this.routes.sort((a, b) => b.paths.length - a.paths.length);
  }

  match(url: string) {
    return this.routes.find(r => url.startsWith(r.paths));
  }
}

export const routingTable = new RoutingTable();

export const ProxyEngine = async (app: FastifyInstance) => {
  await app.register(replyFrom);
  await routingTable.refresh();

  app.addHook("onRequest", async (request, reply) => {
    const route = routingTable.match(request.url);
    if (!route) return;

    const service = route.service;
    const upstreams = service.upstreams;

    const pluginsConfig = [
        ...service.plugins.map((p: any) => ({ name: p.name, config: JSON.parse(p.config) })),
        ...route.plugins.map((p: any) => ({ name: p.name, config: JSON.parse(p.config) }))
    ];

    // 1. Hook onRequest
    await pluginEngine.executeHook("onRequest", request, reply, pluginsConfig);
    if (reply.sent) return;

    // 2. Hook preHandler
    await pluginEngine.executeHook("preHandler", request, reply, pluginsConfig);
    if (reply.sent) return;

    // 3. Resolve Upstream
    let upstreamUrl = `${service.protocol}://${service.host}:${service.port}${service.path || ""}`;
    if (upstreams.length > 0) {
        const upstream = upstreams[Math.floor(Math.random() * upstreams.length)];
        upstreamUrl = upstream.target;
    }

    const path = request.url.replace(route.paths, route.stripPath ? "" : route.paths);

    // 4. Forward Request
    return (reply as any).from(upstreamUrl + path, {
        retries: service.retries,
        timeout: service.readTimeout,
        onResponse: async (request: any, reply: any, res: any) => {
            // Hook onResponse
            await pluginEngine.executeHook("onResponse", request, reply, pluginsConfig);
            reply.send(res);
        }
    });
  });

  app.addHook("onSend", async (request, reply, payload) => {
    const route = routingTable.match(request.url);
    if (!route) return payload;

    const service = route.service;
    const pluginsConfig = [
        ...service.plugins.map((p: any) => ({ name: p.name, config: JSON.parse(p.config) })),
        ...route.plugins.map((p: any) => ({ name: p.name, config: JSON.parse(p.config) }))
    ];

    return await pluginEngine.executeHook("onSend", request, reply, pluginsConfig, payload);
  });
};
