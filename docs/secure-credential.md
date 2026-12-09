# Secure credential

On Vector images below 0.57, you can use sensitive credentials (such as host, username, or password for Elasticsearch) through either of the following approaches:
- envFrom with secretRef (recommended of the two - the values stay in a Secret instead of the Vector CR)
- environment variables.

On Vector 0.57+, use [Pipeline secrets](secrets.md) (`spec.secret`) instead - it is the operator's primary way to handle credentials now and the only one of the three that works on 0.57+ without an opt-in flag; see the warning below for why. If a sink authenticates in its healthcheck, also read [Config check and sink healthchecks](secrets.md#config-check-and-sink-healthchecks).

> **Warning: Vector 0.57+ breaks this mechanism by default.** Starting with Vector 0.57.0, `${VAR}` interpolation in configuration files is disabled by default (see the [0.57 upgrade guide](https://vector.dev/highlights/2026-07-14-0-57-0-upgrade-guide/)). The operator does not pass `--dangerously-allow-env-var-interpolation` to the vector containers, so on Vector images >= 0.57 the `${VAR}` references below stay literal text. Vector does not warn about it. `vector validate` (the operator's configcheck) does not replace them either. The check can fail, for example when a sink's healthcheck authenticates with such a value. But a passing check does not mean that the values were replaced. If you rely on this mechanism, migrate to [Pipeline secrets](secrets.md), which uses Vector's secrets mechanism and works on 0.57+ without any opt-in flag. To keep the old behavior while you migrate, the flag has an environment-variable equivalent the operator does pass through: set `VECTOR_DANGEROUSLY_ALLOW_ENV_VAR_INTERPOLATION` to `"true"` in the workload's `env` (`spec.agent.env` for a Vector, `spec.env` for an aggregator). The operator passes this environment to the config check pod too. It re-enables interpolation for the whole workload - every `${...}` in every pipeline sharing it - so it is a bridge for an image upgrade, not a destination. Pinning the image below 0.57 works too, for as long as that is an option. If `configCheck.image` is set, pin it too. See [Pipelines with `${VAR}` credentials](secrets.md#pipelines-with-var-credentials).

## envFrom

Create a secret:

```yaml
apiVersion: v1
kind: Secret
type: Opaque
metadata:
  name: mysecret
  namespace: vector
stringData:
  ELASTIC_HOST: "https://elasticsearch.example.com:9200"
  ELASTIC_USER: "es-user"
  ELASTIC_PASSWORD: "es-pass"
```

Deploy CR Vector to Kubernetes by specifying a reference to the secret with Elastic parameters:
```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: Vector
metadata:
  name: example
  namespace: vector
spec:
  agent:
    envFrom:
      - secretRef:
          name: mysecret
...
```

Kubernetes reads these variables when a container starts, so after you change the Secret, running Vector containers keep the old values until they restart.

## Environment variables

Or set the credentials as environment variables directly in the Vector CR:
```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: Vector
metadata:
  name: example
  namespace: vector
spec:
  agent:
    env:
    - name: ELASTIC_HOST
      value: "https://elasticsearch.example.com:9200"
    - name: ELASTIC_USER
      value: "es-user"
    - name: ELASTIC_PASSWORD
      value: "es-pass"
```

Then reference these variables in a VectorPipeline:
```yaml
apiVersion: observability.kaasops.io/v1alpha1
kind: VectorPipeline
metadata:
  name: example
  namespace: vector
spec:
  sources:
    example:
      extra_label_selector: app=example
      type: kubernetes_logs
  transforms:
    example-transform:
      inputs:
      - example
      source: |
        . = parse_json!(.message)

        .@timestamp = .time

        .cluster = "example"
      type: remap
  sinks:
    elastic:
      auth:
        password: ${ELASTIC_PASSWORD}
        strategy: basic
        user: ${ELASTIC_USER}
      bulk:
        index: example-%Y-%m-%d
      endpoints:
      - ${ELASTIC_HOST}
      inputs:
      - example-transform
      type: elasticsearch
```

With this scheme, any pipeline selected by the Vector can read these variables. Set them on every Vector that selects the pipeline, with the Secret in the Vector's namespace; on an aggregator, the fields are `spec.env` and `spec.envFrom`, and for a ClusterVectorAggregator the Secret goes in its `spec.resourceNamespace`.

## See also

If each pipeline needs its own credentials, scoped to its own namespace, without the Vector CR owner in the loop, see [Pipeline secrets](secrets.md) instead.
