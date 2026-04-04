import { pluginEngine } from '../core/plugin-engine';
import { rateLimitPlugin } from './rate-limit';
import { authPlugin } from './auth';
import { loggingPlugin } from './logging';
import { cachePlugin } from './cache';

export const registerPlugins = () => {
  pluginEngine.register(rateLimitPlugin);
  pluginEngine.register(authPlugin);
  pluginEngine.register(loggingPlugin);
  pluginEngine.register(cachePlugin);
};
