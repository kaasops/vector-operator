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

The command must display existing helm chart e.g.
```
NAME                            CHART VERSION   APP VERSION     DESCRIPTION                            
vector-operator/vector-operator 0.0.6           v0.0.6          A Helm chart to install Vector Operator
```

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

Upgrade the operator with Helm as usual:

```sh
helm repo update
helm upgrade vector-operator vector-operator/vector-operator -n NAMESPACE
```

**Then update the CRDs — Helm does not upgrade them.** Helm installs the chart's `crds/` directory only on the first install and intentionally never touches it again on `helm upgrade`. New or changed CRD fields (and CRD schema fixes) therefore do not reach your cluster until you apply the CRDs yourself:

```sh
kubectl apply --server-side --force-conflicts -k "https://github.com/kaasops/vector-operator/config/crd?ref=<version-tag>"
```

Replace `<version-tag>` with the operator version you upgraded to (for example `v0.5.0`).

A resource created or changed within about a second of the CRD update can reach the operator without the new fields, and the operator keeps that view until the resource changes again or the operator restarts. If you apply the CRDs and your resources together, restart the operator after the CRD update:

```sh
kubectl -n NAMESPACE rollout restart deployment/vector-operator
```

`spec.role` of `VectorPipeline` and `ClusterVectorPipeline` is available from v0.7.0. Update the CRDs before you set it. With older CRDs, `kubectl apply` rejects the field with `unknown field "spec.role"`. A pipeline stored without the field gets its role from the source types, so apply it again after the CRD update.

Before you roll the operator back to a version before v0.7.0, remove `spec.role` from your pipelines and check that they are still valid. An older operator ignores the field and infers the role from the source types. Without the field, a pipeline can move to the other role, become invalid or lose its OTLP Service ports, and you can see this before the rollback.

Skipping the CRD update can break the operator in subtle ways. For example, versions up to v0.4.1 shipped CRDs that declared the pipeline hash status field as `format: int32`; Kubernetes versions that enforce integer formats (observed on v1.36) reject status updates for pipelines whose hash exceeds the int32 range, and such pipelines are silently excluded from the generated vector config. v0.5.0 fixes the schema, but only if the updated CRDs are applied.

# Cleanup
These commands delete the namespaces of this guide and the operator CRDs. Deleting a CRD deletes every resource of its kind in the cluster, so run them only on a test cluster. If you installed the operator with Helm, run `helm uninstall` first and skip the two `vector-operator` RBAC commands.
```bash
kubectl delete namespace test
kubectl delete namespace vector
kubectl delete clusterrole vector-operator
kubectl delete clusterrolebinding vector-operator
kubectl delete clusterrole sample-agent --ignore-not-found
kubectl delete clusterrolebinding sample-agent --ignore-not-found
kubectl delete -f config/crd/bases/observability.kaasops.io_vectors.yaml
kubectl delete -f config/crd/bases/observability.kaasops.io_vectorpipelines.yaml
kubectl delete -f config/crd/bases/observability.kaasops.io_clustervectorpipelines.yaml
kubectl delete -f config/crd/bases/observability.kaasops.io_vectoraggregators.yaml
kubectl delete -f config/crd/bases/observability.kaasops.io_clustervectoraggregators.yaml
```
