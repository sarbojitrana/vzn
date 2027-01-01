# Nexus

Type:  service
Stack: 60+ ENDPOINTS, 16 TABLES, 9 SERVICES, 11 MIDDLEWARE, GO 1.25, PGX / NO ORM, REDIS, OPENSEARCH, CLERK, S3 / R2, NEW RELIC

A community-first social platform. Posts live inside communities you choose,
each governing itself with its own moderators, roles and report queue, and the
feed blends what's trending with the people you actually follow. Go + Echo API
and a Next.js client share Zod → ts-rest contracts across a Turborepo, so a
broken response shape fails at compile time instead of in production.
WebSocket chat carries presence and read receipts; OpenSearch handles
full-text with a Postgres ILIKE fallback for when the index isn't there; Asynq
workers send the mail.

## Links

Live: https://nexus-web-beta-five.vercel.app
Source: https://github.com/sarbojitrana/nexus
