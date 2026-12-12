# Design
This document describes the design and interaction between the custom resource definitions (CRD) that the Vector Operator introduces.

Operator introduces the following custom resources:
- [Vector](#vector)
- [VectorPipeline](#vectorpipeline)
- [ClusterVectorPipeline](#clustervectorpipeline)
- [VectorAggregator](#vectoraggregator)
- [ClusterVectorAggregator](#clustervectoraggregator)

# Vector
The `Vector` CRD declaratively defines a Vector agent installation to run in a Kubernetes cluster.
For each Vector resource, the Operator deploys a properly configured DaemonSet in the same namespace.
For each Vector resource, the Operator adds:
- DaemonSet with Vector
- Secret with Vector Configuration file
- Secret with the values that the selected pipelines read through `spec.secret`, if any; see [pipeline secrets](secrets.md)
- Service for the Vector API, if `api.enabled` is true
- ServiceAccount/ClusterRole/ClusterRoleBinding for access to the Kubernetes API
- PodMonitor, if `internalMetrics` is true and the PodMonitor CRD is installed

## Restrictions
- Currently tested only ONE installation Vector on Kubernetes cluster

## Specification
See the [Vector specification](specification.md#vector-spec).


# VectorPipeline
The `VectorPipeline` is a namespace-scoped CRD.
The `VectorPipeline` CRD defines Sources, Transforms and Sinks rules for Vector.
A valid `VectorPipeline` is added to the configuration of each Vector, and of each VectorAggregator in the pipeline's namespace, of its role (see below) whose `spec.selector` matches the pipeline's labels or is not set.
The pipeline role is determined automatically based on source types, or pinned with `spec.role`:

**Agent role** (routed to Vector DaemonSet):
- Only [kubernetes_logs](https://vector.dev/docs/reference/configuration/sources/kubernetes_logs/) source type is allowed
- Collects logs only from the namespace where VectorPipeline is defined
- `extra_namespace_label_selector` is auto-configured to the pipeline's namespace; setting a different namespace will result in an error

**Aggregator role** (routed to VectorAggregator in the same namespace):
- Supports aggregator source types: `kafka`, `http_server`, `amqp`, `socket`, `redis`, `nats`, etc.
- No namespace restrictions on data sources

## Restrictions
- Without `spec.role`, a pipeline gets the agent role only if every source can run on the agent. If any source runs only on the aggregator, the whole pipeline gets the aggregator role and goes into the aggregator config, agent sources such as `kubernetes_logs` included. Keep agent and aggregator sources in separate pipelines.
- Some sources run in both roles, such as `opentelemetry`, `prometheus_remote_write` and `http_client`. Without `spec.role`, a pipeline with only such sources gets the agent role. When a `Vector` selects it, the pipeline is invalid, because the agent accepts only `kubernetes_logs` from a `VectorPipeline`. Set `spec.role: aggregator` to run it on the aggregator.
- With `spec.role`, every source must still be a known type that runs in the pinned role. A pinned
  aggregator cannot use a source that reads the node (`kubernetes_logs`, `file`, `journald`,
  `docker_logs`, `host_metrics`).
- When a source type does not run in the pinned role, `VALID` in `kubectl get vectorpipeline` is `false` and `.status.reason` explains why. `ROLE` keeps its previous value, or stays empty if the pipeline never had a role.
- Every aggregator replica runs the same config. A source that pulls data, such as `http_client` or `prometheus_scrape`, polls on each replica independently; the operator does not split the targets between replicas.

## Specification
See the [pipeline specification](specification.md#vectorpipelinespec-clustervectorpipelinespec).

# ClusterVectorPipeline
The `ClusterVectorPipeline` is a cluster-scoped CRD.
The `ClusterVectorPipeline` CRD defines Sources, Transforms and Sinks rules for Vector.
A valid `ClusterVectorPipeline` is added to the configuration of each Vector or ClusterVectorAggregator of its role (see below) whose `spec.selector` matches the pipeline's labels or is not set.
The pipeline role is determined automatically based on source types, or pinned with `spec.role`:

**Agent role** (routed to Vector DaemonSet):
- Supports all agent source types: `kubernetes_logs`, `file`, `journald`, `host_metrics`, `docker_logs`, etc.
- Can collect logs from any namespace
- No restrictions on `extra_namespace_label_selector`

**Aggregator role** (routed to ClusterVectorAggregator):
- Supports aggregator source types: `kafka`, `http_server`, `amqp`, `socket`, `redis`, `nats`, etc.

## Restrictions
- Without `spec.role`, a pipeline gets the agent role only if every source can run on the agent. If any source runs only on the aggregator, the whole pipeline gets the aggregator role and goes into the aggregator config, agent sources such as `kubernetes_logs` included. Keep agent and aggregator sources in separate pipelines.
- Some sources run in both roles, such as `opentelemetry`, `prometheus_remote_write` and `http_client`. Without `spec.role`, a pipeline with only such sources gets the agent role and runs in every pod of each `Vector` that selects it. For a listener such as `opentelemetry`, each of those pods listens on its ports, and no Service is created for them. Set `spec.role: aggregator` to run it on the ClusterVectorAggregator.
- With `spec.role`, every source must still be a known type that runs in the pinned role. A pinned
  aggregator cannot use a source that reads the node (`kubernetes_logs`, `file`, `journald`,
  `docker_logs`, `host_metrics`).
- When a source type does not run in the pinned role, `VALID` in `kubectl get clustervectorpipeline` is `false` and `.status.reason` explains why. `ROLE` keeps its previous value, or stays empty if the pipeline never had a role.
- Every aggregator replica runs the same config. A source that pulls data, such as `http_client` or `prometheus_scrape`, polls on each replica independently; the operator does not split the targets between replicas.

## Specification
See the [pipeline specification](specification.md#vectorpipelinespec-clustervectorpipelinespec).


# VectorAggregator
The `VectorAggregator` CRD declaratively defines a Vector aggregator installation to run in a Kubernetes cluster.
For each VectorAggregator resource, the Operator deploys a properly configured Deployment in the same namespace, or a StatefulSet if `persistence.enabled` is true or `persistence.volumeClaimTemplates` is not empty.
For each VectorAggregator resource, the Operator adds:
- Deployment with Vector, or StatefulSet with a headless Service, see [Deployment versus StatefulSet](aggregator-persistence.md#deployment-versus-statefulset)
- Secret with Vector Configuration file
- Secret with the values that the selected pipelines read through `spec.secret`, if any; see [pipeline secrets](secrets.md)
- Services for pipelines that have a `kubernetes_events` source, a source with an `address` in the form `host:port`, or an `opentelemetry` source and `spec.role: aggregator` (see [Pipeline Services](aggregator.md#pipeline-services)), and for the Vector API if `api.enabled` is true
- ServiceAccount/ClusterRole/ClusterRoleBinding for access to the Kubernetes API
- PodMonitor, if `internalMetrics` is true and the PodMonitor CRD is installed
- HorizontalPodAutoscaler, if `autoscaling.enabled` is true
- PodDisruptionBudget, if `podDisruptionBudget.enabled` is true and the aggregator can have more than one replica
- Event collector Deployment `<name>-event-collector` with its ConfigMap, Service and RBAC objects, if a selected pipeline has a `kubernetes_events` source

## Restrictions
- It only forms a configuration from VectorPipelines in the same namespace as the aggregator

## Specification
See the [VectorAggregator](aggregator.md#vectoraggregator) page.


# ClusterVectorAggregator
The `ClusterVectorAggregator` is a cluster-scoped CRD that works like VectorAggregator but with ClusterVectorPipelines.
The Operator creates its Deployment or StatefulSet, Services and other namespaced objects in `spec.resourceNamespace`. Changing the field later does not move them; see [ClusterVectorAggregator](aggregator.md#clustervectoraggregator).

## Restrictions
- It works only with ClusterVectorPipelines


# Reconciliation
- The pipeline controller checks a VectorPipeline or ClusterVectorPipeline when it is created, when its spec, its labels or an annotation that affects the check changes, such as `vector-operator.kaasops.io/force-configcheck` (see [force config check](force-configcheck.md)), or when a Secret it reads through `spec.secret` changes. For each Vector or aggregator that selects the pipeline, it builds a config with this pipeline alone and, unless that workload disables config checks, runs a config check on it. The result goes to the pipeline's `.status`.
- When a pipeline passes the check or is deleted, the operator queues a reconcile of every Vector and aggregator. It collects these requests and every 10 seconds passes on at most one per Vector or aggregator, so a burst of pipeline changes does not cause one reconcile per change.
- A Vector or aggregator reconcile merges the valid pipelines it selects into one config. If the config, or the `env`, `envFrom`, `volumes` or `volumeMounts` of the workload, changed since the last applied config, it runs a config check first. If `vector validate` rejects the config, the new config is not published, and the reason goes to the workload's `.status`; if the check cannot finish, for example on a timeout, the new config is not published either, and the reconcile is retried. The config is stored as JSON in a Secret that is mounted into the pods. With `compressConfigFile`, the Secret holds the config gzip-compressed, and a config-reloader init container and sidecar unpack it in the pod.
- A config check runs `vector validate` in a temporary pod in the namespace of the workload. `--configcheck-timeout` (300s by default) bounds the check from its setup, including creating the pod, to the pod's result. `configCheck.disabled: true` turns the checks off for a workload.
- The event collector of an aggregator is a separate Deployment, `<aggregator name>-event-collector`. It watches Kubernetes Events in the namespace of the pipeline (all namespaces for a ClusterVectorPipeline) and sends them over gRPC to the aggregator. In the aggregator config, the operator replaces the pipeline's `kubernetes_events` source with a `vector` source that receives these events.
- By default the operator caches the objects it reads in all namespaces. `--watch-namespace=<namespace>` limits the cache of Pods, Services, Secrets, ConfigMaps, ServiceAccounts, DaemonSets, Deployments, StatefulSets, HorizontalPodAutoscalers, PodDisruptionBudgets and PodMonitors to that namespace. `--watch-name=vector`, the only accepted value, limits the cache of these kinds, and of ClusterRoles and ClusterRoleBindings, to objects labelled `app.kubernetes.io/managed-by=vector-operator` with `app.kubernetes.io/name` set to `vector` or `vector-configcheck`. The custom resources are watched in all namespaces in every mode. For where workloads can run with `--watch-namespace`, see [operator flags](operator-flags.md#--watch-namespace); for the effect on pipeline Secrets, see [pipeline secrets](secrets.md).

