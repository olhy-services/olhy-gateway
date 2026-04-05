import fastify from "fastify";
import cors from "@fastify/cors";
import helmet from "@fastify/helmet";
import compress from "@fastify/compress";
import underPressure from "@fastify/under-pressure";
import metrics from "fastify-metrics";
import { join } from "path";
import fastifyStatic from "@fastify/static";
import fastifySwagger from "@fastify/swagger";
import fastifySwaggerUi from "@fastify/swagger-ui";
import fastifyJwt from "@fastify/jwt";

import { ProxyEngine } from "./core/proxy";
import { registerPlugins } from "./plugins";
import { ServiceModule } from "./modules/services";
import { RouteModule } from "./modules/routes";
import { PluginModule } from "./modules/plugins";
import { ConsumerModule } from "./modules/consumers";

const app = fastify({
  logger: {
    transport: {
      target: 'pino-pretty',
      options: {
        colorize: true
      }
    }
  },
  requestIdHeader: 'x-request-id',
  disableRequestLogging: true,
});

// Register JWT
app.register(fastifyJwt, {
  secret: process.env.JWT_SECRET || 'supersecret'
});

// Register Plugins in Engine
registerPlugins();

// Security & Performance
app.register(helmet, { contentSecurityPolicy: false });
app.register(cors, { origin: true });
app.register(compress);
app.register(underPressure, {
  exposeStatusRoute: '/health',
});

// Metrics
app.register(metrics, { endpoint: '/metrics' });

// Documentation
app.register(fastifySwagger, {
  swagger: {
    info: {
      title: 'Modern API Gateway Documentation',
      description: 'Dynamic API Gateway with Plugin Engine',
      version: '1.0.0',
    },
  },
});
app.register(fastifySwaggerUi, { routePrefix: '/docs' });

// Static Content
app.register(fastifyStatic, {
  root: join(__dirname, "public"),
  prefix: "/static",
});

// Admin API
app.register(ServiceModule, { prefix: '/services' });
app.register(RouteModule, { prefix: '/routes' });
app.register(PluginModule, { prefix: '/plugins' });
app.register(ConsumerModule, { prefix: '/consumers' });

// Proxy Engine
app.register(ProxyEngine);

app.setErrorHandler((error: any, request, reply) => {
  app.log.error(error);
  reply.status(error.statusCode || 500).send({
    ok: false,
    message: error.message,
    error: error.name
  });
});

export default app;
