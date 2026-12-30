# Local Docker Compose flow

Prerequisites: Docker Desktop / Docker Engine with Compose v2.

1. Create local env files from placeholders (never commit `.env`):
   ```bash
   cp .env.example .env
   cp backend/.env.example backend/.env
   cp chat/.env.example chat/.env
   ```
   Replace the `change-me-*` placeholders before starting: set a unique
   `JWT_SECRET_CURRENT` in root `.env`, and replace the default
   `ADMIN_PASSWORD` in `backend/.env` with a unique value. Compose injects the
   JWT secret into both backend and chat so token verification always matches;
   never commit the local `.env` files.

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

6. Optional observability stack (Prometheus + Grafana, profile `observability`):
   ```bash
   docker compose --profile observability up -d
   curl http://localhost:3000/metrics
   curl http://localhost:4000/metrics
   ```
   Prometheus: http://localhost:9090 (targets `backend:3000`, `chat:4000`).
   Grafana: http://localhost:3001 (dashboard `Prescripto — Observability`
   provisioned from `grafana/dashboard.json`; credentials from
   `GRAFANA_ADMIN_USER` / `GRAFANA_ADMIN_PASSWORD` in root `.env`).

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
- Backend and MongoDB published ports bind to `127.0.0.1` (loopback-only) by
  default. Change the mappings in `compose.yml` only if you intentionally need
  LAN access.
- Mongo runs as a single-node replica set (`rs0`) because booking uses
  multi-document transactions. `compose.yml` initializes it via healthcheck.
- Both backend and chat fail fast at boot if `JWT_SECRET` and
  `JWT_SECRET_CURRENT` differ; rotate both services together.
- The chat container indexes both manuals through
  `RAG_CORPUS_PATHS=/app/docs/USER_MANUAL.md,/app/docs/MANUAL_DE_USUARIO.md`.
  Compose mounts each manual individually as a read-only file; keep those
  mounts in sync when adding or renaming manuals. Compose's `environment`
  overrides `RAG_CORPUS_PATHS` from `chat/.env`.
- The stack starts without seed data. To create a doctor through the admin API:
  1. Set real Cloudinary credentials in `backend/.env`
     (`CLOUDINARY_NAME`, `CLOUDINARY_API_KEY`, `CLOUDINARY_SECRET_KEY`, and
     `CLOUDINARY_API_SECRET` with the same secret) and restart backend;
     `POST /api/admin/add-doctor` uploads the doctor image through Cloudinary.
     Copied placeholder values cannot create a doctor.
  2. Log in via `POST /api/admin/login` with `ADMIN_EMAIL` and the unique
     `ADMIN_PASSWORD` to obtain the admin `atoken`.
  3. Create an active speciality via `POST /api/specialities` (header
     `atoken`, body with `name` and `slug`); new specialities are active by
     default.
  4. Call `POST /api/admin/add-doctor` as multipart form data with the
     matching active `speciality` name and an `image` upload.
