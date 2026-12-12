# Config optimization

With many namespaced VectorPipelines the generated agent config contains one `kubernetes_logs` source per pipeline source. Inside vector every `kubernetes_logs` source runs its own kube-apiserver clients: three watch streams (Pods, Namespaces, Nodes) and its own pod metadata cache, plus a separate log file scanner. With N pipelines every agent pod keeps 3×N watch connections and N copies of the node's pod metadata. On large clusters this dominates kube-apiserver traffic and agent memory.

Sources optimization collapses such sources into one. It is a controller-level
feature flag (off by default):

```yaml
# helm values
args:
  - "-enable-config-optimization"
```

A particular Vector CR can be opted out (e.g. for a staged rollout or an agent
image too old to compile the generated routing):

```yaml
metadata:
  annotations:
    vector-operator.kaasops.io/config-optimization: disabled
```

A single pipeline can be excluded with the same annotation on the
(Cluster)VectorPipeline; its source stays standalone while the rest of the group
is still collapsed (see [Backpressure isolation](#backpressure-isolation)):

```yaml
metadata:
  annotations:
    vector-operator.kaasops.io/config-optimization: disabled
```

## What it does

Sources which differ **only in the watched namespace** (same type, label/field selectors and other options — the form generated for namespaced VectorPipelines) are grouped, and every group is replaced with:

- a single `kubernetes_logs` source watching the union of the namespaces (`kubernetes.io/metadata.name in (ns1,ns2,...)`);
- route transforms which split the stream back per namespace, so every pipeline receives exactly the events it received before. For large groups the routing is two-level (a remap computes an md5-based bucket of the namespace, a first-level route selects the bucket, a second-level route selects the namespace) to keep the number of conditions evaluated per event near `2*sqrt(N)` instead of `N`.

Inputs of pipeline transforms and sinks are rewired automatically. Sources with unique settings (for example a custom `extra_label_selector`) are left untouched. Groups larger than 1000 namespaces are split to keep the generated namespace selector short.

An event matching several pipelines is still delivered to all of them. The log file of such a pod is now read from disk once instead of once per pipeline.

## Effect

Measured on a 1000-pipeline single-node cluster (vector 0.48): watch requests to the kube-apiserver drop by three orders of magnitude (the periodic reconnect waves of thousands of watch streams disappear), agent memory drops ~20×, agent CPU and delivery throughput stay at parity under nominal load.

## Requirements and notes

- Namespace selection relies on the `kubernetes.io/metadata.name` label, which is set automatically on every namespace since Kubernetes 1.21.
- The optimized source names are derived from a hash of the group settings and do not depend on the namespace list: pipelines can be added and removed without renaming the source, so vector file checkpoints survive such changes. There are two exceptions. A group of one source is not collapsed, so the source is renamed when its group grows from one source to two or shrinks back to one. A group of more than 1000 namespaces is split into parts in namespace name order, so crossing 1000 renames all its sources, and adding or removing a namespace can move another namespace to a neighboring part. Such a rename makes vector re-read the retained logs of the affected namespaces once; checkpoint migration does not cover it.
- **Enabling (or disabling) the optimization on a running cluster renames the sources, so vector re-reads the log files currently retained on the nodes: expect a one-time redelivery of recent logs** — unless checkpoint migration is enabled, see below.
- Vector logs a warning about unconsumed `<router>._unmatched` outputs of the generated route transforms; it is harmless — events not matching any pipeline namespace are dropped there.

## Backpressure isolation

In vector a source emits events only as fast as the slowest sink that applies backpressure (the default `buffer.when_full: block`). Without optimization each pipeline has its own source, so a stuck sink (an unavailable destination retrying forever) backpressures only its own pipeline. After collapsing, the pipelines of a signature group share one source, so a single stuck sink backpressures that shared source and stalls every pipeline of the group (head-of-line blocking). Pipelines in other groups and standalone sources are unaffected.

This is an inherent trade-off of a shared source: the savings come from collapsing the per-pipeline watchers and readers, while in vector backpressure isolation only comes from a non-blocking buffer. Options, cheapest first:

- Set `buffer.when_full: drop_newest` on the unreliable sink. When its buffer is full, the sink drops new events instead of waiting. This breaks the backpressure back to the shared source, keeps the optimization's savings, and affects only that sink.
- Exclude the pipeline from optimization with the per-pipeline annotation above. It keeps its own source (and thus its own backpressure domain) at the cost of that source's watch. If another, non-excluded pipeline shares the excluded pipeline's namespace, that namespace is then watched by both the dedicated and the collapsed source, and its pod logs are read twice. Toggling this annotation renames that pipeline's source when it leaves or joins a collapsed source, so its retained logs are re-read once (a bounded one-time redelivery). Unlike the whole-agent mode switch this is a live config reload, not covered by checkpoint migration even when `--enable-checkpoint-migration` is on (see below). The re-read is scoped to the toggled pipeline's namespace, unless the change renames other sources of the group as described above (one source left, or a group of more than 1000 namespaces split differently); the rest of the group keeps flowing.

The chart ships an optional `PrometheusRule` (`prometheusRule.enabled`, off by default) with two alerts: `VectorOptimizedSourceStalled` (all collapsed sources of an agent pod stopped emitting after they had been flowing; a stalled group does not fire it while another collapsed source on the same pod still flows) and `VectorSinkFailing`, which names the offending sink (`component_id`) when an HTTP-based sink fails most of its requests, counting both transport failures (connection refused, DNS, TLS, timeout) and 5xx/429 responses. The rule does not filter by component kind, so check that `component_id` is a sink before changing its buffer. A sink that hangs without erroring, or a non-HTTP sink, is caught only by the first alert (throughput collapse); then check which sink destination is unreachable. The `component_id` is `<namespace>-<pipeline>-<sinkKey>` (`<pipeline>-<sinkKey>` for a ClusterVectorPipeline); the parts are dash-joined and not uniquely splittable, so to map it to the exact pipeline (e.g. to apply the opt-out annotation), compare it with the namespaces, names and sink keys of the pipelines. Both alerts need the agent to expose `vector_*` metrics: set `spec.agent.internalMetrics: true` on the Vector CR (off by default) so it runs an `internal_metrics` source feeding a `prometheus_exporter` sink that the operator's agent PodMonitor scrapes. Without it the alerts have no data. If a pipeline already has a `prometheus_exporter` sink, the operator adds neither, and the alerts have data only if that sink exposes the internal metrics on port 9598.

When a failing HTTP sink stalls every collapsed source of a pod, both alerts fire; to page once, inhibit the symptom under the cause in Alertmanager:

```yaml
inhibit_rules:
  - source_matchers: [alertname="VectorSinkFailing"]
    target_matchers: [alertname="VectorOptimizedSourceStalled"]
    equal: [pod]
```

### Before enabling on a large cluster

Optimization changes the blast radius of an already-failing sink: without it, a sink stuck with `when_full: block` stalls only its own pipeline (easy to miss among thousands); after collapsing, it stalls its whole signature group, which can stop logs broadly. So surface failing sinks first. `VectorSinkFailing` is independent of optimization and fires on the legacy config too, so set `spec.agent.internalMetrics: true` (so the alerts have data) and enable `prometheusRule.enabled` ahead of `--enable-config-optimization`, let it flag the failing sinks, and for each one fix the destination, set `buffer.when_full: drop_newest`, or pre-exclude its pipeline with the annotation. Then enable optimization.

## Checkpoint migration

Vector keys file checkpoints by a fingerprint of the file content, not by the source name, so the positions saved under the old source names stay valid after the rename and can be carried over. `--enable-checkpoint-migration` does that:

```yaml
# helm values
args:
  - "-enable-config-optimization"
  - "-enable-checkpoint-migration"
```

- The agent config Secret name is bound to the optimization mode (`<name>-agent` / `<name>-agent-opt`) and both Secrets are kept up to date. Switching the mode (the flag or the per-CR annotation) changes the pod template and **rolls the DaemonSet** instead of a live config reload: pods not yet rolled keep their previous config, so every node migrates exactly at its own restart.
- A `checkpoint-merger` init container consolidates the checkpoints into the directories of the new source names before vector starts. The operation is idempotent, fail-open (a problem is logged and the agent starts anyway — worst case is the one-time redelivery that would have happened without migration) and only understands the stable `version: "1"` checkpoint format (unchanged in vector since v0.20). Image defaults to `kaasops/checkpoint-merger:<operator version>` (override with `--checkpoint-merger-image`).
- **Restricted image sets / air-gapped clusters: mirror the merger image before enabling the flag.** It runs as an init container, so if its image cannot be pulled the agent pod is stuck in `Init:ImagePullBackOff` and vector does not start on that node — fail-open does not cover an unpullable image. The blast radius is contained (DaemonSet `maxUnavailable=1`: one node's agent is down and the rollout stalls there; other nodes keep their previous pod). Recover by making the image available, or by turning `--enable-checkpoint-migration` off (the init container is removed and agents restart, falling back to the one-time re-read).
- Rolling back to the legacy config with `--enable-checkpoint-migration` still on is a mode switch too: the merger gives every per-namespace source the highest known position of each file, including files that appeared while the optimization was active.
- A mode switch is a rolling restart of the agents: on large clusters expect it to take a while, and the re-created watch connections to arrive gradually (which is what you want). Enabling both flags in one change gives a single migrated rollout. Turn migration on before or together with the optimization: if the optimization is already active, turning migration on writes the legacy config into the Secret that the running pods mount, so the pods that have not restarted yet can switch to the legacy config and re-read their retained logs.
- **The per-pipeline opt-out is not covered by migration.** Migration hinges on the config-Secret name changing (which rolls the DaemonSet so the merger init container runs). The whole-agent flag and the per-CR annotation change that name; the per-(Cluster)VectorPipeline annotation does not — it is applied as a live config reload with no pod restart, so the merger does not run. Toggling it therefore re-reads retained logs once, as described above, even with `--enable-checkpoint-migration` on. This is intentional: a full rolling restart to isolate a single pipeline (typically during a backpressure incident, where that pipeline's sink is already misbehaving) would be far more disruptive than a bounded one-time redelivery.
- The first migrated rollout pulls the merger image on each node before that node's agent restarts; with `maxUnavailable=1` this is sequential, so the per-node restart includes the image pull (and, on a chart upgrade, the operator's own new image pull happens first). The image is small (distroless + a small static binary) so the pull is quick, but on large clusters pre-pulling it shortens the window.

### Observability

Check what the operator decided and whether a node migrated:

```sh
# how much did the optimization collapse, and is migration on? (log of the leader replica; no collapse line when nothing was collapsed)
kubectl -n <operator-namespace> logs deploy/<operator-deployment> | grep -iE "optimization|checkpoint migration"

# which config does an agent pod mount? The Secret is in the config volume, or in app-config-compress with compressConfigFile
# (with checkpoint migration: -agent = legacy, -agent-opt = optimized)
kubectl -n <ns> get pod <agent-pod> -o jsonpath='{range .spec.volumes[*]}{.name}{"\t"}{.secret.secretName}{"\n"}{end}'

# did the merger run on a node before vector started?
kubectl -n <ns> logs <agent-pod> -c checkpoint-merger
#   -> "build info" when it starts, then "consolidated checkpoints" source=... applied=<n> total=<m>
#      for each source whose checkpoints it added or moved forward
```

### Limitations

- **Standby config is not config-checked.** The opposite-mode config is written to the standby Secret without a `vector validate` pass; it is validated by the normal reconcile when it becomes active at the switch. Both modes derive from the same validated pipelines, so this is low-risk.
- **Checkpoint files grow on rollback.** Consolidation seeds each target source directory with the union of the node's checkpoints. The single optimized source legitimately needs them all; on rollback to legacy each per-namespace source also receives the full set (entries for files it never reads are ignored by vector and eventually expire). Bounded by sources × distinct files on the node — single-digit MB in practice.
- **A lagging source can skip ahead.** With `--enable-checkpoint-migration` on, the merger runs at every agent pod start, not only at a mode switch, and gives each `kubernetes_logs` source the highest position saved for each file fingerprint in the data dir. A source that lags behind another source reading the same files, such as an excluded pipeline whose sink is stuck, skips the events in between when its agent pod restarts.
- **`ignore_older_secs` interaction.** A migrated checkpoint keeps its original `modified` time. If you set `ignore_older_secs` on the agent source, a carried-over checkpoint older than that window is dropped by vector, and its file is read as if it had no checkpoint — the pre-migration outcome. Leave `ignore_older_secs` unset on agent sources if you rely on migration.
- **Per-source `data_dir` is not migrated.** Migration assumes the operator-managed global data dir (mounted at `/vector-data-dir`). A `kubernetes_logs` source that overrides `data_dir` keeps its checkpoints in a separate tree the merger does not scan, so that source re-reads its retained files on a mode switch (the pre-migration outcome, no loss). The operator never sets a per-source `data_dir`; this only applies if you set one yourself.
