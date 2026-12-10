# Force ConfigCheck via Annotation

## Problem

The pipeline controller uses hash-based change detection that includes `Spec`, `Labels`, and some annotations, such as `vector-operator.kaasops.io/config-optimization` and `vector-operator.kaasops.io/force-configcheck`.
When external dependencies change (Secrets and ConfigMaps used through the workload's `env` or `envFrom`, Aggregator endpoints, the check image), the hash remains the same and configcheck does not run for the pipeline. Secrets referenced through `spec.secret` are tracked separately, see [Pipeline secrets](secrets.md#rotation).

Before v0.7.0, a config check that could not run, for example because the API server refused to create the check pod, also marked the pipeline invalid, and by default later reconciles skipped it as unchanged. Since v0.7.0 the operator retries such a check by itself, but a pipeline that got stuck this way before the upgrade may stay invalid. Set or change the annotation on such a pipeline once. The batch command for invalid pipelines below does this for VectorPipelines, and it picks pipelines invalid for a real reason too. For a ClusterVectorPipeline, use the single command below with a new value.

## Solution

Annotate your VectorPipeline or ClusterVectorPipeline with `vector-operator.kaasops.io/force-configcheck` to trigger configcheck.

The annotation value is included in the pipeline hash. When it changes, the hash changes, and the operator checks the pipeline again against every Vector or aggregator that selects it.

## Usage

```bash
# Trigger configcheck
kubectl annotate vp my-pipeline \
    vector-operator.kaasops.io/force-configcheck="$(date -u +%Y-%m-%dT%H:%M:%SZ)"

# Re-trigger (change the value)
kubectl annotate vp my-pipeline \
    vector-operator.kaasops.io/force-configcheck="$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    --overwrite

# ClusterVectorPipeline
kubectl annotate cvp my-cluster-pipeline \
    vector-operator.kaasops.io/force-configcheck="v2" --overwrite

# Batch: all pipelines with a specific label in the current namespace
kubectl get vp -l app=myapp -o name | \
    xargs -P10 -I{} kubectl annotate {} \
    vector-operator.kaasops.io/force-configcheck="$(date +%s)" --overwrite

# Batch: all pipelines in a namespace
kubectl get vp -n production -o name | \
    xargs -P10 -I{} kubectl annotate -n production {} \
    vector-operator.kaasops.io/force-configcheck="$(date +%s)" --overwrite

# Batch: only invalid pipelines
kubectl get vp -A -o json | \
    jq -r '.items[] | select(.status.configCheckResult == false) | "\(.metadata.namespace) \(.metadata.name)"' | \
    xargs -r -P10 -n2 sh -c 'kubectl annotate -n "$0" vp "$1" \
    vector-operator.kaasops.io/force-configcheck="$(date +%s)" --overwrite'
```

## How it works

1. User sets annotation with any value (timestamp, version, UUID)
2. The annotation value is included in the pipeline hash calculation
3. Changed value = changed hash = configcheck runs
4. When configcheck passes or fails, the new hash is saved in `status.LastAppliedPipelineHash`. A configcheck whose pod does not finish in time, or cannot start because of `InvalidImageName` or `CreateContainerConfigError`, counts as failed. When it could not run (for example, because the API server refused to create the check pod), the hash is cleared and configcheck is retried with a growing delay
5. Same annotation value on next reconcile = same hash = no configcheck, once the hash is saved, unless a Secret used by a `SECRET[...]` reference has changed since the last check; with `--enable-reconciliation-invalid-pipelines`, an invalid pipeline is checked again anyway

## Notes

- The annotation value can be any non-empty string
- Setting the annotation to the same value has no effect (hash unchanged)
- Removing the annotation also changes the hash and triggers configcheck
- Pipelines without the annotation are unaffected (backward compatible)
- The controller never modifies the annotation — GitOps compatible
- A Vector or aggregator with `configCheck.disabled: true` does not check the pipeline, see [ConfigCheck Spec](specification.md#configcheck-spec)
