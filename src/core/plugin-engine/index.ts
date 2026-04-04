import { FastifyRequest, FastifyReply } from 'fastify';

export interface PluginInterface {
  name: string;
  onRequest?: (request: FastifyRequest, reply: FastifyReply, config: any) => Promise<void>;
  preHandler?: (request: FastifyRequest, reply: FastifyReply, config: any) => Promise<void>;
  onSend?: (request: FastifyRequest, reply: FastifyReply, payload: any, config: any) => Promise<any>;
  onResponse?: (request: FastifyRequest, reply: FastifyReply, config: any) => Promise<void>;
  onError?: (request: FastifyRequest, reply: FastifyReply, error: any, config: any) => Promise<void>;
}

class PluginEngine {
  private plugins: Map<string, PluginInterface> = new Map();

  register(plugin: PluginInterface) {
    this.plugins.set(plugin.name, plugin);
  }

  getPlugin(name: string) {
    return this.plugins.get(name);
  }

  async executeHook(hook: keyof PluginInterface, request: FastifyRequest, reply: FastifyReply, pluginsConfig: { name: string, config: any }[], extra?: any) {
    for (const pluginConfig of pluginsConfig) {
      const plugin = this.plugins.get(pluginConfig.name);
      if (plugin && plugin[hook]) {
        try {
          const hookFunction = plugin[hook] as Function;
          if (hook === 'onSend') {
            const newPayload = await hookFunction(request, reply, extra, pluginConfig.config);
            extra = newPayload !== undefined ? newPayload : extra;
          } else {
            await hookFunction(request, reply, pluginConfig.config);
          }
          if (reply.sent && hook !== 'onSend' && hook !== 'onResponse') return;
        } catch (err) {
          request.log.error(`Error executing plugin ${pluginConfig.name} on hook ${hook}: ${err}`);
          if (plugin.onError) {
             await plugin.onError(request, reply, err, pluginConfig.config);
          }
        }
      }
    }
    return extra;
  }
}

export const pluginEngine = new PluginEngine();
