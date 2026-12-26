# Backup and restore

This applies to installs with `postgres.mode: cnpg`, where the chart runs the database as a
CloudNativePG Cluster. With `postgres.mode: external` the database is yours to back up.

Hadron keeps everything in PostgreSQL: projects, specs, tickets, logs and hashed API keys.
There is nothing else to back up.

## What you get

With backups on, CloudNativePG archives the write-ahead log continuously and takes a base
backup on a schedule, both to an S3-compatible bucket. Together they allow a restore to any
moment inside the retention window, not only to the time of a base backup.

## Turn backups on

1. Create a bucket, and an access key that can read and write it.
2. Put the key in a Secret in the release namespace. Do not put it in a values file.

   ```bash
   kubectl -n hadron create secret generic hadron-backup \
     --from-literal=access-key-id='...' \
     --from-literal=secret-access-key='...'
   ```

3. Set these values and upgrade the release:

   ```yaml
   postgres:
     cnpg:
       backup:
         enabled: true
         schedule: "0 0 2 * * *"     # six fields, seconds first: 02:00 daily
         retentionPolicy: 30d
         objectStore:
           destinationPath: s3://my-bucket/hadron
           endpointURL: https://s3.example.com   # omit for AWS S3
           existingSecret: hadron-backup
   ```

   If the endpoint's certificate is signed by a private CA, put the CA certificate in a Secret
   and name it in `objectStore.endpointCA`.

The first base backup is taken as soon as the schedule exists.

## Check that backups are running

```bash
# Base backups: each should reach phase "completed".
kubectl -n hadron get backups.postgresql.cnpg.io

# WAL archiving: ContinuousArchiving should be True.
kubectl -n hadron get clusters.postgresql.cnpg.io hadron-pg \
  -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.message}{"\n"}{end}'

# The first moment a restore can reach.
kubectl -n hadron get clusters.postgresql.cnpg.io hadron-pg -o jsonpath='{.status.firstRecoverabilityPoint}'
```

Take a backup on demand, for example before an upgrade:

```bash
kubectl -n hadron apply -f - <<'YAML'
apiVersion: postgresql.cnpg.io/v1
kind: Backup
metadata:
  name: before-upgrade
spec:
  cluster:
    name: hadron-pg
YAML
```

## Restore

A restore always creates a **new** database from the backup. CloudNativePG does not restore
over a running one. The folder a database writes its backups to is its `serverName`, which
defaults to the Cluster's name (`hadron-pg` for a release named `hadron`).

Two rules:

- `recovery.objectStore.serverName` names the folder to read **from**.
- If the restored database also has backups on, `backup.objectStore.serverName` must be a
  **different** folder. The chart refuses to render otherwise, because the restored database
  would overwrite the backup it came from.

### Restore beside the running instance (a drill, or to recover a few records)

Install a second release in another namespace. It does not touch the original.

```bash
kubectl create namespace hadron-restore
# Copy the backup Secret and create a TLS Secret (or use an issuer) in that namespace first.

helm install hadron charts/hadron -n hadron-restore \
  -f my-values.yaml \
  --set ingress.host=hadron-restore.example.com \
  --set postgres.cnpg.backup.enabled=false \
  --set postgres.cnpg.recovery.enabled=true \
  --set postgres.cnpg.recovery.objectStore.destinationPath=s3://my-bucket/hadron \
  --set postgres.cnpg.recovery.objectStore.endpointURL=https://s3.example.com \
  --set postgres.cnpg.recovery.objectStore.existingSecret=hadron-backup \
  --set postgres.cnpg.recovery.objectStore.serverName=hadron-pg
```

To restore to a moment before a mistake, add
`--set postgres.cnpg.recovery.targetTime=2026-01-31T12:00:00Z`.

Verify it, then remove it:

```bash
kubectl -n hadron-restore get clusters.postgresql.cnpg.io,pods
curl -s https://hadron-restore.example.com/ready
curl -s https://hadron-restore.example.com/api/v1/projects | jq '.data.items | length'
# Existing API keys work against the restored instance: they are stored (hashed) in the database.

helm uninstall hadron -n hadron-restore && kubectl delete namespace hadron-restore
```

### Replace a lost database

When the original database is gone (or must be discarded):

1. Uninstall the release and delete the old Cluster's volumes if any remain. Keep the bucket.
2. Install again with `recovery` as above, and with `backup` on and a **new**
   `backup.objectStore.serverName`, for example `hadron-pg-2`.
3. Keep both values in your values file from then on. `recovery` is read only when the
   Cluster is first created, so leaving it set is harmless, and the next restore reads from
   `hadron-pg-2`.

Migrations run after the restore as on any install, so a backup taken on an older release
restores cleanly into a newer one.

## How this is tested

`charts/hadron/tests/install.sh` runs in CI on every pull request. On a kind cluster with a
MinIO pod as the object store it installs Hadron with backups on, waits for the scheduled
backup, writes a project and a ticket, takes an on-demand backup, installs a second release
from the backup in another namespace, and checks that the restored instance serves that
ticket to the original API key and writes its own backups to a new folder.
