# Backup and restore

PostgreSQL is the source of truth. A full recovery also needs the document objects referenced by the restored database and, if retaining in-flight work, a consistent Redis persistence snapshot.

## Back up

1. For a coordinated restore point, pause application writes and polling and let the outbox settle. Record the backup timestamp and application commit. If you use managed point-in-time recovery, retain its recovery window alongside these logical exports.
2. Set the PostgreSQL client connection environment securely, including the host, database, user, TLS mode, and password file or secret. The commands assume PostgreSQL client tools compatible with the server.
3. Write a custom-format logical dump in a private backup directory.

```bash
umask 077
pg_dump --format=custom --file=jobpilot.pgcustom
pg_restore --list jobpilot.pgcustom
```

4. Back up the document bucket or record object version IDs at the recovery point. Keep the backup encrypted and limit access to operators who are authorized to read candidate information. Back up Redis persistence using your provider's consistent snapshot feature if retaining pending messages. [S3 Versioning](https://docs.aws.amazon.com/AmazonS3/latest/userguide/Versioning.html)

## Restore and validate

Restore into a freshly provisioned database with the expected application owner and a compatible PostgreSQL version. Keep the original production database available until the restore has been verified.

```bash
createdb jobpilot_restore
pg_restore --exit-on-error --no-owner --dbname=jobpilot_restore jobpilot.pgcustom
psql --dbname=jobpilot_restore --command 'SELECT version, dirty FROM schema_migrations;'
```

Compare counts and recent records for candidates, verified profile versions, jobs, resumes, applications, audit events, and notifications. Retrieve a sample PDF and its TeX counterpart from the restored bucket. Verify that the corresponding database storage keys and objects agree. Then start a test instance with email set to the console provider and check the signed-in workflow.

If Redis was recovered from a different point in time, inspect pending tasks, unpublished rows, and dead letters before enabling polling and real email. Replay only the specific missing workflows after checking their durable idempotency state. Rotate test credentials when moving the restored system into service.

The production integration test restores a custom-format backup to a separate PostgreSQL database and compares workflow record counts. [pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html) · [pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html)
