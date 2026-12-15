# Quick start
Operator serves to make running Vector applications on top of Kubernetes as easy as possible while preserving Kubernetes-native configuration options.

- [Installing by Helm](#installing-by-helm)
- [Installing by Manifest](#installing-by-manifest)
- [Upgrading](#upgrading)


# Installing by Helm
For easy install to Kubernetes you can use [Helm Chart](https://github.com/kaasops/vector-operator/tree/main/helm/charts/vector-operator)


## Add a chart helm repository
Access a Kubernetes cluster.

Add the chart repository:
```bash
helm repo add vector-operator https://kaasops.github.io/vector-operator/helm
helm repo update
```

List the charts in the repository (add `--versions` to list every stable version):
```bash
helm search repo vector-operator/
```

The output shows the chart version (`CHART VERSION`) and the operator version that the chart installs by default (`APP VERSION`).

## Installing the chart
Export default values of `vector-operator` chart to file values.yaml:
```bash
helm show values vector-operator/vector-operator > values.yaml
```
Change the values according to the need of the environment in values.yaml file.
Pass flags to the operator in the `args` value, see [Operator flags](operator-flags.md).

Preview the installation (`--hide-secret` keeps the Secrets from your values out of the output):
```bash
helm install vector-operator vector-operator/vector-operator -f values.yaml -n NAMESPACE --create-namespace --dry-run --hide-secret
```
With Helm 3, if your values create a Vector or ClusterVectorPipelines (`vector.enable`, `clustervectorpipeline`), the preview fails with `no matches for kind` on a cluster without the operator CRDs, because a dry run does not install them. The install itself installs the CRDs first, but only the ones that are not in the cluster yet. If CRDs from an earlier installation are still there, update them as described in [Upgrading](#upgrading).

Install chart with command:

```bash
helm install vector-operator vector-operator/vector-operator -f values.yaml -n NAMESPACE --create-namespace
```

Get the pods lists by running these commands:
```bash
kubectl get pods -A | grep 'vector-operator'
# or list all resources of vector-operator
kubectl get all -n NAMESPACE | grep vector
```

List the release:
```bash
helm list -f vector-operator -n NAMESPACE
```

Show the revision history of the release:
```bash
helm history vector-operator -n NAMESPACE
```

## How to uninstall VectorOperator
The operator adds a finalizer to each VectorAggregator, and only a running operator removes it. If you remove the operator first, deleting a VectorAggregator does not finish until you install the operator again. So delete the VectorAggregators that you no longer need before you remove the operator. The commands below delete every VectorAggregator in the cluster and check that they are gone. With `persistence.retentionPolicy.whenDeleted: Delete`, their PVCs and the events buffered on them go too, see [Aggregator persistence](aggregator-persistence.md#fields).
```bash
kubectl delete vectoraggregators --all --all-namespaces
kubectl get vectoraggregators --all-namespaces
```

Remove application with command.
```bash
helm uninstall vector-operator -n NAMESPACE
```
Helm does not delete the CRDs.


# Installing by Manifest
## Install CRDs
```bash
git clone https://github.com/kaasops/vector-operator.git
cd vector-operator
kubectl apply -f config/crd/bases/observability.kaasops.io_vectors.yaml
kubectl apply -f config/crd/bases/observability.kaasops.io_vectorpipelines.yaml
kubectl apply -f config/crd/bases/observability.kaasops.io_clustervectorpipelines.yaml
kubectl apply -f config/crd/bases/observability.kaasops.io_vectoraggregators.yaml
kubectl apply -f config/crd/bases/observability.kaasops.io_clustervectoraggregators.yaml
```

These commands take the CRDs from `main`, and the Deployment below uses the `latest` image, which is updated on each release. `main` can have CRD changes that are not released yet. To install a specific release, clone its tag with `git clone --branch <version-tag> https://github.com/kaasops/vector-operator.git` and use the same tag for the image instead of `latest`.

## Start Vector Operator
### Create namespace for Vector Operator
```bash
kubectl create namespace vector
```

### Create RBAC
```bash
# Create Secret for Vector Operator Service Account (if Kubernetes version > 1.23)
cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: Secret
metadata:
  name: vector-operator-sa-token
  namespace: vector
  annotations:
    kubernetes.io/service-account.name: vector-operator
type: kubernetes.io/service-account-token
EOF
```

```bash
# Create ServiceAccount for Vector Operator
kubectl create serviceaccount -n vector vector-operator

# Create ClusterRole for Vector Operator
cat <<EOF | kubectl apply -f -
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: vector-operator
rules:
- apiGroups:
  - ""
  resources:
  - secrets
  - configmaps
  - pods
  - pods/log
  - serviceaccounts
  - services
  - namespaces
  - nodes
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - rbac.authorization.k8s.io
  resources:
  - clusterroles
  - clusterrolebindings
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - apps
  resources:
  - daemonsets
  - replicasets
  - statefulsets
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - apps
  - extensions
  resources:
  - deployments
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - autoscaling
  resources:
  - horizontalpodautoscalers
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - policy
  resources:
  - poddisruptionbudgets
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - observability.kaasops.io
  resources:
  - clustervectorpipelines
  - vectorpipelines
  - vectors
  - vectoraggregators
  - clustervectoraggregators
  verbs:
  - create
  - delete
  - get
  - list
  - patch
  - update
  - watch
- apiGroups:
  - observability.kaasops.io
  resources:
  - clustervectorpipelines/status
  - vectorpipelines/status
  - vectors/status
  - vectors/finalizers
  - vectoraggregators/status
  - vectoraggregators/finalizers
  - clustervectoraggregators/status
  verbs:
  - get
  - patch
  - update
- apiGroups:
  - monitoring.coreos.com
  resources:
  - podmonitors
  verbs:
  - '*'
- apiGroups:
  - ""
  resources:
  - events
  verbs:
  - watch
  - list
EOF

# Create ClusterRoleBinding for Vector Operator
cat <<EOF | kubectl apply -f -
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: vector-operator
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: vector-operator
subjects:
- kind: ServiceAccount
  name: vector-operator
  namespace: vector
EOF
```

### Create Vector Operator Deployment
```bash
cat <<EOF | kubectl apply -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  name: vector-operator
  namespace: vector
  labels:
    app.kubernetes.io/name: vector-operator
spec:
  selector:
    matchLabels:
      app.kubernetes.io/name: vector-operator
  template:
    metadata:
      labels:
        app.kubernetes.io/name: vector-operator
    spec:
      containers:
      - image: kaasops/vector-operator:latest
        imagePullPolicy: IfNotPresent
        name: vector-operator
        resources:
          limits:
            cpu: "1"
            memory: 1Gi
          requests:
            cpu: 100m
            memory: 50Mi
      serviceAccount: vector-operator
      serviceAccountName: vector-operator
EOF
```

To pass flags to the operator, add `args` to the container, see [Operator flags](operator-flags.md).

## Deploy test application (log-spamer)
Deploy the log-spamer application to the `test` namespace:
```bash
# Create Namespace for tests
kubectl create namespace test


cat <<EOF | kubectl apply -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  labels:
    app: log-spamer
  name: log-spamer
  namespace: test
spec:
  replicas: 2
  selector:
    matchLabels:
      app: log-spamer
  strategy:
    rollingUpdate:
      maxSurge: 25%
      maxUnavailable: 25%
    type: RollingUpdate
  template:
    metadata:
      labels:
        app: log-spamer
    spec:
      containers:
      - env:
        - name: MESSAGE_PER_SECOND
          value: "100"
        - name: MESSAGE_SIZE_FROM
          value: "50"
        - name: MESSAGE_SIZE_TO
          value: "100"
        image: zvlb/log-spamer:latest
        imagePullPolicy: Always
        name: log-spamer
        resources:
          limits:
            cpu: 100m
            memory: 100Mi
          requests:
            cpu: 10m
            memory: 80Mi
EOF
```


## Deploy Vector
### Deploy minimal Vector CR
```bash
cat <<EOF | kubectl apply -f -
apiVersion: observability.kaasops.io/v1alpha1
kind: Vector
metadata:
  name: sample
  namespace: vector
spec:
  agent:
    tolerations:
    - effect: NoSchedule
      key: node-role.kubernetes.io/master
      operator: Exists
    - effect: NoSchedule
      key: node-role.kubernetes.io/control-plane
      operator: Exists
EOF
```

Check Vector DaemonSet pods:
```bash
kubectl get pod -n vector
```

### Deploy a minimal VectorPipeline CR to collect log-spamer logs
```bash
cat <<EOF | kubectl apply -f -
apiVersion: observability.kaasops.io/v1alpha1
kind: VectorPipeline
metadata:
  name: sample
  namespace: test
spec:
  sources:
    source-test:
      type: "kubernetes_logs"
      extra_label_selector: "app=log-spamer"
  transforms:
    transform-test:
      type: "remap"
      inputs:
        - source-test
      source: |
        .testfield = "test"
  sinks:
    sink-test:
      type: "console"
      encoding:
        codec: "json"
      inputs:
        - transform-test
EOF
```

Check VectorPipeline status:
```bash
kubectl get vp -n test
```
Output:
```bash
NAME     AGE   VALID   ROLE
sample   48s   true    agent
```

After a while, the log-spamer logs appear in the Vector agent output:
```bash
kubectl logs -n vector -l app.kubernetes.io/instance=sample --tail=20
```
Output
```bash
{"file":"/var/log/pods/test_log-spamer-788b9ffbf5-nmz4m_9585867b-5457-4729-a682-db3bed0ffd67/log-spamer/0.log","kubernetes":{"container_id":"containerd://d280076162fcd9a1521a8054c215521c1f2d7a4e8e72fe63b2195dd2b7d99b7d","container_image":"zvlb/log-spamer:latest","container_name":"log-spamer","namespace_labels":{"kubernetes.io/metadata.name":"test"},"node_labels":{"beta.kubernetes.io/arch":"amd64","beta.kubernetes.io/os":"linux","kubernetes.io/arch":"amd64","kubernetes.io/hostname":"kube-node13","kubernetes.io/os":"linux"},"pod_ip":"172.24.35.158","pod_ips":["172.24.35.158"],"pod_labels":{"app":"log-spamer","pod-template-hash":"788b9ffbf5"},"pod_name":"log-spamer-788b9ffbf5-nmz4m","pod_namespace":"test","pod_node_name":"kube-node13","pod_owner":"ReplicaSet/log-spamer-788b9ffbf5","pod_uid":"9585867b-5457-4729-a682-db3bed0ffd67"},"message":"{\"level\":\"info\",\"time\":\"2022-11-01T12:03:31Z\",\"message\":\"3irbVba4Sf8qFC2i78UfjVzwUGzBu3m3AnbMbSTXkkyqTcAaLtuL6S39hAVfqx\"}","source_type":"kubernetes_logs","stream":"stderr","testfield":"test","timestamp":"2022-11-01T12:03:31.766514243Z","timestamp_end":"2022-11-01T12:03:31.766514243Z"}
{"file":"/var/log/pods/test_log-spamer-788b9ffbf5-nmz4m_9585867b-5457-4729-a682-db3bed0ffd67/log-spamer/0.log","kubernetes":{"container_id":"containerd://d280076162fcd9a1521a8054c215521c1f2d7a4e8e72fe63b2195dd2b7d99b7d","container_image":"zvlb/log-spamer:latest","container_name":"log-spamer","namespace_labels":{"kubernetes.io/metadata.name":"test"},"node_labels":{"beta.kubernetes.io/arch":"amd64","beta.kubernetes.io/os":"linux","kubernetes.io/arch":"amd64","kubernetes.io/hostname":"kube-node13","kubernetes.io/os":"linux"},"pod_ip":"172.24.35.158","pod_ips":["172.24.35.158"],"pod_labels":{"app":"log-spamer","pod-template-hash":"788b9ffbf5"},"pod_name":"log-spamer-788b9ffbf5-nmz4m","pod_namespace":"test","pod_node_name":"kube-node13","pod_owner":"ReplicaSet/log-spamer-788b9ffbf5","pod_uid":"9585867b-5457-4729-a682-db3bed0ffd67"},"message":"{\"level\":\"info\",\"time\":\"2022-11-01T12:03:31Z\",\"message\":\"SJtmGewiQcE9hnEtgCjxkzHZpWbvmTNB69temrBZ6pH3aMSGsa5WXFqPBRz7gVhmnYpmpQP7\"}","source_type":"kubernetes_logs","stream":"stderr","testfield":"test","timestamp":"2022-11-01T12:03:31.776769316Z","timestamp_end":"2022-11-01T12:03:31.776769316Z"}
```

You can see field `testfield`, which we add in transform section in VectorPipeline

# Upgrading

If you upgrade from a version before v0.7.0, read [Upgrading to v0.7.0](#upgrading-to-v070) first.

**Update the CRDs first — Helm does not upgrade them.** Helm installs the chart's `crds/` directory only on the first install and intentionally never touches it again on `helm upgrade`. New or changed CRD fields (and CRD schema fixes) therefore do not reach your cluster until you apply the CRDs yourself:

```sh
kubectl apply --server-side --force-conflicts -k "https://github.com/kaasops/vector-operator/config/crd?ref=<version-tag>"
```

Replace `<version-tag>` with the operator version you upgrade to (for example `v0.7.0`). With older CRDs, the resources that the chart creates can lose their new fields, such as `role` in `clustervectorpipeline`.

Then upgrade the operator to the same version with the values of your release. If they set `image.tag`, change it to the new version. Without `--version`, `helm upgrade` installs the latest chart. To upgrade to another release, add `--version` with the chart version whose `APP VERSION` is that release in `helm search repo vector-operator/ --versions`.

```sh
helm repo update
helm upgrade vector-operator vector-operator/vector-operator -f values.yaml -n NAMESPACE
```

If you installed with the manifests on this page, apply the ClusterRole from [Create RBAC](#create-rbac) again and set the image of the operator Deployment to the new version:

```sh
kubectl -n vector set image deployment/vector-operator vector-operator=kaasops/vector-operator:<version-tag>
```

Set new fields in your resources only after both steps, once the old operator pods are gone: an older operator drops the fields it does not know from a new VectorAggregator when it adds its finalizer. A resource created or changed within about a second of the CRD update can also reach the operator without the new fields. The operator keeps that view until the resource changes again or the operator restarts, and saves a new VectorAggregator without them when it adds its finalizer. If you apply the CRDs and your resources together, restart the operator after the CRD update, wait for the restart to finish, then apply the resources again from your original manifests:

```sh
kubectl -n NAMESPACE rollout restart deployment/vector-operator
kubectl -n NAMESPACE rollout status deployment/vector-operator
```

The default images of the event collector and of the checkpoint merger carry the operator version, so an upgrade rolls out the event collector pods and, with `--enable-checkpoint-migration`, the pods of every agent.

Skipping the CRD update can break the operator in subtle ways. For example, versions up to v0.4.1 shipped CRDs that declared the pipeline hash status field as `format: int32`; Kubernetes versions that enforce integer formats (observed on v1.36) reject status updates for pipelines whose hash exceeds the int32 range, and such pipelines can be silently left out of the generated vector config. v0.5.0 fixes the schema, but only if the updated CRDs are applied.

## Upgrading to v0.7.0

Before you upgrade, check the operator flags. From v0.7.0, `--watch-name` accepts only `vector`. With any other non-empty value, such as `vector-operator` from the commented example in `values.yaml` of earlier charts, the operator exits at startup with `-watch-name must be "vector"`. Change the value to `vector` or remove the flag from `args` in the values that you pass to `helm upgrade`. If that leaves the values empty, write `args: []`: with empty values, Helm 3 reuses the values of the previous release. For a manifest install, change `args` in the Deployment. With `--watch-name` the operator also needs `get` on `namespaces`, which the ClusterRole in `config/rbac` of earlier versions does not grant. See [Limiting the operator cache on large clusters](operator-flags.md#limiting-the-operator-cache-on-large-clusters).

From v0.7.0, the chart turns on leader election when `replicaCount` is above 1 or `leaderElection.enabled` is true. Leader election needs access to Leases, and the chart grants it only with `rbac.create: true`. If you manage the RBAC of the operator yourself, grant its ServiceAccount the permissions from `templates/leader-election-rbac.yaml` of the chart in the release namespace before you upgrade.

`spec.role` of `VectorPipeline` and `ClusterVectorPipeline` is available from v0.7.0. Update the CRDs before you set it. With older CRDs, `kubectl apply` rejects the field with `unknown field "spec.role"`. A pipeline stored without the field gets its role from the source types, so apply it again after the CRD update.

CRDs before v0.7.0 do not keep the `metadata` of claim templates, in `persistence.volumeClaimTemplates` of an aggregator and in `volumes[].ephemeral.volumeClaimTemplate`. With such CRDs, `kubectl apply` rejects these fields by default, and a client that does not validate fields saves the templates with empty `metadata`. Updating the CRDs does not bring it back, so apply such resources again from your original manifests after the CRD update. For an ephemeral volume, Kubernetes accepts only `labels` and `annotations` in this `metadata`, so drop other fields, such as `name`, before you apply the resource again.

With Helm 3, `helm upgrade` with the same values does not restore the fields that older CRDs dropped from the Vector and the ClusterVectorPipelines that the chart creates. To restore them, render these resources with `helm template` from the chart version of your release (add the same `--version` if you used one) and apply the output, for example for the Vector:

```sh
helm template vector-operator vector-operator/vector-operator -f values.yaml -n NAMESPACE -s templates/vector.yaml | kubectl apply --server-side --force-conflicts -f -
```

For the ClusterVectorPipelines, use `-s templates/clustervectorpipeline.yaml`.

Earlier versions could mark a pipeline invalid when its config check could not run, for example because of an API error. If neither the pipeline nor the Secrets it references through `spec.secret` change, the operator does not check it again unless `--enable-reconciliation-invalid-pipelines` is set, so such a pipeline stays invalid after the upgrade. To check it again, set or change the [force config check](force-configcheck.md) annotation on it.

From v0.7.0, a glob in `inputs` matches only the sources and transforms of its own pipeline, and refers to their default outputs. A component without a default output, such as an `opentelemetry` source or a `route` transform, has to be referenced as `name.*` or by a single output such as `name.logs`. Change such inputs before you upgrade. The operator does not check the pipeline again after the upgrade, so it stays valid, but the config of the Vector or aggregator that selects it fails the check. The operator then keeps the previous config and applies no changes of any pipeline to it until you fix the input. The reason is in the status of the Vector or aggregator. A glob also no longer matches the named outputs of a component that has a default output, such as `dropped` of a `remap` transform with `reroute_dropped`.

Before you roll the operator back to a version before v0.7.0, remove `spec.role` from your pipelines and check that they are still valid. An older operator ignores the field and infers the role from the source types. Without the field, a pipeline can move to the other role, become invalid or lose its OTLP Service ports, and you can see this before the rollback. An older operator also ignores `lifecycle` and `terminationGracePeriodSeconds` of aggregators. Earlier versions exit at startup on the `--leader-election-id` flag, which the chart adds when `leaderElection.enabled` is true or `replicaCount` is above 1, and on `--secret-rotation-poll-interval`. So roll back with `helm rollback` rather than by changing only the image, and pass the number of the revision with the earlier version from `helm history vector-operator -n NAMESPACE`: without a number, `helm rollback` returns to the previous revision, which can also be a v0.7.0 one. The rollback also returns the Vector and the ClusterVectorPipelines of the chart to that revision and deletes the ones added later. For a manifest install, remove these flags from `args` when you change the image back.

# Cleanup
These commands delete the namespaces of this guide and the operator CRDs. Deleting a CRD deletes every resource of its kind in the cluster, so run them only on a test cluster. If you created VectorAggregators, delete them first (see [How to uninstall VectorOperator](#how-to-uninstall-vectoroperator)). If you installed the operator with Helm, run `helm uninstall` next and skip the two `vector-operator` RBAC commands.
```bash
kubectl delete namespace test
kubectl delete namespace vector
kubectl delete clusterrole vector-operator
kubectl delete clusterrolebinding vector-operator
kubectl delete clusterrole sample-agent --ignore-not-found
kubectl delete clusterrolebinding sample-agent --ignore-not-found
kubectl delete crd vectors.observability.kaasops.io
kubectl delete crd vectorpipelines.observability.kaasops.io
kubectl delete crd clustervectorpipelines.observability.kaasops.io
kubectl delete crd vectoraggregators.observability.kaasops.io
kubectl delete crd clustervectoraggregators.observability.kaasops.io
```
