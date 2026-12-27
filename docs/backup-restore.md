# Backup and restore

This applies to installs with `postgres.mode: cnpg`, where the chart runs the database as a
CloudNativePG Cluster. With `postgres.mode: external` the database is yours to back up.

Hadron keeps everything in PostgreSQL: projects, specs, tickets, logs and hashed API keys.
There is nothing else to back up.

## What you get

With backups on, CloudNativePG archives the write-ahead log continuously and takes a base
backup on a schedule, both to an S3-compatible bucket. Together they allow a restore to any
moment inside the retention window, not only to the time of a base backup.

## Two backup methods

`postgres.cnpg.backup.method` says how CloudNativePG reaches the bucket. It applies to backups
and to a restore.

| `method` | What does the work | Use it when |
|---|---|---|
| `barmanObjectStore` (the default) | The Barman Cloud support built into CloudNativePG. | The operator is 1.31 or older. CloudNativePG deprecated this in 1.26 and warns about it on every apply; 1.31 is the last release that has it. |
| `plugin` | The [Barman Cloud plugin](https://cloudnative-pg.io/plugin-barman-cloud/), a separate component installed beside the operator. It adds a sidecar container to each database pod. | The plugin is installed. Required before the operator is upgraded to 1.32. |

Both write the same archive: the same bucket, folder and file layout. A backup taken by one
can be restored by the other, and a running release can be moved from one to the other and
back without a new bucket or folder; see [Move a release to the plugin](#move-a-release-from-the-built-in-method-to-the-plugin).

Everything else on this page is the same for both, except where it says otherwise.

### Install the plugin (once per cluster)

The plugin is installed cluster-wide, by whoever runs the cluster, not by this chart. It needs:

- CloudNativePG 1.30 or later;
- [cert-manager](https://cert-manager.io/), which issues the certificates the operator and
  the plugin talk over;
- to be in the operator's namespace (normally `cnpg-system`).

```bash
# The operator's version: must be 1.30 or later.
kubectl -n cnpg-system get deploy cnpg-controller-manager \
  -o jsonpath='{.spec.template.spec.containers[*].image}{"\n"}'
# cert-manager is there.
kubectl get crd certificates.cert-manager.io

kubectl apply -f https://github.com/cloudnative-pg/plugin-barman-cloud/releases/download/v0.16.0/manifest.yaml
kubectl -n cnpg-system rollout status deploy/barman-cloud
```

That is the version this chart is tested with (plugin 0.16.0, CloudNativePG 1.31.0,
cert-manager 1.22.0). The plugin's
[installation page](https://cloudnative-pg.io/plugin-barman-cloud/docs/installation/) has the
current one and a Helm chart. Installing the plugin changes nothing for databases that do not
name it.

With `method: plugin` the chart refuses to install on a cluster that has CloudNativePG but
not the plugin, and says so.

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
         method: barmanObjectStore   # or plugin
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

`retentionPolicy` means the same with both methods: a restore can reach any moment in that
window, and base backups and WAL too old to be needed for that are deleted after the next
backup completes. `14d` with the daily schedule keeps two weeks of daily backups.

With `method: plugin` the chart creates an `ObjectStore` resource (`hadron-pg`, API group
`barmancloud.cnpg.io`) holding the bucket, the Secret reference and the retention policy, and
the Cluster names it under `spec.plugins`. With `barmanObjectStore` the same settings are in
the Cluster's `spec.backup`.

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

With `method: plugin` there is more to look at:

```bash
# The database pod has the plugin's sidecar: READY is 2/2.
kubectl -n hadron get pods -l cnpg.io/cluster=hadron-pg
# What the plugin sees in the bucket: the first recoverable moment and the last good backup.
kubectl -n hadron get objectstores.barmancloud.cnpg.io hadron-pg -o jsonpath='{.status}{"\n"}'
# WAL archiving and retention, as the sidecar logs them.
kubectl -n hadron logs hadron-pg-1 -c plugin-barman-cloud --tail=50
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
  # With method: plugin, add these three lines. Without them the Backup fails with
  # "cannot proceed with the backup as the cluster has no backup section".
  method: plugin
  pluginConfiguration:
    name: barman-cloud.cloudnative-pg.io
YAML
```

## Restore

A restore always creates a **new** database from the backup. CloudNativePG does not restore
over a running one. The folder a database writes its backups to is its `serverName`, which
defaults to the Cluster's name (`hadron-pg` for a release named `hadron`).

A restore reads the bucket with the method in `postgres.cnpg.backup.method`, whether or not
the restored database has backups on. Either method restores a backup taken by the other. With
`plugin`, the chart creates a second `ObjectStore`, `hadron-pg-recovery`, for the place it
reads from. It has no retention policy, so nothing is deleted through it.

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
  --set postgres.cnpg.backup.method=plugin \
  --set postgres.cnpg.recovery.enabled=true \
  --set postgres.cnpg.recovery.objectStore.destinationPath=s3://my-bucket/hadron \
  --set postgres.cnpg.recovery.objectStore.endpointURL=https://s3.example.com \
  --set postgres.cnpg.recovery.objectStore.existingSecret=hadron-backup \
  --set postgres.cnpg.recovery.objectStore.serverName=hadron-pg
```

Leave the `method` line out to restore with the built-in method. To restore to a moment
before a mistake, add `--set postgres.cnpg.recovery.targetTime=2026-01-31T12:00:00Z`.

Step by step, with the plugin:

1. The plugin is installed on the cluster the restore runs on (see above).
2. Create the namespace, and in it the backup Secret (the same keys as the source's) and the
   TLS Secret or issuer.
3. Run the `helm install` above. The chart creates the `hadron-pg-recovery` ObjectStore and a
   Cluster whose `bootstrap.recovery` reads from it; CloudNativePG runs a recovery Job
   (`hadron-pg-1-full-recovery`) that fetches the base backup and replays WAL, then starts the
   database; the migrate Job brings the schema to this release's; the API pods become ready.
   On a small database this takes about a minute.
4. Check it as below. If the recovery Job fails, its pod's logs say why: most often the
   Secret, the endpoint, or a `serverName` that is not the folder the source wrote to.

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
   `backup.objectStore.serverName`, for example `hadron-pg-2`. `backup.method` is the method
   for both the restore and the new backups.
3. Keep both values in your values file from then on. `recovery` is read only when the
   Cluster is first created, so leaving it set is harmless, and the next restore reads from
   `hadron-pg-2`.

Migrations run after the restore as on any install, so a backup taken on an older release
restores cleanly into a newer one.

## Move a release from the built-in method to the plugin

For a release that backs up with `method: barmanObjectStore` (or with no `method` set) and
must use the plugin, which is the case before CloudNativePG is upgraded to 1.32.

**What happens.** One `helm upgrade` changes the method. The chart creates the `ObjectStore`,
removes `spec.backup` from the Cluster, adds the plugin to `spec.plugins` and changes the
`ScheduledBackup` to `method: plugin`, all in the same release, which is the single change
the plugin's migration guide asks for. Then:

- **The archive is reused.** The plugin writes to the same bucket and the same folder
  (`serverName`, by default the Cluster's name). No new path, nothing to copy. Backups taken
  before the move stay restorable, by either method, and the plugin counts them: the
  `ObjectStore` reports the same first recoverable moment as before.
- **The database restarts once.** CloudNativePG recreates each database pod to add the
  plugin's sidecar. With `instances: 1` the database is away for that time (about 15 seconds
  on a test cluster): API requests that need it fail, the API pods report not ready and
  recover without restarting. With more instances it is a CloudNativePG rolling update:
  the standbys first, one at a time, the primary last (this was not tried here with more
  than one instance). `helm upgrade --wait` returns before the restart is over, so watch
  the Cluster.
- **WAL archiving has no gap.** WAL written while the pod restarts stays in the database's
  volume and is archived once the sidecar runs. A restore to the latest point, made after the
  move from a base backup taken before it, replays WAL archived by both methods.
- **No base backup is taken by the move.** `immediate` applies when the schedule is created,
  not when it changes. Take one by hand (step 5).

**Steps.**

1. Install the plugin on the cluster ([above](#install-the-plugin-once-per-cluster)) and
   check the operator is 1.30 or later. This alone changes nothing for the release.
2. Check the release is healthy before touching it: the last backup `completed`, and
   `ContinuousArchiving=True` ([Check that backups are running](#check-that-backups-are-running)).
   Note `firstRecoverabilityPoint`.
3. Pick a quiet moment, since the database restarts. Add one line to the values file and
   upgrade. Change nothing else in `backup`: the bucket, the Secret and `serverName` stay.

   ```yaml
   postgres:
     cnpg:
       backup:
         method: plugin
   ```

   ```bash
   helm upgrade hadron charts/hadron -n hadron -f my-values.yaml
   ```

4. Watch the database pod come back with the sidecar, and the Cluster return to healthy:

   ```bash
   kubectl -n hadron get pods -l cnpg.io/cluster=hadron-pg -w     # READY 2/2
   kubectl -n hadron get clusters.postgresql.cnpg.io hadron-pg    # Cluster in healthy state
   ```

5. Take a base backup through the plugin (the on-demand `Backup` above, with
   `method: plugin`) and wait for `completed`.
6. Verify:

   ```bash
   # The plugin is loaded, and spec.backup is gone.
   kubectl -n hadron get clusters.postgresql.cnpg.io hadron-pg \
     -o jsonpath='{.status.pluginStatus[*].name} {.status.pluginStatus[*].version}{"\n"}{.spec.backup}{"\n"}'
   # ContinuousArchiving=True and LastBackupSucceeded=True.
   kubectl -n hadron get clusters.postgresql.cnpg.io hadron-pg \
     -o jsonpath='{range .status.conditions[*]}{.type}={.status} {.message}{"\n"}{end}'
   # The first recoverable moment is still the one noted in step 2: the old backups count.
   kubectl -n hadron get objectstores.barmancloud.cnpg.io hadron-pg -o jsonpath='{.status}{"\n"}'
   # WAL is archived by the sidecar.
   kubectl -n hadron logs hadron-pg-1 -c plugin-barman-cloud | grep 'Archived WAL file' | tail -3
   ```

   Then do a restore drill
   ([Restore beside the running instance](#restore-beside-the-running-instance-a-drill-or-to-recover-a-few-records))
   with `method: plugin`: it is the only proof that the archive restores.
7. Update what refers to the old method: scripts that create a `Backup` need the three plugin
   lines, and alerts on the backup metrics need the plugin's names
   (`cnpg_collector_last_available_backup_timestamp` becomes
   `barman_cloud_cloudnative_pg_io_last_available_backup_timestamp`, and likewise for
   `last_failed_backup_timestamp` and `first_recoverability_point`).

**Going back.** Remove the `method` line (or set `barmanObjectStore`) and upgrade again. The
chart puts `spec.backup` back, removes the plugin from the Cluster and deletes the
`ObjectStore`; the database restarts once more, without the sidecar, and archives to the same
folder. Backups taken through the plugin stay restorable by the built-in method. This works
only while the operator still has the built-in method: on CloudNativePG 1.31 or older. After
an upgrade to 1.32 there is no going back short of downgrading the operator.

Uninstall the plugin from the cluster only when no Cluster names it.

**Order with the operator upgrade.** Plugin first, on CloudNativePG 1.30 or 1.31; move every
release that backs up; then upgrade the operator to 1.32. CloudNativePG says a cluster must
be moved to the plugin before the operator is upgraded to 1.32 or later.

Sources: the plugin's [migration guide](https://cloudnative-pg.io/plugin-barman-cloud/docs/migration/),
[usage](https://cloudnative-pg.io/plugin-barman-cloud/docs/usage/) and
[retention](https://cloudnative-pg.io/plugin-barman-cloud/docs/retention/) pages, and
CloudNativePG's [backup](https://cloudnative-pg.io/documentation/current/backup/) page.

## How this is tested

`charts/hadron/tests/install.sh` runs in CI on every pull request. On a kind cluster with a
MinIO pod as the object store it installs Hadron with backups on, waits for the scheduled
backup, writes a project and a ticket, takes an on-demand backup, installs a second release
from the backup in another namespace, and checks that the restored instance serves that
ticket to the original API key and writes its own backups to a new folder. It does this
twice: once with each method. For the plugin it installs cert-manager and the plugin on the
kind cluster first.

The move from the built-in method to the plugin is not in CI. It was run by hand on a kind
cluster (CloudNativePG 1.31.0, plugin 0.16.0) with one database instance: a release backing
up with the built-in method was upgraded to `method: plugin` with tickets written before the
base backup, after it and after the move; a restore through the plugin, from the base backup
taken before the move, returned all of them; and after going back to the built-in method a
restore by that method returned those and the tickets written since.
