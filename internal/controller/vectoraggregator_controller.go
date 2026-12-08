/*
Copyright 2024.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"errors"
	"time"

	monitorv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	api_errors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/builder"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/predicate"
	"sigs.k8s.io/controller-runtime/pkg/source"

	"github.com/kaasops/vector-operator/internal/config"
	"github.com/kaasops/vector-operator/internal/config/configcheck"
	"github.com/kaasops/vector-operator/internal/pipeline"
	"github.com/kaasops/vector-operator/internal/utils/k8s"
	"github.com/kaasops/vector-operator/internal/vector/aggregator"

	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"

	"github.com/kaasops/vector-operator/api/v1alpha1"
)

const aggregatorFinalizerName = "vectoraggregator.observability.kaasops.io/finalizer"

// skippedServiceRetryDelay is how soon an aggregator with a skipped Service is reconciled again, to pick up an outside fix.
const skippedServiceRetryDelay = 5 * time.Minute

// VectorAggregatorReconciler reconciles a VectorAggregator object
type VectorAggregatorReconciler struct {
	client.Client
	Scheme *runtime.Scheme

	Clientset          *kubernetes.Clientset
	ConfigCheckTimeout time.Duration
	EventChan          chan event.GenericEvent

	// APIReader is an uncached read-only client (mgr.GetAPIReader()), used to resolve
	// pipeline secrets: reads go through it for freshness and independence from cache
	// scoping (namespace/label filters), not to keep secret payloads out of the
	// controller-runtime cache - Owns(&corev1.Secret{}) below already puts them there in
	// default mode.
	APIReader client.Reader
}

// +kubebuilder:rbac:groups=observability.kaasops.io,resources=vectoraggregators,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=observability.kaasops.io,resources=vectoraggregators/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=observability.kaasops.io,resources=vectoraggregators/finalizers,verbs=update

// +kubebuilder:rbac:groups="",resources=serviceaccounts,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=secrets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=services,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=pods,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="",resources=pods/log,verbs=get;list
// +kubebuilder:rbac:groups="",resources=namespaces,verbs=get;list;watch
// +kubebuilder:rbac:groups="",resources=nodes,verbs=list;watch
// +kubebuilder:rbac:groups="",resources=events,verbs=list;watch
// +kubebuilder:rbac:groups=apps,resources=deployments,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apps,resources=statefulsets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=autoscaling,resources=horizontalpodautoscalers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=policy,resources=poddisruptionbudgets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="rbac.authorization.k8s.io",resources=clusterrolebindings,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups="rbac.authorization.k8s.io",resources=clusterroles,verbs=get;list;watch;create;update;patch;delete

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the VectorAggregator object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.19.0/pkg/reconcile
func (r *VectorAggregatorReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := log.FromContext(ctx)
	log.Info("Start Reconcile VectorAggregator")

	if req.Namespace == "" { // cluster resources (ClusterRole and ClusterRoleBinding) don't have ns
		vectorAggregators, err := listVectorAggregators(ctx, r.Client)
		if err != nil {
			log.Error(err, "Failed to list vector aggregators instances")
			return ctrl.Result{}, err
		}
		filtered := make([]*v1alpha1.VectorAggregator, 0, len(vectorAggregators))
		for _, vector := range vectorAggregators {
			if vector.Name == req.Name {
				filtered = append(filtered, vector)
			}
		}
		return r.reconcileVectorAggregators(ctx, r.Client, r.Clientset, filtered...)
	}

	vectorCR := &v1alpha1.VectorAggregator{}
	err := r.Get(ctx, req.NamespacedName, vectorCR)
	if err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	setAggregatorTypeMetaIfNeeded(vectorCR)

	if vectorCR.IsBeingDeleted() {
		if controllerutil.ContainsFinalizer(vectorCR, aggregatorFinalizerName) {
			if err := r.deleteVectorAggregator(ctx, vectorCR); err != nil {
				if !api_errors.IsNotFound(err) {
					return ctrl.Result{}, err
				}
			}
			controllerutil.RemoveFinalizer(vectorCR, aggregatorFinalizerName)
			if err := r.Update(ctx, vectorCR); err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}

	if !vectorCR.HasFinalizer(aggregatorFinalizerName) {
		controllerutil.AddFinalizer(vectorCR, aggregatorFinalizerName)
		if err := r.Update(ctx, vectorCR); err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	return r.createOrUpdateVectorAggregator(ctx, r.Client, r.Clientset, vectorCR)
}

// SetupWithManager sets up the controller with the Manager.
func (r *VectorAggregatorReconciler) SetupWithManager(mgr ctrl.Manager) error {
	monitoringCRD, err := k8s.ResourceExists(r.Clientset.DiscoveryClient, monitorv1.SchemeGroupVersion.String(), monitorv1.PodMonitorsKind)
	if err != nil {
		return err
	}

	builder := ctrl.NewControllerManagedBy(mgr).
		For(&v1alpha1.VectorAggregator{}, builder.WithPredicates(predicate.GenerationChangedPredicate{})).
		WatchesRawSource(source.Channel(r.EventChan, &handler.EnqueueRequestForObject{})).
		Owns(&appsv1.Deployment{}).
		Owns(&appsv1.StatefulSet{}).
		Owns(&corev1.Service{}).
		Owns(&corev1.Secret{}).
		Owns(&corev1.ConfigMap{}).
		Owns(&corev1.ServiceAccount{}).
		Owns(&rbacv1.ClusterRole{}).
		Owns(&rbacv1.ClusterRoleBinding{}).
		Owns(&autoscalingv2.HorizontalPodAutoscaler{})

	if monitoringCRD {
		builder.Owns(&monitorv1.PodMonitor{})
	}

	if err = builder.Complete(r); err != nil {
		return err
	}
	return nil
}

func listVectorAggregators(ctx context.Context, client client.Client) (vectors []*v1alpha1.VectorAggregator, err error) {
	vectorList := v1alpha1.VectorAggregatorList{}
	err = client.List(ctx, &vectorList)
	if err != nil {
		return nil, err
	}
	for _, v := range vectorList.Items {
		setAggregatorTypeMetaIfNeeded(&v)
		vectors = append(vectors, &v)
	}
	return vectors, nil
}

func (r *VectorAggregatorReconciler) createOrUpdateVectorAggregator(ctx context.Context, client client.Client, clientset *kubernetes.Clientset, v *v1alpha1.VectorAggregator) (ctrl.Result, error) {
	log := log.FromContext(ctx).WithValues("VectorAggregator", v.Name)

	// A terminating namespace rejects new content, so reconciling into it only produces
	// errors and requeues that starve the (serial) worker until the namespace is gone.
	if terminating, err := k8s.NamespaceIsTerminating(ctx, client, v.Namespace); err != nil {
		return ctrl.Result{}, err
	} else if terminating {
		log.Info("Skip reconcile: namespace is terminating or gone", "namespace", v.Namespace)
		return ctrl.Result{}, nil
	}

	vaCtrl := aggregator.NewController(v, client, clientset)
	// The write-order gate reads through this, never through the cached client -
	// see the Controller field's own doc comment.
	vaCtrl.APIReader = r.APIReader

	secretGetter := pipelineSecretGetter(r.APIReader, ctx)

	// resolveWorkloadPipelines also attributes any secret flat-key collision among the
	// selected pipelines to the younger one instead of letting BuildAggregatorConfig
	// fail the whole build below. reinstateCandidates' statuses are finalized further
	// down, only once the build (and configcheck, if enabled) actually succeed - see
	// reinstatePipelines' doc comment.
	pipelines, reinstateCandidates, err := resolveWorkloadPipelines(ctx, vaCtrl.Client, secretGetter, pipeline.FilterPipelines{
		Scope:     pipeline.NamespacedPipeline,
		Selector:  v.Spec.Selector,
		Role:      v1alpha1.VectorPipelineRoleAggregator,
		Namespace: vaCtrl.Namespace,
	}, "VectorAggregator", v.Namespace, v.Name, vaCtrl.SecretAssetsPrototype())
	if err != nil {
		return ctrl.Result{}, err
	}

	// pipelines is the correct, deterministic target set. planSecretAssetsBridge may
	// hold back a subset (waitingPipelines) if staging their values alongside
	// whatever the assets Secret currently, unprunably holds would itself overflow
	// corev1.MaxSecretSize - see its doc comment and docs/secrets.md's "transitions
	// that would themselves overflow" section.
	existingAssets, err := vaCtrl.ExistingSecretAssets(ctx)
	if err != nil {
		return ctrl.Result{}, err
	}
	bridgeDataPerVariant, bridgePipelines, waitingPipelines, err := planSecretAssetsBridge(ctx, secretGetter, vaCtrl.SecretAssetsPrototype(), pipelines, existingAssets)
	if err != nil {
		return ctrl.Result{}, err
	}
	if err := markWaitingPipelines(ctx, vaCtrl.Client, waitingPipelines, "VectorAggregator", v.Namespace, v.Name); err != nil {
		return ctrl.Result{}, err
	}
	reinstateCandidates = intersectPipelinesByKey(reinstateCandidates, bridgePipelines)

	cfg, err := config.BuildAggregatorConfig(config.VectorConfigParams{
		AggregatorName:       vaCtrl.Name,
		ApiEnabled:           vaCtrl.Spec.Api.Enabled,
		PlaygroundEnabled:    vaCtrl.Spec.Api.Playground,
		InternalMetrics:      vaCtrl.Spec.InternalMetrics,
		ExpireMetricsSecs:    vaCtrl.Spec.ExpireMetricsSecs,
		PipelineSecretGetter: secretGetter,
	}, bridgePipelines...)
	if err != nil {
		if err := vaCtrl.SetFailedStatus(ctx, err.Error()); err != nil {
			return ctrl.Result{}, err
		}
		log.Error(err, "Build config failed")
		return ctrl.Result{}, nil
	}

	byteCfg, err := cfg.MarshalJSON()
	if err != nil {
		return ctrl.Result{}, err
	}
	cfgHash, err := configcheck.Hash(byteCfg, &vaCtrl.Spec.VectorCommon)
	if err != nil {
		return ctrl.Result{}, err
	}

	// configUnchanged tells us whether the config about to be (re-)written is
	// byte-identical to the one ALREADY ACTUALLY PUBLISHED on the cluster - see the
	// agent's identical PublishedConfigMatches for why a status hash is not safe
	// enough for this specific, safety-critical decision.
	configUnchanged, err := vaCtrl.PublishedConfigMatches(ctx, byteCfg)
	if err != nil {
		return ctrl.Result{}, err
	}

	if !vaCtrl.Spec.ConfigCheck.Disabled {
		if vaCtrl.Status.LastAppliedConfigHash == nil || *vaCtrl.Status.LastAppliedConfigHash != cfgHash {
			reason, err := configcheck.New(
				byteCfg,
				vaCtrl.Client,
				vaCtrl.ClientSet,
				&vaCtrl.Spec.VectorCommon,
				vaCtrl.Name,
				vaCtrl.Namespace,
				r.ConfigCheckTimeout,
				configcheck.ConfigCheckInitiatorVector,
				cfg.SecretAssets(),
			).Run(ctx)
			if err != nil {
				if errors.Is(err, configcheck.ErrValidation) {
					if err := vaCtrl.SetFailedStatus(ctx, reason); err != nil {
						return ctrl.Result{}, err
					}
					log.Error(err, "Invalid config")
					return ctrl.Result{}, nil
				}
				if errors.Is(err, configcheck.ErrConfigcheckSkipped) {
					// namespace is terminating; the aggregator is on its way out, nothing to do
					log.Info("ConfigCheck skipped, namespace is terminating")
					return ctrl.Result{}, nil
				}
				return ctrl.Result{}, err
			}
		}
	}

	vaCtrl.ConfigBytes = byteCfg
	vaCtrl.Config = cfg

	// See vector_controller.go's identical branch for the full rationale, including
	// secretAssetsPruneDecision's grace period and assetsWouldDropAKey's zero-churn
	// fast path. The aggregator has only one assets Secret variant (no checkpoint
	// migration), so there is only ever one entry and no cross-variant check is needed.
	targetAssets := cfg.SecretAssets()
	var prune bool
	var requeueAfter time.Duration
	if assetsWouldDropAKey(existingAssets, targetAssets) {
		prune, requeueAfter = secretAssetsPruneDecision(configUnchanged, vaCtrl.Status.LastConfigPublishedAt)
	} else {
		prune = true
	}
	if prune {
		vaCtrl.SecretAssets = targetAssets
	} else {
		vaCtrl.SecretAssets = bridgeDataPerVariant[0]
	}

	if err := vaCtrl.EnsureVectorAggregator(ctx, !configUnchanged); err != nil {
		return ctrl.Result{}, err
	}

	// Only now - after EnsureVectorAggregator has actually published the config and
	// assets these candidates' references depend on - is it safe to mark them valid
	// again (see reinstatePipelines' doc comment).
	if err := reinstatePipelines(ctx, vaCtrl.Client, reinstateCandidates); err != nil {
		return ctrl.Result{}, err
	}

	if err := vaCtrl.SetSuccessStatus(ctx, &cfgHash, vaCtrl.Config.GetGlobalConfigHash(), !configUnchanged); err != nil {
		return ctrl.Result{}, err
	}

	// See vector_controller.go's identical return for why a pending grace period must
	// be requeued explicitly.
	return ctrl.Result{RequeueAfter: withSkippedServiceRetry(requeueAfter, vaCtrl.HasSkippedServices())}, nil
}

// withSkippedServiceRetry returns requeueAfter, brought forward to skippedServiceRetryDelay while a Service is skipped.
func withSkippedServiceRetry(requeueAfter time.Duration, skipped bool) time.Duration {
	if skipped && (requeueAfter == 0 || requeueAfter > skippedServiceRetryDelay) {
		return skippedServiceRetryDelay
	}
	return requeueAfter
}

func (r *VectorAggregatorReconciler) reconcileVectorAggregators(ctx context.Context, c client.Client, clientset *kubernetes.Clientset, aggregators ...*v1alpha1.VectorAggregator) (ctrl.Result, error) {
	if len(aggregators) == 0 {
		return ctrl.Result{}, nil
	}

	var result ctrl.Result
	for _, ag := range aggregators {
		if ag.DeletionTimestamp != nil {
			continue
		}
		res, err := r.createOrUpdateVectorAggregator(ctx, c, clientset, ag)
		if err != nil {
			return ctrl.Result{}, err
		}
		// Keep the earliest retry any of them asked for.
		if res.RequeueAfter > 0 && (result.RequeueAfter == 0 || res.RequeueAfter < result.RequeueAfter) {
			result.RequeueAfter = res.RequeueAfter
		}
	}
	return result, nil
}

func (r *VectorAggregatorReconciler) deleteVectorAggregator(ctx context.Context, v *v1alpha1.VectorAggregator) error {
	return aggregator.NewController(v, r.Client, r.Clientset).DeleteVectorAggregator(ctx)
}

func setAggregatorTypeMetaIfNeeded(cr *v1alpha1.VectorAggregator) {
	// https://github.com/kubernetes/kubernetes/issues/80609
	if cr.Kind == "" || cr.APIVersion == "" {
		cr.Kind = "VectorAggregator"
		cr.APIVersion = "observability.kaasops.io/v1alpha1"
	}
}
