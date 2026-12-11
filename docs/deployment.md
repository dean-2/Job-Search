# Production deployment

Run the three JobPilot containers with private connections to PostgreSQL 16, Redis 7, and an S3-compatible bucket. The production Compose file builds the same application images used in development. Only the frontend publishes a host port, bound to loopback for a TLS-terminating reverse proxy on the same host.

## Configure infrastructure

1. Create a PostgreSQL database and a dedicated JobPilot role with rights to create and migrate objects in its schema. Configure `DATABASE_URL` for certificate verification with `sslmode=verify-full`. Keep PostgreSQL on a private network and enable managed backups or point-in-time recovery. [PostgreSQL TLS support](https://www.postgresql.org/docs/16/libpq-ssl.html)
2. Provide Redis with Streams support, persistence, and a no-eviction policy. Use a private endpoint, TLS, and an ACL user appropriate for the app's stream commands. Set `REDIS_URL` to the provider's `rediss://` URL. [Redis TLS configuration](https://redis.io/docs/latest/operate/oss_and_stack/management/security/encryption/)
3. Provision a private general-purpose S3-compatible bucket. Give JobPilot read, write, and delete permissions for its document prefixes and permission to check the bucket. Set the endpoint and region, inject credentials from the platform's secret store, and enable encryption and versioning according to your retention policy. With Amazon S3, configure bucket public access blocks and object-level audit logging for this bucket. Storage, requests, and outbound transfer contribute to cost. [S3 security practices](https://docs.aws.amazon.com/AmazonS3/latest/userguide/security-best-practices.html) · [S3 pricing](https://aws.amazon.com/s3/pricing/)
4. Configure the model endpoint and both model tiers. Keep the internal bearer token and JWT signing secret distinct. Generate a bcrypt application password hash and place it in Compose environment files inside single quotes so that dollar signs remain literal.
5. For email, use SMTP with STARTTLS or Resend and keep provider credentials in the secret store. Candidates control whether email is enabled.

See the [environment example](../deploy/docker/.env.example) for the required variable names. The Go runtime uses the configured bucket at startup. Use a TLS endpoint for production storage. The LocalStack test overlay opts into cleartext on its disposable network.

## Start and verify

From the repository root, use an environment file with restricted read permissions or inject the variables from your deployment platform.

```bash
docker compose --env-file /secure/jobpilot.env -f deploy/docker/compose.production.yml up -d --build --wait
docker compose --env-file /secure/jobpilot.env -f deploy/docker/compose.production.yml ps
```

Point your TLS reverse proxy at the configured loopback frontend port. Forward Authorization headers and allow a 6 MiB request body and a response timeout of at least 140 seconds. Restrict access to the intended operator and avoid recording Authorization headers or request bodies in logs.

Confirm the frontend responds, sign in, and check application readiness and the operations view. Scrape the Go `/metrics` endpoint from a monitoring workload on the private application network. Check for outbox lag, dead letters, and failed source polls after initial startup.

The Compose integration test uses private PostgreSQL, Redis, and LocalStack services to exercise this topology. It verifies upload, extraction, matching, LaTeX compilation, application approval, notifications, and object storage. Run it with `python deploy/docker/verify_release.py --browser` after installing the frontend dependencies and Playwright's Chromium. The test uses loopback ports 5180, 8180, 8100, 5433, 6380, 4567, and 8026 and removes its own containers, volumes, and temporary credentials.

[Backup and restore](backup-restore.md)
