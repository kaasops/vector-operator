# Aggregator persistence

The `persistence` feature gives the Vector aggregator durable storage for its `data_dir`, backed by a persistent volume per replica, so that disk buffered events survive a pod restart or reschedule. When it is enabled the operator renders the aggregator as a StatefulSet instead of the default Deployment.

Persistence provides the durable storage only. It does not turn on disk buffering: configure a disk buffer on each sink that needs it. See [Enabling disk buffering](#enabling-disk-buffering) below.

> ⚠️ **Availability Note:** Only `VectorAggregator` and `ClusterVectorAggregator` support `spec.persistence`. The `Vector` agent does not.

## Enabling disk buffering

Persistence gives the aggregator a durable `data_dir`, but it does not enable disk buffering. The operator never sets a `buffer` on a sink, so what gets buffered, and whether it survives a restart, is entirely down to your sink configuration.

For data to survive a restart, the sink must use a disk buffer. Set `buffer.type = disk` on the sinks whose data you need to keep:

```yaml
sinks:
  my_sink:
    type: ...
    buffer:
      type: disk
      max_size: 1073741824 # bytes, 1Gi. Vector requires at least 268435488 bytes, a little over 256Mi.
```

Without a disk buffer a sink buffers in memory, and `persistence` does not protect those events: they are lost if the pod stops before they are delivered. Events in a disk buffer are written to the `data_dir` and recovered when the pod comes back. Vector syncs a disk buffer to the volume periodically, not after each event, so a crash can lose the most recent events.

## Why a StatefulSet

Vector's disk buffer lives under the global `data_dir`, and its whole purpose is surviving restarts. That requires the data directory to be persistent and stable per replica, so a restarted replica reclaims its own buffer rather than a foreign or empty one. A Deployment backed by a node local hostPath cannot provide that, so the operator uses a StatefulSet with `volumeClaimTemplates`, which gives each replica a stable volume that reattaches to the same ordinal across restarts. This mirrors the Aggregator role in the official Vector Helm chart.

When `persistence` is not enabled the aggregator stays a Deployment and nothing changes, so existing aggregators are unaffected.

## Hierarchy

```yaml
spec:
  persistence:
    enabled: <boolean>
    size: <quantity>
    storageClassName: <string>
    accessModes: <array>
    retentionPolicy: <object>
    volumeClaimTemplates: <array>
```

## Configuration Example

```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: VectorAggregator
metadata:
  name: vector-aggregator
  namespace: logging
spec:
  persistence:
    enabled: true
    size: 10Gi
    storageClassName: gp3
```

## Fields

| Field | Default | Description |
| --- | --- | --- |
| `enabled` | `false` | Switches the workload to a StatefulSet with a persistent volume per replica. Does not enable disk buffering on its own, see Enabling disk buffering above. |
| `size` | `10Gi` | Requested size of the volume for each replica. |
| `storageClassName` | cluster default | StorageClass for the volume. |
| `accessModes` | `["ReadWriteOnce"]` | Access modes for the volume. Each replica gets its own volume, so ReadWriteOnce is enough. |
| `retentionPolicy` | `Retain` / `Retain` | Whether the volumes are kept or deleted when replicas are scaled down or the StatefulSet is deleted. Defaults to retaining them so buffered data can be replayed: events left on the volume of a removed replica can be sent once a replica with the same ordinal runs again, as long as the sink still uses a disk buffer and the pipeline and the sink keep their names. |
| `volumeClaimTemplates` | none | Escape hatch for full control over the persistent volume claims. When set, `size`, `storageClassName` and `accessModes` are ignored, so each template needs its own `accessModes` and storage request. One claim must be named `data`: without it the operator logs an error and does not create or update the StatefulSet. The `data` claim is mounted at `/vector-data-dir`, the Vector `data_dir`. A `spec.volumeMounts` entry named `data` replaces this mount, so give it the same path. A claim other than `data` that you mount through `spec.volumeMounts` also needs a volume with the same name in `spec.volumes`, for example an `emptyDir`, or, with config checks on, Kubernetes rejects the config check pod. The StatefulSet uses the claim instead of that volume. |

When persistence is enabled the operator also creates a headless governing service named `<name>-aggregator-headless`, which the StatefulSet uses for stable per replica DNS.

## Deployment versus StatefulSet

The operator selects the workload from the spec:

- `persistence.enabled: true`, or a non empty `persistence.volumeClaimTemplates`, renders a StatefulSet.
- Anything else renders the existing Deployment.

Turning persistence on for an existing aggregator is a recreate operation, because Kubernetes cannot convert a Deployment to a StatefulSet in place. The operator creates the StatefulSet and then deletes the Deployment in the same reconcile, without waiting for the new pods to become ready. Events left in disk buffers of the Deployment are not moved to the new volumes. Plan for an interruption when you enable persistence on an aggregator that already exists.

Turning persistence off works the other way round: the operator creates the Deployment, then deletes the StatefulSet and the headless service. With the default retention policy the volumes are kept. The Deployment does not mount them, so events left in their disk buffers are not read while persistence is off.

In both directions the new workload starts with one replica if `spec.replicas` is not set or autoscaling is on.

## Sizing

Vector force exits when it cannot write to a disk buffer, for example when the volume is full, and recovers the on disk buffer on restart. Size the volume for the sum of the maximum sizes of all disk buffers configured on the aggregator's sinks, with headroom, and monitor free space on the volume.

## Resizing volumes

The operator does not resize persistent volumes. The `size` and `storageClassName` of a StatefulSet's `volumeClaimTemplates` are immutable, so once the StatefulSet exists Kubernetes rejects changes to them. If you edit `persistence.size`, `persistence.storageClassName` or `persistence.accessModes` on an existing aggregator, the operator keeps the live volume claim templates, since applying the change would require recreating the aggregator. Without custom templates, a changed `size` is logged as a change to immutable fields that cannot be applied in place, so watch the operator logs when you change it. A changed `storageClassName` or `accessModes` is not logged. Edits to `persistence.volumeClaimTemplates` are not applied either. Only a changed number of templates, or a changed name or size of a template, is logged, and templates are compared by their position in the list.

If you need a larger volume you have two options, both manual:

- **Grow in place.** If the StorageClass has `allowVolumeExpansion: true` and its driver supports volume expansion, patch each existing PVC's `spec.resources.requests.storage` directly. The volume claim template only governs volumes created for new replicas, so growing the existing PVCs does not conflict with the immutable template, and PVCs created later still get the old size. With a CSI driver that supports online expansion the filesystem grows without a restart. Otherwise follow the expansion procedure of the driver.
- **Recreate.** First check `persistence.retentionPolicy.whenDeleted`. With `Delete`, deleting the aggregator also deletes its PVCs and the events buffered on them. With `Retain`, the default, the PVCs stay, and a StatefulSet with the same name reuses them as they are: the new size applies only to PVCs it creates, so grow the kept PVCs in place if they need it. Then delete the aggregator, wait until its StatefulSet is gone, and create the aggregator again with the new size. Before you delete a PVC yourself, check the reclaim policy of its PersistentVolume: with `Delete`, the volume is deleted too.

Shrinking a volume and changing the StorageClass are not supported by Kubernetes for an existing StatefulSet.
