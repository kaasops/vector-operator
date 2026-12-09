# Journald logs

If you want to collect journald logs of services on the nodes, you can use this example.

> Type `journald` is an agent source type that requires node-level access. In a VectorPipeline with the agent role, only `kubernetes_logs` is allowed. Use ClusterVectorPipeline for `journald` sources.

> A pipeline with only agent sources, like this one, gets the agent role and runs in every agent pod of each `Vector` that selects it. Keep sources that run only on the aggregator, such as `kafka`, in a separate pipeline. See [ClusterVectorPipeline](design.md#clustervectorpipeline).

> The `journald` source runs `journalctl`. The default agent image, `timberio/vector:0.48.0-distroless-libc`, does not include it. The config check does not catch this: the pipeline stays valid, but the source fails with `journalctl failed to execute`, retries every second and sends nothing. Set `spec.agent.image` in the `Vector` to an image with `journalctl`, for example `timberio/vector:0.48.0-debian`.

> By default, both `/var/log/journal` and `/run/log/journal` in the agent are the node's `/var/log/journal`. A volatile journal, kept only in the node's `/run/log/journal`, is not mounted, so the source does not read it.

> The sink takes the address and credentials from the environment variables `ELASTIC_HOST`, `ELASTIC_USER` and `ELASTIC_PASSWORD` of the agent. Set them in `spec.agent.env` or `spec.agent.envFrom` of each `Vector` that selects this pipeline. `ELASTIC_HOST` must be an `http://` or `https://` URL, for example `https://elasticsearch.example.com:9200`. Vector 0.57 and later do not substitute such variables by default. See [Secure credential](secure-credential.md).


```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: ClusterVectorPipeline
metadata:
  name: journald
spec:
  sources:
    containerd:
      include_units:
      - containerd
      type: journald
    kubelet:
      include_units:
      - kubelet
      type: journald
  transforms:
    containerd-transform:
      inputs:
      - containerd
      source: |
        . = parse_regex!(.message, r'^time="(?P<time>[^"]+)" level=(?P<loglevel>\w+) msg="(?P<message>(?:\\.|[^"\\])*)"(?:\s+.*)?$')
        .@timestamp = .time
      type: remap
    kubelet-transform:
      inputs:
      - kubelet
      source: |
        . = parse_json!(.message)
        .@timestamp = .ts
      type: remap
  sinks:
    journald-sink:
      auth:
        password: ${ELASTIC_PASSWORD}
        strategy: basic
        user: ${ELASTIC_USER}
      bulk:
        index: journald-%Y-%m-%d
      endpoints:
      - ${ELASTIC_HOST}
      inputs:
      - containerd-transform
      - kubelet-transform
      tls:
        verify_certificate: false
      type: elasticsearch
```

> The `kubelet-transform` in this example expects the kubelet to write its logs in JSON (`logging.format: json` in the kubelet configuration). With the default text format, `parse_json!` fails on every entry, and the entries pass through unparsed.

> On success, both transforms replace all fields of the event with the parsed ones, so journald fields such as `host` are dropped.
