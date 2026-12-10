# [EXPERIMENTAL] Kubernetes events

The operator allows organizing the collection of events from the Kubernetes cluster in which it is deployed.
To do this, you need to deploy an aggregator and a pipeline.
The operator allows collecting events from the entire cluster or from a specific namespace.
A pipeline with a `kubernetes_events` source gets the aggregator role, so it runs on the aggregator, not on the agent.
A pipeline can have only one `kubernetes_events` source.

## Namespace event collection

A VectorPipeline goes to each VectorAggregator in its namespace that selects it, and collects events from that namespace only.

```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: VectorAggregator
metadata:
  name: vector-aggregator
  namespace: vector
spec:
  image: timberio/vector:0.48.0-debian
  api:
    enabled: true
  replicas: 1
  tolerations:
  - effect: NoSchedule
    key: node-role.kubernetes.io/master
    operator: Exists
  - effect: NoSchedule
    key: node-role.kubernetes.io/control-plane
    operator: Exists
```

```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: VectorPipeline
metadata:
  name: events
  namespace: vector
spec:
  sources:
    source-test:
      type: "kubernetes_events"
  sinks:
    sink-test:
      type: "console"
      encoding:
        codec: "json"
      inputs:
        - source-test
```

## Collection of all events in the cluster

A ClusterVectorPipeline goes to each ClusterVectorAggregator that selects it, and collects events from all namespaces.

```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: ClusterVectorAggregator
metadata:
  name: cluster-aggregator
spec:
  image: timberio/vector:0.48.0-debian
  resourceNamespace: default
  api:
    enabled: true
  replicas: 1
  tolerations:
  - effect: NoSchedule
    key: node-role.kubernetes.io/master
    operator: Exists
  - effect: NoSchedule
    key: node-role.kubernetes.io/control-plane
    operator: Exists
```

```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: ClusterVectorPipeline
metadata:
  name: cluster-events
spec:
  sources:
    source-test:
      type: "kubernetes_events"
  sinks:
    sink-test:
      type: "console"
      encoding:
        codec: "json"
      inputs:
        - source-test
```

## How it works

In the aggregator config, the operator replaces the `kubernetes_events` source with a `vector` source that listens on a TCP port from 42000 up, one port for each pipeline with this source.
The pipeline Service gets this port, see [Pipeline Services](aggregator.md#pipeline-services).
Do not use ports from 42000 up in other sources of the same aggregator.

The operator also deploys an event collector: a Deployment named `<aggregator_name>-event-collector` with one replica, in the aggregator's namespace (`spec.resourceNamespace` for a ClusterVectorAggregator).
The event collector watches events and sends them over gRPC to the pipeline Service.
It sends a batch when the batch reaches `maxBatchSize` events, and otherwise once a second.
After a failed send, it waits five seconds and retries the same batch.
It skips events whose time (`eventTime`, or else `lastTimestamp`, or else `firstTimestamp`) is before its start, so events that happen while it is not running, for example during a restart, are not sent.
Events with none of these timestamps are skipped too.
Updates of an event go through the same check, so a sink can receive the same event more than once.
The operator removes the event collector when no pipeline of the aggregator has a `kubernetes_events` source.

Each sent event reaches the pipeline as a log with an `event` field that holds `uid`, `name`, `namespace`, `reason`, `message`, `type`, `action`, `creationTimestamp`, `firstTimestamp`, `lastTimestamp`, `source` and `involvedObject`.
The timestamps are RFC 3339 strings, and an unset one is `0001-01-01T00:00:00Z`. `eventTime` is not included.

The event collector is configured in `spec.eventCollector` of the aggregator:
- `image`: by default `kaasops/event-collector` with the operator version as the tag.
- `imagePullPolicy`: by default `IfNotPresent`.
- `maxBatchSize`: the maximum number of events in one batch, by default 250.
