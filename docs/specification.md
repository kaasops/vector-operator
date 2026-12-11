# Specification

- [Specification](#specification)
- [Vector Spec](#vector-spec)
  - [Api Spec](#api-spec)
  - [ConfigCheck Spec](#configcheck-spec)
- [VectorPipelineSpec (ClusterVectorPipelineSpec)](#vectorpipelinespec-clustervectorpipelinespec)
  - [VectorPipelineStatus (ClusterVectorPipelineStatus)](#vectorpipelinestatus-clustervectorpipelinestatus)
- [VectorAggregator Spec](#vectoraggregator-spec)
- [ClusterVectorAggregator Spec](#clustervectoraggregator-spec)
- [Vector, VectorAggregator and ClusterVectorAggregator Status](#vector-vectoraggregator-and-clustervectoraggregator-status)



# Vector Spec
<table>
    <tr>
      <td colspan="2">useApiServerCache</td>
      <td>When <code>true</code>, sets <a href="https://vector.dev/docs/reference/configuration/sources/kubernetes_logs/#use_apiserver_cache">use_apiserver_cache</a> on every <code>kubernetes_logs</code> source of the selected pipelines, so the kube-apiserver can serve the agent's requests from its cache. When <code>false</code>, each source keeps its own setting. By default - <code>false</code></td>
    </tr>
    <tr>
      <td colspan="2">selector</td>
      <td>Label selector, <code>matchLabels</code> only, for the VectorPipelines and ClusterVectorPipelines with the agent role that this Vector runs. If not set, all of them are selected</td>
    </tr>
    <tr>
      <td rowspan="32">agent</td>
      <td>image</td>
      <td>Image for Vector agent. <code>timberio/vector:0.48.0-distroless-libc</code> by default</td>
    </tr>
    <tr>
        <td>imagePullPolicy</td>
        <td>Image pull policy for the agent containers. By default not set</td>
    </tr>
    <tr>
        <td>dataDir</td>
        <td>Path on the node for the agent's <a href="https://vector.dev/docs/reference/configuration/global-options/#data_dir">data_dir</a>. It is mounted in the container at <code>/vector-data-dir</code>. <code>/var/lib/vector</code> by default</td>
    </tr>
    <tr>
        <td>expireMetricsSecs</td>
        <td>Vector's <a href="https://vector.dev/docs/reference/configuration/global-options/#expire_metrics_secs">expire_metrics_secs</a>: how many seconds Vector keeps an internal metric that is no longer updated. Changing it restarts the pods. If not set, Vector uses 300</td>
    </tr>
    <tr>
        <td><a href="https://vector.dev/docs/reference/api/">api</a></td>
        <td><a href="#api-spec">Api Spec</a></td>
    </tr>
    <tr>
        <td>internalMetrics</td>
        <td>Enable internal metrics exporter: an <code>internal_metrics</code> source and a <code>prometheus_exporter</code> sink on port <code>9598</code>. They are not added if a pipeline already has a <code>prometheus_exporter</code> sink. When enabled, a PodMonitor resource is created for Prometheus scraping, if the PodMonitor CRD is installed. By default - <code>false</code></td>
    </tr>
    <tr>
        <td>scrapeInterval</td>
        <td>Interval at which Prometheus should scrape metrics from the internal metrics exporter. Examples: <code>"30s"</code>, <code>"1m"</code>, <code>"5m"</code>. Only used when <code>internalMetrics</code> is <code>true</code>. If not specified, Prometheus default is used.</td>
    </tr>
    <tr>
        <td>scrapeTimeout</td>
        <td>Timeout for scraping metrics. Must be less than <code>scrapeInterval</code>. Examples: <code>"10s"</code>, <code>"30s"</code>. Only used when <code>internalMetrics</code> is <code>true</code>. If not specified, Prometheus default is used.</td>
    </tr>
    <tr>
        <td>imagePullSecrets</td>
        <td>References to Secrets in the same namespace for pulling the images. By default not set</td>
    </tr>
    <tr>
        <td>resources</td>
        <td><a href="https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/">Requests and limits</a> of the Vector container. If not specified - default setting will be used: requests <code>cpu: 100m</code> and <code>memory: 200Mi</code>, limits <code>cpu: 1000m</code> and <code>memory: 1024Mi</code>. Requests and limits get their defaults separately</td>
    </tr>
    <tr>
        <td>affinity</td>
        <td>Scheduling constraints of the pods. By default not set</td>
    </tr>
    <tr>
        <td>tolerations</td>
        <td>Tolerations for Vector DaemonSet. By default - <code>nil</code></td>
    </tr>
    <tr>
        <td>podSecurityContext</td>
        <td>SecurityContext holds pod-level security attributes and common container settings. By default - not set</td>
    </tr>
    <tr>
        <td>containerSecurityContext</td>
        <td>securityContext holds security configuration that will be applied to a container.</td>
    </tr>
    <tr>
        <td>schedulerName</td>
        <td>SchedulerName - defines kubernetes scheduler name. By default - not set</td>
    </tr>
    <tr>
        <td>runtimeClassName</td>
        <td>RuntimeClassName - defines runtime class for kubernetes pod. By default - not set</td>
    </tr>
    <tr>
        <td>podSecurityPolicyName</td>
        <td>Not used</td>
    </tr>
    <tr>
        <td>host_aliases</td>
        <td>IP address and host name entries added to the <code>/etc/hosts</code> file of the pods</td>
    </tr>
    <tr>
        <td>readinessProbe</td>
        <td>Periodic probe of container service readiness. Container will be removed from service endpoints if the probe fails. By default - not set, unless <code>api.enabled</code> and <code>api.healthcheck</code> are both <code>true</code>, see <a href="#api-spec">Api Spec</a></td>
    </tr>
    <tr>
        <td>livenessProbe</td>
        <td>Periodic probe of container liveness. Container will be restarted if the probe fails. By default - not set, unless <code>api.enabled</code> and <code>api.healthcheck</code> are both <code>true</code>, see <a href="#api-spec">Api Spec</a></td>
    </tr>
    <tr>
        <td>volumes</td>
        <td>Volumes of the pods. If set, the list replaces the operator's default volumes, which the default <code>volumeMounts</code> use. Keep the ones your sources need, and set <code>volumeMounts</code> to match</td>
    </tr>
    <tr>
        <td>volumeMounts</td>
        <td>Volume mounts of the Vector container. If set, the list replaces the operator's default mounts. Each mount needs a volume in <code>volumes</code></td>
    </tr>
    <tr>
        <td>priorityClassName</td>
        <td>PriorityClassName assigned to the Pods.</td>
    </tr>
    <tr>
        <td>hostNetwork</td>
        <td>HostNetwork controls whether the pod may use the node network namespace.</td>
    </tr>
    <tr>
        <td>env</td>
        <td>Env that will be added to Vector pod. By default - not set</td>
    </tr>
    <tr>
        <td>envFrom</td>
        <td>envFrom that will be added to Vector pod. By default - not set</td>
    </tr>
    <tr>
        <td>annotations</td>
        <td>Annotations that will be added to Vector pod, service, podmonitor, etc. By default - not set</td>
    </tr>
    <tr>
        <td>labels</td>
        <td>Additional labels that will be added to Vector pod, service, podmonitor, etc. By default - not set</td>
    </tr>
    <tr>
        <td>configCheck</td>
        <td><a href="#configcheck-spec">ConfigCheck Spec</a></td>
    </tr>
    <tr>
        <td>compressConfigFile</td>
        <td>Store the config in its Secret compressed with gzip. An init container and a <code>config-reloader</code> sidecar unpack it for Vector. By default - <code>false</code></td>
    </tr>
    <tr>
        <td>configReloaderImage</td>
        <td>Image for the config reloader containers, used with <code>compressConfigFile</code>. <code>docker.io/kaasops/config-reloader:v0.1.4</code> by default</td>
    </tr>
    <tr>
        <td>configReloaderResources</td>
        <td>Resources for the config reloader containers. Same defaults as <code>resources</code></td>
    </tr>
</table>

## Api Spec
<table>
<tr>
      <td rowspan="4"><a href="https://vector.dev/docs/reference/api/">api</a></td>
    </tr>
    <tr>
        <td>enabled</td>
        <td>Whether the GraphQL API is enabled for this Vector instance. The API listens on <code>[::]:8686</code>, and the operator creates a Service with an <code>api</code> port for it. By default - <code>false</code></td>
    </tr>
    <tr>
        <td>playground</td>
        <td>Whether the GraphQL Playground is enabled for the API. The Playground is accessible via the <code>/playground</code> endpoint of the API. By default - <code>false</code></td>
    </tr>
    <tr>
        <td>healthcheck</td>
        <td>Enable ReadinessProbe and LivenessProbe via API <code>/health</code> endpoint. Works only with <code>enabled: true</code>. If a probe is set in <code>readinessProbe</code> or <code>livenessProbe</code>, this setting will be ignored for that probe. By default - <code>false</code></td>
    </tr>
</table>

## ConfigCheck Spec
Before the operator uses a config, it runs `vector validate` on it in a check pod. A new or changed pipeline is checked against every Vector or aggregator that selects it. The whole config of a Vector or aggregator is checked when the config, `env`, `envFrom`, `volumes` or `volumeMounts` change. A change to the contents of a Secret or ConfigMap they reference, or to the check image, does not trigger it. If this check fails, the operator does not apply the new config. The check pod runs in the workload's namespace. It uses the workload's `image`, `resources`, `tolerations`, `env`, `envFrom`, `volumes`, `volumeMounts`, `imagePullSecrets` and security contexts, unless the fields below override them.

<table>
    <tr>
      <td>disabled</td>
      <td>Turns the checks off for this Vector or aggregator: its config is applied without a check, and pipelines are not checked against it. A pipeline that only such workloads select becomes valid once the operator can build its config. Turning the checks back on does not check a config that has not changed since. By default - <code>false</code></td>
    </tr>
    <tr>
      <td>image</td>
      <td>Image for the check pod. By default - the workload <code>image</code></td>
    </tr>
    <tr>
      <td>resources</td>
      <td>Resources for the check pod. By default - the workload <code>resources</code></td>
    </tr>
    <tr>
      <td>tolerations</td>
      <td>Tolerations for the check pod. By default - the workload <code>tolerations</code></td>
    </tr>
    <tr>
      <td>annotations</td>
      <td>Annotations for the check pod. By default - not set</td>
    </tr>
    <tr>
      <td>labels</td>
      <td>Additional labels for the check pod. By default - not set</td>
    </tr>
    <tr>
      <td>affinity</td>
      <td>Not used. The check pod gets no affinity, and the workload <code>affinity</code> does not apply to it</td>
    </tr>
</table>


# VectorPipelineSpec (ClusterVectorPipelineSpec)
<table>
    <tr>
      <td>role</td>
      <td>Pins the pipeline to a Vector role, <code>agent</code> or <code>aggregator</code>. Every source must be a type that runs in that role, so <code>aggregator</code> rejects sources that read the node. Unset by default, in which case the role is inferred from the source types. See <a href="design.md#vectorpipeline">Design</a></td>
    </tr>
    <tr>
      <td>sources</td>
      <td>Vector <a href="https://vector.dev/docs/reference/configuration/sources/">sources</a>, keyed by component name. At least one source is required. A source type the operator does not support makes the pipeline invalid, and <code>.status.reason</code> names the source</td>
    </tr>
    <tr>
      <td>transforms</td>
      <td>Vector <a href="https://vector.dev/docs/reference/configuration/transforms/">transforms</a>, keyed by component name</td>
    </tr>
    <tr>
      <td>sinks</td>
      <td>Vector <a href="https://vector.dev/docs/reference/configuration/sinks/">sinks</a>, keyed by component name</td>
    </tr>
    <tr>
      <td>secret</td>
      <td>Named Secret backends for <code>SECRET[alias.key]</code> references. See <a href="secrets.md">Pipeline secrets</a></td>
    </tr>
</table>

A component set to `null` in `sources`, `transforms` or `sinks` makes the pipeline invalid.

## VectorPipelineStatus (ClusterVectorPipelineStatus)
<table>
    <tr>
      <td>role</td>
      <td>Role of the pipeline, <code>agent</code> or <code>aggregator</code>. Shown in the <code>ROLE</code> column</td>
    </tr>
    <tr>
      <td>configCheckResult</td>
      <td>Result of the pipeline's last check, <code>true</code> if the pipeline is valid. Shown in the <code>VALID</code> column. A pipeline that no Vector or aggregator selects becomes <code>true</code> without a check pod, if its spec and Secret references are valid</td>
    </tr>
    <tr>
      <td>reason</td>
      <td>Why the pipeline is invalid</td>
    </tr>
    <tr>
      <td>LastAppliedPipelineHash</td>
      <td>Hash of the pipeline at its last check. The operator skips the check while this hash and <code>relatedSecretsHash</code> are unchanged. See <a href="force-configcheck.md">Force ConfigCheck</a></td>
    </tr>
    <tr>
      <td>relatedSecretsHash</td>
      <td>Tracks the Secrets that the pipeline's <code>SECRET[...]</code> references use. A change to one of them makes the operator check the pipeline again. See <a href="secrets.md">Pipeline secrets</a></td>
    </tr>
</table>

Until the operator sees at least one Vector, VectorAggregator or ClusterVectorAggregator, it does not check pipelines. Their status stays empty, unless resolving their `secret` references fails.


# VectorAggregator Spec
A VectorAggregator runs Vector in its own namespace as a Deployment, or as a StatefulSet with `persistence`. It works with the VectorPipelines of that namespace that have the aggregator role. Its `spec` has all fields of the Vector `agent` table above, with the same defaults, and the fields below. See [Aggregator](aggregator.md).

<table>
    <tr>
      <td>selector</td>
      <td>Label selector, <code>matchLabels</code> only, for the VectorPipelines with the aggregator role in the aggregator's namespace. If not set, all of them are selected</td>
    </tr>
    <tr>
      <td>replicas</td>
      <td>Number of aggregator pods. Not used when <code>autoscaling.enabled</code> is <code>true</code>. By default - <code>1</code>. Removing it from an existing aggregator keeps the current number of pods</td>
    </tr>
    <tr>
      <td>dataDir</td>
      <td>Path on the node for the aggregator's <a href="https://vector.dev/docs/reference/configuration/global-options/#data_dir">data_dir</a>. It is mounted in the container at <code>/vector-data-dir</code>. <code>/var/lib/vector</code> by default. Not used when the aggregator runs as a StatefulSet, see <code>persistence</code>: the data_dir is then on a persistent volume</td>
    </tr>
    <tr>
      <td>autoscaling</td>
      <td>Creates a HorizontalPodAutoscaler for the aggregator Deployment or StatefulSet when <code>enabled</code> is <code>true</code>. Fields: <code>enabled</code>, <code>minReplicas</code>, <code>maxReplicas</code>, <code>metrics</code>, <code>behavior</code>. See <a href="aggregator-autoscaling.md">Autoscaling</a></td>
    </tr>
    <tr>
      <td>persistence</td>
      <td>Runs the aggregator as a StatefulSet with a persistent volume per replica when <code>enabled</code> is <code>true</code> or <code>volumeClaimTemplates</code> is not empty. It does not turn on disk buffering, which is set per sink. Fields: <code>enabled</code>, <code>size</code>, <code>storageClassName</code>, <code>accessModes</code>, <code>volumeClaimTemplates</code>, <code>retentionPolicy</code>. See <a href="aggregator-persistence.md">Persistence</a></td>
    </tr>
    <tr>
      <td>podDisruptionBudget</td>
      <td>Creates a PodDisruptionBudget for the aggregator pods when <code>enabled</code> is <code>true</code> and <code>replicas</code>, or <code>autoscaling.maxReplicas</code> when autoscaling is enabled, is greater than 1. Fields: <code>enabled</code>, <code>minAvailable</code>, <code>maxUnavailable</code>, <code>unhealthyPodEvictionPolicy</code>. If both <code>minAvailable</code> and <code>maxUnavailable</code> are set, <code>minAvailable</code> is used; if neither is set, the budget allows one unavailable pod. <code>unhealthyPodEvictionPolicy</code> defaults to <code>AlwaysAllow</code>. By default - not created. See <a href="aggregator.md#pod-disruption-budget">Pod disruption budget</a></td>
    </tr>
    <tr>
      <td>eventCollector</td>
      <td>Settings of the event collector, which runs only when a selected pipeline has a <code>kubernetes_events</code> source. Fields: <code>image</code> (<code>kaasops/event-collector:&lt;operator version&gt;</code> by default), <code>imagePullPolicy</code> (<code>IfNotPresent</code> by default), <code>maxBatchSize</code> (250 by default). A pipeline can have only one <code>kubernetes_events</code> source. See <a href="kubernetes-events.md">Kubernetes events</a></td>
    </tr>
    <tr>
      <td>topologySpreadConstraints</td>
      <td>Spreads the aggregator pods across zones or nodes. See <a href="aggregator.md#spreading-replicas-across-zones">Spreading replicas across zones</a></td>
    </tr>
    <tr>
      <td>terminationGracePeriodSeconds</td>
      <td>How long Kubernetes waits for an aggregator pod to stop. If not set, the Kubernetes default of 30 seconds applies. See <a href="aggregator.md#draining-pods-on-shutdown">Draining pods on shutdown</a></td>
    </tr>
    <tr>
      <td>lifecycle</td>
      <td>Lifecycle hooks of the Vector container. A <code>sleep</code> hook must be longer than 0 and not longer than <code>terminationGracePeriodSeconds</code>. <code>stopSignal</code> is not supported. See <a href="aggregator.md#draining-pods-on-shutdown">Draining pods on shutdown</a></td>
    </tr>
</table>


# ClusterVectorAggregator Spec
A ClusterVectorAggregator is cluster-scoped and works with the ClusterVectorPipelines that have the aggregator role. Its `spec` has all fields of the [VectorAggregator Spec](#vectoraggregator-spec), with the same defaults. The fields below are new or work differently. See [Aggregator](aggregator.md#clustervectoraggregator).

<table>
    <tr>
      <td>resourceNamespace</td>
      <td>Namespace for the aggregator's Deployment or StatefulSet, Services and other resources. Must be set: if it is empty, the operator creates nothing and puts the error in <code>.status.reason</code>. It must be an existing namespace that is not being deleted, otherwise the operator skips the aggregator without setting a reason. With <code>--watch-namespace</code>, it must be the watched namespace</td>
    </tr>
    <tr>
      <td>selector</td>
      <td>Label selector, <code>matchLabels</code> only, for the ClusterVectorPipelines with the aggregator role. If not set, all of them are selected</td>
    </tr>
</table>

# Vector, VectorAggregator and ClusterVectorAggregator Status

<table>
    <tr>
      <td>configCheckResult</td>
      <td><code>true</code> when the operator applied the config. With <code>configCheck.disabled</code> it is applied without a check. Shown in the <code>VALID</code> column</td>
    </tr>
    <tr>
      <td>reason</td>
      <td>Why the config is invalid. An aggregator also reports here a Service it skipped, while <code>configCheckResult</code> stays <code>true</code></td>
    </tr>
    <tr>
      <td>LastAppliedConfigHash</td>
      <td>Hash of the config, <code>env</code>, <code>envFrom</code>, <code>volumes</code> and <code>volumeMounts</code> that the operator last applied. The operator skips the check of the whole config while this hash is unchanged</td>
    </tr>
    <tr>
      <td>LastAppliedGlobalConfigHash</td>
      <td>Hash of <code>expireMetricsSecs</code>. When it changes, the operator restarts the pods</td>
    </tr>
    <tr>
      <td>lastConfigPublishedAt</td>
      <td>Internal: when the operator last published the config. It delays the removal of Secret keys that a newer config no longer uses</td>
    </tr>
</table>
