# CodeMetrics

Type:  service
Stack: 15+ ENDPOINTS, GO / ECHO, JWT + OAUTH, RECHARTS, GMAIL SMTP

Competitive-programming stats with head-to-head leaderboards. JWT auth with
Google OAuth, bcrypt hashing and token-based password reset over a normalised
Postgres schema; a rate-limited Codeforces client with Postgres-backed caching
aggregates acceptance rate, problems solved and rating history. Auth routes
get stricter per-IP limits than the rest of the API.

## Links

Live: https://codemetrics-rosy.vercel.app
API: https://github.com/sarbojitrana/CodeMetrics_Backend
Client: https://github.com/sarbojitrana/CodeMetrics_Frontend
