# Local Docker Compose flow

Prerequisites: Docker Desktop / Docker Engine with Compose v2.

1. Create local env files from placeholders (never commit `.env`):
   ```bash
   cp .env.example .env
   cp backend/.env.example backend/.env
   cp chat/.env.example chat/.env
   ```
   Set `JWT_SECRET_CURRENT` in root `.env`; Compose injects it into both
   backend and chat so token verification always matches.

2. Build images (pnpm-only builds; Vite URLs come from root `.env`):
   ```bash
   docker compose build
   ```

3. Start all five services:
   ```bash
   docker compose up -d
   ```

4. Wait until every service reports `healthy`:
   ```bash
   docker compose ps
   ```

5. Check health endpoints:
   ```bash
   curl http://localhost:3000/api/health
   curl http://localhost:4000/health
   curl http://localhost:5173/healthz
   curl http://localhost:5174/healthz
   ```

| Service  | URL                     |
|----------|-------------------------|
| Backend  | http://localhost:3000   |
| Chat     | http://localhost:4000   |
| Frontend | http://localhost:5173   |
| Admin    | http://localhost:5174   |
| Mongo    | localhost:27017         |

Useful commands:
- Logs: `docker compose logs -f backend chat`
- Stop without deleting data: `docker compose stop`
- Restart: `docker compose start` (or `docker compose up -d`)
- Remove containers but keep the named Mongo volume: `docker compose down`
- Do **not** run `docker compose down -v` unless you want to erase local data.

Notes:
- Mongo runs as a single-node replica set (`rs0`) because booking uses
  multi-document transactions. `compose.yml` initializes it via healthcheck.
- `backend/src/main.ts` fails fast if `JWT_SECRET` and `JWT_SECRET_CURRENT`
  differ; rotate both services together.
- The stack starts without seed data. Create a speciality/doctor via the admin
  API or seed locally before testing booking.
