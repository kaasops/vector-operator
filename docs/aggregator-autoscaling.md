# Aggregator autoscaling

The `Autoscaling` feature enables the Vector Operator to automatically deploy, configure, and manage a native Kubernetes Horizontal Pod Autoscaler (HPA) resource for your Vector aggregator. 

> ⚠️ **Availability Note:** Only `VectorAggregator` and `ClusterVectorAggregator` support `spec.autoscaling`. The `Vector` agent does not.

## Hierarchy

```yaml
spec:
  autoscaling:
    enabled: <boolean>
    minReplicas: <integer>
    maxReplicas: <integer>
    metrics: <array>
    behavior: <object>
```

The operator creates a HorizontalPodAutoscaler named `<aggregator_name>-aggregator` in the aggregator's namespace (`spec.resourceNamespace` for a ClusterVectorAggregator). It targets the aggregator's Deployment, or its StatefulSet when [persistence](aggregator-persistence.md) is enabled, not the VectorAggregator or ClusterVectorAggregator itself. `minReplicas`, `maxReplicas`, `metrics` and `behavior` are copied to the HPA as they are. `maxReplicas` defaults to 3. Unset fields get the HPA defaults: `minReplicas` is 1, and without `metrics` the HPA targets 80% average CPU utilization.

While autoscaling is enabled, the operator ignores `spec.replicas` and leaves the replica count to the HPA. Setting `enabled: false` deletes the HPA. If `spec.replicas` is not set at that point, the workload keeps its current replica count.

Set `maxReplicas` when you turn autoscaling on for an existing VectorAggregator. In a VectorAggregator created without `spec.autoscaling`, `maxReplicas` is stored as 0 instead of the default of 3, and the API server rejects the HPA.

Every replica runs the same pipelines. A source that polls, such as `http_client` or `prometheus_scrape`, polls from each replica, so more replicas send more requests to its targets and can duplicate the collected data.

---

## Configuration Example

```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: VectorAggregator
metadata:
  name: vector-aggregator
  namespace: logging
spec:
  autoscaling:
    enabled: true
    minReplicas: 2
    maxReplicas: 10
    metrics:
      - type: Resource
        resource:
          name: cpu
          target:
            type: Utilization
            averageUtilization: 75
      - type: Resource
        resource:
          name: memory
          target:
            type: Utilization
            averageUtilization: 80
    behavior:
      scaleUp:
        stabilizationWindowSeconds: 0
        policies:
          - type: Percent
            value: 100
            periodSeconds: 15
      scaleDown:
        stabilizationWindowSeconds: 300
        policies:
          - type: Percent
            value: 10
            periodSeconds: 60
```

---

For a deeper understanding of how Kubernetes handles horizontal autoscaling, metric evaluation, and stabilization windows under the hood, please refer to the official Kubernetes documentation:

* [Kubernetes Horizontal Pod Autoscaler (HPA) Overview](https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/)
* [Configuring HPA Scaling Behaviors](https://kubernetes.io/docs/concepts/workloads/autoscaling/horizontal-pod-autoscale/#configurable-scaling-behavior)