# Operator flags

The operator process is configured with command-line flags. A flag can start with `-` or `--`. A boolean flag is turned on by its name alone, or set with `=true` or `=false`. If a flag on this page is given more than once, the last value wins.

- [Passing flags with Helm](#passing-flags-with-helm)
- [Flags](#flags)
- [Limiting the operator cache on large clusters](#limiting-the-operator-cache-on-large-clusters)

## Passing flags with Helm

The chart passes the `args` list to the operator container:

```yaml
# helm values
args:
  - --watch-name=vector
  - --secret-rotation-poll-interval=2m
```

The chart adds some flags itself, after `args`, so they win over the same flags in `args`:

- With `metrics.enabled: true`, it adds `--metrics-bind-address` and `--metrics-secure`, set from `metrics.secure`.
- With leader election on, it adds `--leader-elect` and `--leader-election-id` set to the name of the operator Deployment. Leader election is on when `leaderElection.enabled` is `true` or `replicaCount` is above 1.

Turn leader election and metrics on with these values, not with `args`: the chart creates the leader election Role, the `metrics` container port and the RBAC for secure metrics only when its own values turn them on.

For the manual install, add `args` to the operator container of the [Deployment](quick-start.md#create-vector-operator-deployment).

## Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--watch-namespace` | empty | Caches Pods, Secrets, Deployments and the other objects the operator manages only in this namespace. See [Limiting the operator cache](#limiting-the-operator-cache-on-large-clusters). |
| `--watch-name` | empty | Set to `vector` to cache only those managed objects that carry the operator's labels. Any other non-empty value stops the operator at startup. See [Limiting the operator cache](#limiting-the-operator-cache-on-large-clusters). |
| `--secret-rotation-poll-interval` | `4m` | With `--watch-namespace` or `--watch-name`, the base interval at which pipelines re-read the Secrets they reference. Accepts `10s` to `24h`; any other value stops the operator at startup. See [Pipeline secrets](secrets.md#limitation---watch-namespace). |
| `--configcheck-timeout` | `5m` | How long the operator waits for a config check to finish. |
| `--enable-reconciliation-invalid-pipelines` | `false` | Re-checks a pipeline that failed its config check every `--reconciliation-retry-delay`, even if the pipeline did not change. |
| `--reconciliation-retry-delay` | `30s` | Delay between those re-checks. Used only with `--enable-reconciliation-invalid-pipelines`. |
| `--enable-config-optimization` | `false` | Collapses the `kubernetes_logs` sources of namespaced pipelines that differ only in their namespace into shared sources. See [Config optimization](config-optimization.md). |
| `--enable-checkpoint-migration` | `false` | Carries the agents' file checkpoints over to the new source names when an agent switches the config optimization on or off. See [Checkpoint migration](config-optimization.md#checkpoint-migration). |
| `--checkpoint-merger-image` | `kaasops/checkpoint-merger:<operator version>` | Image of the init container that checkpoint migration adds to the agents. |
| `--leader-elect` | `false` | Turns on leader election: only the replica that holds the Lease runs the controllers. |
| `--leader-election-id` | `79cbe7f3.kaasops.io` | Name of the Lease, in the operator's namespace. Replicas of one operator share it; give each operator installed in the same namespace its own name. |
| `--metrics-bind-address` | `0` | Address of the metrics endpoint, for example `:8443`. `0` turns the endpoint off. |
| `--metrics-secure` | `true` | Serves metrics over HTTPS to authenticated and authorized clients only (Kubernetes TokenReview and SubjectAccessReview). `false` serves plain HTTP without authentication. |
| `--enable-http2` | `false` | Allows HTTP/2 on the HTTPS metrics endpoint. |
| `--health-probe-bind-address` | `:8081` | Address of the `/healthz` and `/readyz` endpoints. |
| `--kubeconfig` | empty | Path to a kubeconfig file. Without it, the operator uses `KUBECONFIG` if it is set; otherwise the in-cluster config, then `~/.kube/config`. |

### Logging

By default the operator logs in development mode: console format, `debug` level, stack traces from `warn` up.

| Flag | Default | Description |
|------|---------|-------------|
| `--zap-devel` | `true` | Development mode. With `false`: JSON format, `info` level, stack traces from `error` up. |
| `--zap-encoder` | set by `--zap-devel` | `json` or `console`. |
| `--zap-log-level` | set by `--zap-devel` | `debug`, `info`, `error`, `panic`, or an integer from 1 to 128 for more verbose debug output. |
| `--zap-stacktrace-level` | set by `--zap-devel` | `info`, `error` or `panic`. Entries at this level and above include a stack trace. |
| `--zap-time-encoding` | `rfc3339` | `epoch`, `millis`, `nanos`, `iso8601`, `rfc3339` or `rfc3339nano`. |

## Limiting the operator cache on large clusters

By default the operator caches every object of each type it owns or reads, in the whole cluster, and every Namespace. Its memory grows with the size of the cluster. Two flags limit the cache.

### `--watch-name=vector`

With `--watch-name=vector`, the operator caches only objects labeled `app.kubernetes.io/managed-by=vector-operator` with `app.kubernetes.io/name` set to `vector` or `vector-configcheck`. The operator sets these labels on the objects it creates for agents, aggregators, event collectors and config checks.

The label filter applies to Pods, Services, Secrets, ConfigMaps, ServiceAccounts, DaemonSets, Deployments, StatefulSets, HorizontalPodAutoscalers, PodDisruptionBudgets, PodMonitors, ClusterRoles and ClusterRoleBindings. Namespaces are not cached: the operator reads them from the API server when it needs one.

`vector` is the only accepted value. Any other non-empty value stops the operator at startup.

In this mode the operator needs `get` on `namespaces`. The ClusterRole of the Helm chart, the one in `config/rbac` and the one in the [manual install](quick-start.md#create-rbac) grant it. If you manage the operator's RBAC yourself, check that it does.

### `--watch-namespace`

`--watch-namespace=<namespace>` caches Pods, Services, Secrets, ConfigMaps, ServiceAccounts, DaemonSets, Deployments, StatefulSets, HorizontalPodAutoscalers, PodDisruptionBudgets and PodMonitors only in that namespace. It does not limit the cache of ClusterRoles, ClusterRoleBindings and Namespaces.

The operator creates the objects of an agent in the namespace of its Vector, the objects of a VectorAggregator in its own namespace, and the objects of a ClusterVectorAggregator in its `spec.resourceNamespace`. Their config checks run in the same namespace.

Keep every Vector and VectorAggregator in the watched namespace, and set `spec.resourceNamespace` of every ClusterVectorAggregator to it. For a Vector or VectorAggregator outside it, the operator does not deploy it and keeps logging `unknown namespace for the cache`. A pipeline that the operator checks against such a Vector becomes invalid with `config check did not complete`.

With both flags, the label filter of `--watch-name` applies within that namespace.

Neither flag limits the cache of Vector, VectorPipeline, ClusterVectorPipeline, VectorAggregator and ClusterVectorAggregator resources: the operator caches them cluster-wide.

### Secret rotation

With either flag, the cache does not hold every Secret that pipelines reference, so the operator picks up rotated Secrets with a periodic re-check. See [Pipeline secrets](secrets.md#limitation---watch-namespace) for how it works and for `--secret-rotation-poll-interval`.
