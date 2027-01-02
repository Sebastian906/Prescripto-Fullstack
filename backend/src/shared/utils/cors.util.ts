import type { CorsOptions } from '@nestjs/common/interfaces/external/cors-options.interface';

// Strict allowlist: CORS_ORIGINS preferred, else FRONTEND_URL + ADMIN_URL.
// Unknown browser origins get no ACAO header (blocked).
export function resolveCorsAllowlist(
  env: NodeJS.ProcessEnv = process.env,
): string[] {
  const rawList = env.CORS_ORIGINS
    ? env.CORS_ORIGINS.split(',')
    : ([env.FRONTEND_URL, env.ADMIN_URL].filter(Boolean) as string[]);
  return rawList.map((o) => o.trim()).filter(Boolean);
}

export function buildCorsOptions(
  env: NodeJS.ProcessEnv = process.env,
): CorsOptions {
  const allowlist = resolveCorsAllowlist(env);
  return {
    origin: (
      origin: string | undefined,
      cb: (err: Error | null, ok?: boolean) => void,
    ) => {
      if (!origin) return cb(null, true); // curl / healthchecks / non-browser
      return cb(null, allowlist.includes(origin));
    },
    methods: ['GET', 'POST', 'PATCH', 'PUT', 'DELETE', 'OPTIONS'],
    allowedHeaders: [
      'Content-Type',
      'Authorization',
      'token',
      'atoken',
      'dtoken',
      'stripe-signature',
    ],
    exposedHeaders: ['X-Request-Id', 'Retry-After'],
  };
}
