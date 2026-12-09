# Logs from a file

If you want to collect logs from a file (like k8s-audit logs), you can use this example.

> Type `file` is an agent source type that requires node-level access. In a VectorPipeline with the agent role, only `kubernetes_logs` is allowed. Use ClusterVectorPipeline for `file` sources.

> A pipeline with only agent sources, like this one, gets the agent role and runs in every agent pod of each `Vector` that selects it. Keep sources that run only on the aggregator, such as `kafka`, in a separate pipeline. See [ClusterVectorPipeline](design.md#clustervectorpipeline).

> The API server writes its audit log on the nodes where it runs, usually the control-plane nodes. If a taint keeps the agent off these nodes, add a matching toleration to `spec.agent.tolerations` in the `Vector`.

> The sink takes the address and credentials from the environment variables `ELASTIC_HOST`, `ELASTIC_USER` and `ELASTIC_PASSWORD` of the agent. Set them in `spec.agent.env` or `spec.agent.envFrom` of each `Vector` that selects this pipeline. `ELASTIC_HOST` must be an `http://` or `https://` URL, for example `https://elasticsearch.example.com:9200`. Vector 0.57 and later do not substitute such variables by default. See [Secure credential](secure-credential.md).


```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: ClusterVectorPipeline
metadata:
  labels:
    app.kubernetes.io/instance: vector
  name: k8s-audit
spec:
  sources:
    k8s-audit:
      include:
      - /var/log/kubernetes/audit/kube-apiserver-audit.log
      type: file
  transforms:
    k8s-audit-transform:
      inputs:
      - k8s-audit
      source: |
        . = parse_json!(.message)

        .@timestamp = .stageTimestamp

      type: remap
  sinks:
    k8s-audit-sink:
      auth:
        password: ${ELASTIC_PASSWORD}
        strategy: basic
        user: ${ELASTIC_USER}
      bulk:
        index: k8s-audit-%Y-%m-%d
      endpoints:
      - ${ELASTIC_HOST}
      inputs:
      - k8s-audit-transform
      tls:
        verify_certificate: false
      type: elasticsearch
```
