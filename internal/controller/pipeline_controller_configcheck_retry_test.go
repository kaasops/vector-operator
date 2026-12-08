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
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/kaasops/vector-operator/api/v1alpha1"
	"github.com/kaasops/vector-operator/internal/config/configcheck"
	"github.com/kaasops/vector-operator/internal/pipeline"
	"github.com/kaasops/vector-operator/internal/utils/k8s"
)

// A config check can end without a verdict on the config: the API refuses a call, the
// pod disappears, the watch breaks. That says nothing about the spec, so the pipeline
// must not keep it the way it keeps a verdict. envtest has no kubelet: a check that gets
// as far as waiting for its pod times out, unless the test reports the pod's state itself.
var _ = Describe("Pipeline config check that could not run", func() {
	createNamespace := func(ns string) {
		Expect(k8sClient.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}})).To(Succeed())
		DeferCleanup(func() { _ = k8sClient.Delete(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}) })
	}

	create := func(obj client.Object) {
		Expect(k8sClient.Create(ctx, obj)).To(Succeed())
		DeferCleanup(func() { _ = k8sClient.Delete(ctx, obj) })
	}

	spec := func(sources string) v1alpha1.VectorPipelineSpec {
		return v1alpha1.VectorPipelineSpec{
			Sources: &runtime.RawExtension{Raw: []byte(sources)},
			Sinks:   &runtime.RawExtension{Raw: []byte(`{"out": {"type": "blackhole", "inputs": ["in"]}}`)},
		}
	}

	newReconciler := func(funcs interceptor.Funcs) *PipelineReconciler {
		watchClient, err := client.NewWithWatch(cfg, client.Options{Scheme: k8sClient.Scheme()})
		Expect(err).NotTo(HaveOccurred())
		return &PipelineReconciler{
			Client:                          interceptor.NewClient(watchClient, funcs),
			Scheme:                          k8sClient.Scheme(),
			Clientset:                       clientset,
			ConfigCheckTimeout:              time.Second,
			VectorAgentEventCh:              make(chan event.GenericEvent, 10),
			VectorAggregatorsEventCh:        make(chan event.GenericEvent, 10),
			ClusterVectorAggregatorsEventCh: make(chan event.GenericEvent, 10),
			APIReader:                       k8sClient,
			SecretIndex:                     pipeline.NewSecretIndex(),
		}
	}

	reconcileOnce := func(r *PipelineReconciler, p pipeline.Pipeline) (reconcile.Result, error) {
		return r.Reconcile(context.Background(), reconcile.Request{NamespacedName: client.ObjectKeyFromObject(p)})
	}

	statusOf := func(p pipeline.Pipeline) pipeline.Pipeline {
		got := p.DeepCopyObject().(pipeline.Pipeline)
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(p), got)).To(Succeed())
		return got
	}

	// checkPods counts config checks that got as far as creating their pod, and refuses
	// the first `refuse` of them the way an overloaded API server does.
	checkPods := func(attempts *atomic.Int32, refuse int32) interceptor.Funcs {
		return interceptor.Funcs{
			Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
				if _, ok := obj.(*corev1.Pod); ok && attempts.Add(1) <= refuse {
					return apierrors.NewTooManyRequests("simulated API overload", 1)
				}
				return c.Create(ctx, obj, opts...)
			},
		}
	}

	// reportCheckPod waits for the config check pod in ns and reports it in the state set
	// gives it.
	reportCheckPod := func(ns string, set func(*corev1.Pod)) {
		Eventually(func(g Gomega) {
			pods := &corev1.PodList{}
			g.Expect(k8sClient.List(ctx, pods, client.InNamespace(ns))).To(Succeed())
			g.Expect(pods.Items).To(HaveLen(1))
			set(&pods.Items[0])
			g.Expect(k8sClient.Status().Update(ctx, &pods.Items[0])).To(Succeed())
		}, 10*time.Second, 50*time.Millisecond).Should(Succeed())
	}

	// unstartable reports the container as unable to start, which the check takes as a verdict.
	unstartable := func(pod *corev1.Pod) {
		pod.Status.ContainerStatuses = []corev1.ContainerStatus{{
			Name:  pod.Spec.Containers[0].Name,
			Image: pod.Spec.Containers[0].Image,
			State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{
				Reason:  "CreateContainerConfigError",
				Message: "simulated missing secret",
			}},
		}}
	}

	// readsBehind answers VectorPipeline reads with what cache holds, if it holds anything,
	// the way the manager's cache does until it has seen a status write.
	readsBehind := func(cache *atomic.Pointer[v1alpha1.VectorPipeline]) interceptor.Funcs {
		return interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if vp, ok := obj.(*v1alpha1.VectorPipeline); ok {
					if stale := cache.Load(); stale != nil {
						stale.DeepCopyInto(vp)
						return nil
					}
				}
				return c.Get(ctx, key, obj, opts...)
			},
		}
	}

	web := spec(`{"in": {"type": "http_server", "address": "0.0.0.0:8080"}}`)
	missingSecret := spec(`{"in": {"type": "http_server", "address": "SECRET[web.address]"}}`)
	missingSecret.Secret = map[string]v1alpha1.PipelineSecretBackend{"web": {Type: "kubernetes_secret", Name: "missing"}}

	type statusPatchCase struct {
		spec      v1alpha1.VectorPipelineSpec
		setPod    func(*corev1.Pod)
		refusePod bool
		reason    string
	}
	DescribeTable("includes the whole check outcome in each pipeline status patch",
		func(ns string, tc statusPatchCase) {
			createNamespace(ns)
			create(&v1alpha1.VectorAggregator{ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: ns}})
			vp := &v1alpha1.VectorPipeline{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns}, Spec: tc.spec}
			create(vp)

			var patches [][]byte
			funcs := interceptor.Funcs{
				SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
					if _, ok := obj.(pipeline.Pipeline); ok && sub == "status" {
						data, err := patch.Data(obj)
						if err != nil {
							return err
						}
						patches = append(patches, data)
					}
					return c.SubResource(sub).Patch(ctx, obj, patch, opts...)
				},
			}
			if tc.refusePod {
				funcs.Create = checkPods(new(atomic.Int32), 1).Create
			}
			r := newReconciler(funcs)
			if tc.setPod != nil {
				r.ConfigCheckTimeout = 30 * time.Second
				go func() {
					defer GinkgoRecover()
					reportCheckPod(ns, tc.setPod)
				}()
			}

			_, err := reconcileOnce(r, vp)
			if tc.refusePod {
				Expect(err).To(MatchError(errCheckNotRun))
			} else {
				Expect(err).NotTo(HaveOccurred())
			}
			Expect(patches).NotTo(BeEmpty())
			for _, data := range patches {
				var patch struct {
					Status map[string]json.RawMessage `json:"status"`
				}
				Expect(json.Unmarshal(data, &patch)).To(Succeed())
				for _, key := range []string{"configCheckResult", "reason", "LastAppliedPipelineHash", "relatedSecretsHash"} {
					Expect(patch.Status).To(HaveKey(key), "patch: %s", data)
				}
			}
			got := statusOf(vp)
			if tc.reason == "" {
				Expect(got.IsValid()).To(BeTrue())
			} else {
				Expect(got.GetReason()).To(HaveValue(ContainSubstring(tc.reason)))
			}
		},
		Entry("when a Secret cannot be read", "cc-patch-secret",
			statusPatchCase{spec: missingSecret, reason: "failed to get secret"}),
		Entry("when the spec cannot be parsed", "cc-patch-spec",
			statusPatchCase{spec: spec(`{"in": "invalid"}`), reason: "Failed to unmarshal vector pipeline"}),
		Entry("when the role cannot be inferred", "cc-patch-role",
			statusPatchCase{spec: spec(`{"in": {"type": "unknown"}}`), reason: "unsupported type"}),
		Entry("when the check cannot run", "cc-patch-refused",
			statusPatchCase{spec: web, refusePod: true, reason: "simulated API overload"}),
		Entry("when the check fails", "cc-patch-verdict",
			statusPatchCase{spec: web, setPod: unstartable, reason: "simulated missing secret"}),
		Entry("when the check passes", "cc-patch-passed",
			statusPatchCase{spec: web, setPod: func(pod *corev1.Pod) { pod.Status.Phase = corev1.PodSucceeded }}),
	)

	DescribeTable("runs the check again after the API refused it",
		func(ns string, workload client.Object, p pipeline.Pipeline) {
			createNamespace(ns)
			create(workload)
			create(p)
			var attempts atomic.Int32
			r := newReconciler(checkPods(&attempts, 1))

			result, err := reconcileOnce(r, p)
			Expect(err).To(MatchError(ContainSubstring("simulated API overload")),
				"the error return is what makes controller-runtime retry")
			Expect(result).To(BeZero())
			got := statusOf(p)
			Expect(got.GetConfigCheckResult()).To(HaveValue(BeFalse()), "an unchecked spec stays out of the config")
			Expect(got.GetReason()).To(HaveValue(ContainSubstring("simulated API overload")))
			Expect(got.GetLastAppliedPipeline()).To(BeNil(), "the spec was not checked")

			_, _ = reconcileOnce(r, p)
			Expect(attempts.Load()).To(Equal(int32(2)), "the retry must run the check, not skip an unchanged spec")
		},
		Entry("agent", "cc-refused-agent",
			&v1alpha1.Vector{
				ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "cc-refused-agent"},
				Spec:       v1alpha1.VectorSpec{Agent: &v1alpha1.VectorAgent{}},
			},
			&v1alpha1.VectorPipeline{
				ObjectMeta: metav1.ObjectMeta{Name: "logs", Namespace: "cc-refused-agent"},
				Spec:       spec(`{"in": {"type": "kubernetes_logs"}}`),
			}),
		Entry("aggregator", "cc-refused-aggregator",
			&v1alpha1.VectorAggregator{ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: "cc-refused-aggregator"}},
			&v1alpha1.VectorPipeline{
				ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "cc-refused-aggregator"},
				Spec:       spec(`{"in": {"type": "http_server", "address": "0.0.0.0:8080"}}`),
			}),
		Entry("cluster aggregator", "cc-refused-cluster",
			&v1alpha1.ClusterVectorAggregator{
				ObjectMeta: metav1.ObjectMeta{Name: "cc-refused-cluster"},
				Spec:       v1alpha1.ClusterVectorAggregatorSpec{ResourceNamespace: "cc-refused-cluster"},
			},
			&v1alpha1.ClusterVectorPipeline{
				ObjectMeta: metav1.ObjectMeta{Name: "cc-refused-cluster"},
				Spec:       spec(`{"in": {"type": "vector", "address": "0.0.0.0:6000"}}`),
			}),
	)

	// The spec hash a valid pipeline keeps from its last check matches the spec, and a
	// Secret change alone records the new Secret hash: unless the refused check clears
	// the spec hash, the retry finds nothing changed and skips the check for good.
	It("runs the check again for a valid pipeline whose Secret changed", func() {
		ns := "cc-refused-secret"
		createNamespace(ns)
		agg := &v1alpha1.VectorAggregator{
			ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: ns},
			Spec: v1alpha1.VectorAggregatorSpec{VectorAggregatorCommon: v1alpha1.VectorAggregatorCommon{
				VectorCommon: v1alpha1.VectorCommon{ConfigCheck: v1alpha1.ConfigCheck{Disabled: true}},
			}},
		}
		create(agg)
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: ns},
			Data:       map[string][]byte{"user": []byte("u1")},
		}
		create(secret)
		vp := &v1alpha1.VectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: "es", Namespace: ns},
			Spec: v1alpha1.VectorPipelineSpec{
				Secret:  map[string]v1alpha1.PipelineSecretBackend{"es": {Type: "kubernetes_secret", Name: "creds"}},
				Sources: &runtime.RawExtension{Raw: []byte(`{"in": {"type": "http_server", "address": "0.0.0.0:8080"}}`)},
				Sinks: &runtime.RawExtension{Raw: []byte(
					`{"out": {"type": "elasticsearch", "inputs": ["in"], "auth": {"user": "SECRET[es.user]"}}}`,
				)},
			},
		}
		create(vp)
		var attempts atomic.Int32
		r := newReconciler(checkPods(&attempts, 1))

		By("the pipeline is valid while its workload skips the check")
		_, err := reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(statusOf(vp).GetConfigCheckResult()).To(HaveValue(BeTrue()))
		oldSecret := statusOf(vp).GetRelatedSecretsHash()
		Expect(oldSecret).NotTo(BeNil())

		By("the workload checks again, the Secret changes, and the API refuses the check")
		agg.Spec.ConfigCheck.Disabled = false
		Expect(k8sClient.Update(ctx, agg)).To(Succeed())
		secret.Data["user"] = []byte("u2")
		Expect(k8sClient.Update(ctx, secret)).To(Succeed())
		_, err = reconcileOnce(r, vp)
		Expect(err).To(MatchError(ContainSubstring("simulated API overload")))
		Expect(attempts.Load()).To(Equal(int32(1)))
		got := statusOf(vp)
		Expect(got.GetConfigCheckResult()).To(HaveValue(BeFalse()))
		Expect(got.GetLastAppliedPipeline()).To(BeNil(), "the spec is no longer the checked one")
		newSecret := got.GetRelatedSecretsHash()
		Expect(newSecret).NotTo(BeNil())
		Expect(*newSecret).NotTo(Equal(*oldSecret), "the status keeps the hash of the Secret as it is now")

		By("the retry runs the check, though neither the spec nor the Secret changed since")
		r.ConfigCheckTimeout = 30 * time.Second
		go func() {
			defer GinkgoRecover()
			reportCheckPod(ns, func(pod *corev1.Pod) {
				var volume corev1.Volume
				Expect(pod.Spec.Volumes).To(ContainElement(HaveField("Name", k8s.SecretAssetsVolumeName), &volume))
				Expect(volume.Secret).NotTo(BeNil())
				Expect(pod.Spec.Containers[0].VolumeMounts).To(ContainElement(HaveField("Name", volume.Name)))
				assets := &corev1.Secret{}
				key := client.ObjectKey{Namespace: pod.Namespace, Name: volume.Secret.SecretName}
				Expect(k8sClient.Get(ctx, key, assets)).To(Succeed())
				Expect(assets.Data).To(HaveKeyWithValue("cc_refused_secret_es_es_user", []byte("u2")))
				pod.Status.Phase = corev1.PodSucceeded
			})
		}()
		_, err = reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(attempts.Load()).To(Equal(int32(2)))
		got = statusOf(vp)
		Expect(got.GetConfigCheckResult()).To(HaveValue(BeTrue()))
		Expect(got.GetReason()).To(BeNil())
		hash, err := pipeline.GetPipelineHash(got)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.GetLastAppliedPipeline()).To(Equal(hash))
		Expect(got.GetRelatedSecretsHash()).To(Equal(newSecret))

		By("the check removes its Secrets, the one with the Secret's values too")
		left := &corev1.SecretList{}
		Expect(k8sClient.List(ctx, left, client.InNamespace(ns),
			client.MatchingLabels{k8s.NameLabelKey: "vector-configcheck"})).To(Succeed())
		Expect(left.Items).To(BeEmpty())

		By("the next reconcile finds the Secret as the check left it")
		result, err := reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(BeZero())
		Expect(attempts.Load()).To(Equal(int32(2)))
		got = statusOf(vp)
		Expect(got.GetConfigCheckResult()).To(HaveValue(BeTrue()))
		Expect(got.GetReason()).To(BeNil())
	})

	// Another writer can record a result while the check runs: a workload controller, or
	// the previous reconcile when the cache had not shown its write yet. A hash that writer
	// recorded must not stay next to the failure, and the retry must not take it from a
	// cache that has seen that writer but not the failure.
	It("runs the check again over a hash another writer recorded while the check ran", func() {
		ns := "cc-concurrent"
		createNamespace(ns)
		create(&v1alpha1.VectorAggregator{ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: ns}})
		vp := &v1alpha1.VectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns},
			Spec:       spec(`{"in": {"type": "http_server", "address": "0.0.0.0:8080"}}`),
		}
		create(vp)
		var attempts atomic.Int32
		var cache atomic.Pointer[v1alpha1.VectorPipeline]
		recorded := &v1alpha1.VectorPipeline{}
		refuse := checkPods(&attempts, 1)
		funcs := readsBehind(&cache)
		funcs.Create = func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if _, ok := obj.(*corev1.Pod); ok && attempts.Load() == 0 {
				other := &v1alpha1.VectorPipeline{}
				if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(vp), other); err != nil {
					return err
				}
				if err := pipeline.SetSuccessStatus(ctx, k8sClient, other, other.DeepCopy()); err != nil {
					return err
				}
				if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(vp), recorded); err != nil {
					return err
				}
			}
			return refuse.Create(ctx, c, obj, opts...)
		}
		r := newReconciler(funcs)

		_, err := reconcileOnce(r, vp)
		Expect(err).To(MatchError(ContainSubstring("simulated API overload")))
		Expect(statusOf(vp).GetLastAppliedPipeline()).To(BeNil())

		cache.Store(recorded)
		_, _ = reconcileOnce(r, vp)
		Expect(attempts.Load()).To(Equal(int32(2)), "the retry must run the check, not skip the spec as checked")
	})

	// A retry can start before the manager's cache shows the status its failed attempt
	// wrote. Working from the older status, it would patch a passed check over a result
	// that status already had, and the result would not reach the API.
	It("keeps a check the retry passed while the cache still showed the old spec as valid", func() {
		ns := "cc-stale"
		createNamespace(ns)
		agg := &v1alpha1.VectorAggregator{
			ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: ns},
			Spec: v1alpha1.VectorAggregatorSpec{VectorAggregatorCommon: v1alpha1.VectorAggregatorCommon{
				VectorCommon: v1alpha1.VectorCommon{ConfigCheck: v1alpha1.ConfigCheck{Disabled: true}},
			}},
		}
		create(agg)
		vp := &v1alpha1.VectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns},
			Spec:       spec(`{"in": {"type": "http_server", "address": "0.0.0.0:8080"}}`),
		}
		create(vp)
		var attempts atomic.Int32
		var cache atomic.Pointer[v1alpha1.VectorPipeline]
		funcs := readsBehind(&cache)
		funcs.Create = checkPods(&attempts, 1).Create
		r := newReconciler(funcs)
		r.ConfigCheckTimeout = 30 * time.Second
		reads := &pipelineReads{Reader: k8sClient}
		r.APIReader = reads

		By("the pipeline is valid while its workload skips the check")
		_, err := reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(statusOf(vp).GetConfigCheckResult()).To(HaveValue(BeTrue()))

		By("the spec changes, and the API refuses the check")
		agg.Spec.ConfigCheck.Disabled = false
		Expect(k8sClient.Update(ctx, agg)).To(Succeed())
		edited := statusOf(vp).(*v1alpha1.VectorPipeline)
		edited.Spec = spec(`{"in": {"type": "http_server", "address": "0.0.0.0:9090"}}`)
		Expect(k8sClient.Update(ctx, edited)).To(Succeed())
		cache.Store(statusOf(vp).(*v1alpha1.VectorPipeline))
		_, err = reconcileOnce(r, vp)
		Expect(err).To(MatchError(ContainSubstring("simulated API overload")))

		By("the retry passes the check")
		go func() {
			defer GinkgoRecover()
			reportCheckPod(ns, func(pod *corev1.Pod) { pod.Status.Phase = corev1.PodSucceeded })
		}()
		_, err = reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		got := statusOf(vp)
		Expect(got.GetConfigCheckResult()).To(HaveValue(BeTrue()))
		hash, err := pipeline.GetPipelineHash(got)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.GetLastAppliedPipeline()).To(Equal(hash))
		Expect(reads.n.Load()).To(Equal(int32(1)), "only the retry reads the pipeline past the cache")

		By("the next reconcile reads the cache again")
		cache.Store(nil)
		_, err = reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(reads.n.Load()).To(Equal(int32(1)))
	})

	It("keeps the corrected spec's verdict when a Secret event sees an older pipeline", func() {
		ns := "cc-stale-spec"
		createNamespace(ns)
		create(&v1alpha1.VectorAggregator{ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: ns}})
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "creds", Namespace: ns},
			Data:       map[string][]byte{"user": []byte("u1")},
		}
		create(secret)
		vp := &v1alpha1.VectorPipeline{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns}, Spec: web}
		vp.Spec.Secret = map[string]v1alpha1.PipelineSecretBackend{"es": {Type: "kubernetes_secret", Name: secret.Name}}
		vp.Spec.Sinks = &runtime.RawExtension{Raw: []byte(`{"out":{"type":"elasticsearch","inputs":["in"],"auth":{"user":"SECRET[es.user]"}}}`)}
		create(vp)

		var cache atomic.Pointer[v1alpha1.VectorPipeline]
		var attempts atomic.Int32
		refuse := checkPods(&attempts, 1)
		funcs := readsBehind(&cache)
		funcs.Create = func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if err := refuse.Create(ctx, c, obj, opts...); err != nil {
				return err
			}
			if pod, ok := obj.(*corev1.Pod); ok {
				// Stand in for the kubelet: only the corrected config can start.
				config := &corev1.Secret{}
				if err := c.Get(ctx, client.ObjectKeyFromObject(pod), config); err != nil {
					return err
				}
				if bytes.Contains(config.Data["config.json"], []byte("0.0.0.0:9090")) {
					pod.Status.Phase = corev1.PodSucceeded
				} else {
					unstartable(pod)
				}
				return c.Status().Update(ctx, pod)
			}
			return nil
		}
		r := newReconciler(funcs)
		r.ConfigCheckTimeout = 30 * time.Second

		By("the API refuses the first pod and the cache sees the unchecked spec")
		_, err := reconcileOnce(r, vp)
		Expect(err).To(MatchError(ContainSubstring("simulated API overload")))
		unchecked := statusOf(vp).(*v1alpha1.VectorPipeline)
		Expect(unchecked.GetConfigCheckResult()).To(HaveValue(BeFalse()))
		Expect(unchecked.GetLastAppliedPipeline()).To(BeNil())
		cache.Store(unchecked)

		By("the retry passes the corrected spec with the rotated Secret")
		edited := unchecked.DeepCopy()
		edited.Spec.Sources = &runtime.RawExtension{Raw: []byte(`{"in":{"type":"http_server","address":"0.0.0.0:9090"}}`)}
		Expect(k8sClient.Update(ctx, edited)).To(Succeed())
		secret.Data["user"] = []byte("u2")
		Expect(k8sClient.Update(ctx, secret)).To(Succeed())
		hash, err := pipeline.GetPipelineHash(edited)
		Expect(err).NotTo(HaveOccurred())
		_, err = reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		passed := statusOf(vp).(*v1alpha1.VectorPipeline)
		Expect(passed.GetConfigCheckResult()).To(HaveValue(BeTrue()))
		Expect(passed.GetLastAppliedPipeline()).To(Equal(hash))

		By("the Secret event arrives while the cache still holds the unchecked spec")
		requests := r.mapSecretToPipelines(ctx, secret)
		Expect(requests).To(ConsistOf(reconcile.Request{NamespacedName: client.ObjectKeyFromObject(vp)}))
		_, err = r.Reconcile(ctx, requests[0])
		Expect(err).NotTo(HaveOccurred())

		By("the spec update arrives with the status from before the Secret event")
		cache.Store(passed)
		_, err = reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		final := statusOf(vp)
		Expect(final.GetConfigCheckResult()).To(HaveValue(BeTrue()))
		Expect(final.GetLastAppliedPipeline()).To(Equal(hash))
		Expect(attempts.Load()).To(Equal(int32(2)), "the old spec must not start another check")
	})

	It("reads past the cache only the pipeline whose last reconcile failed", func() {
		ns := "cc-keys"
		createNamespace(ns)
		vp := &v1alpha1.VectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: "cc-keys", Namespace: ns},
			Spec:       spec(`{"in": {"type": "http_server", "address": "0.0.0.0:8080"}}`),
		}
		create(vp)
		cvp := &v1alpha1.ClusterVectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: vp.Name},
			Spec:       spec(`{"in": {"type": "vector", "address": "0.0.0.0:6000"}}`),
		}
		create(cvp)
		var failing atomic.Bool
		r := newReconciler(interceptor.Funcs{
			List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*v1alpha1.VectorList); ok && failing.Load() {
					return errors.New("simulated list failure")
				}
				return c.List(ctx, list, opts...)
			},
		})
		reads := &pipelineReads{Reader: k8sClient}
		r.APIReader = reads
		fail := func(p pipeline.Pipeline) {
			failing.Store(true)
			defer failing.Store(false)
			_, err := reconcileOnce(r, p)
			Expect(err).To(MatchError(ContainSubstring("simulated list failure")))
		}

		fail(vp)
		_, _ = reconcileOnce(r, cvp)
		Expect(reads.n.Load()).To(BeZero(), "the failure of another pipeline")
		_, _ = reconcileOnce(r, vp)
		Expect(reads.n.Load()).To(Equal(int32(1)))

		fail(cvp)
		_, _ = reconcileOnce(r, cvp)
		Expect(reads.n.Load()).To(Equal(int32(2)))

		_, err := reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(reads.n.Load()).To(Equal(int32(2)), "the version seen for the same-named cluster pipeline must not force an API read for the namespaced pipeline")
	})

	It("reads the pipeline past the cache on a scheduled Secret retry", func() {
		ns := "cc-secret-retry"
		createNamespace(ns)
		secret := &corev1.Secret{
			ObjectMeta: metav1.ObjectMeta{Name: "listener", Namespace: ns},
			Data:       map[string][]byte{"address": []byte("0.0.0.0:8080")},
		}
		vp := &v1alpha1.VectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns},
			Spec:       spec(`{"in": {"type": "http_server", "address": "SECRET[web.address]"}}`),
		}
		vp.Spec.Secret = map[string]v1alpha1.PipelineSecretBackend{"web": {Type: "kubernetes_secret", Name: secret.Name}}
		create(vp)
		r := newReconciler(interceptor.Funcs{})
		reads := &pipelineReads{Reader: k8sClient}
		r.APIReader = reads
		r.PollSecretRotation = true

		result, err := reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(Equal(relatedSecretsResolveRetryDelay))
		Expect(statusOf(vp).GetReason()).To(HaveValue(ContainSubstring("failed to get secret")))
		Expect(reads.n.Load()).To(BeZero())

		create(secret)
		result, err = reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(reads.n.Load()).To(Equal(int32(1)))
		Expect(result.RequeueAfter).To(Equal(secretRotationPollInterval(client.ObjectKeyFromObject(vp), DefaultSecretRotationPollInterval)))

		_, err = reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(reads.n.Load()).To(Equal(int32(1)), "the rotation poll reads the cache")
	})

	// The temporary Secrets a passed check leaves behind say nothing about the config: they
	// are left to the orphan sweep.
	It("keeps a passed check when its temporary Secrets cannot be removed", func() {
		ns := "cc-cleanup"
		createNamespace(ns)
		create(&v1alpha1.VectorAggregator{ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: ns}})
		vp := &v1alpha1.VectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns},
			Spec:       spec(`{"in": {"type": "http_server", "address": "0.0.0.0:8080"}}`),
		}
		create(vp)
		var secretDeletes atomic.Int32
		r := newReconciler(interceptor.Funcs{
			Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				if _, ok := obj.(*corev1.Secret); ok {
					secretDeletes.Add(1)
					return apierrors.NewTooManyRequests("simulated API overload", 1)
				}
				return c.Delete(ctx, obj, opts...)
			},
		})
		r.ConfigCheckTimeout = 30 * time.Second
		go func() {
			defer GinkgoRecover()
			reportCheckPod(ns, func(pod *corev1.Pod) { pod.Status.Phase = corev1.PodSucceeded })
		}()

		_, err := reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(secretDeletes.Load()).To(BeNumerically(">", 0), "the check tries to remove its Secrets")
		got := statusOf(vp)
		Expect(got.GetConfigCheckResult()).To(HaveValue(BeTrue()))
		Expect(got.GetLastAppliedPipeline()).NotTo(BeNil())
	})

	It("keeps a verdict until the spec changes", func() {
		ns := "cc-verdict"
		createNamespace(ns)
		create(&v1alpha1.VectorAggregator{ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: ns}})
		vp := &v1alpha1.VectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: ns},
			Spec:       spec(`{"in": {"type": "http_server", "address": "0.0.0.0:8080"}}`),
		}
		create(vp)
		var attempts atomic.Int32
		r := newReconciler(checkPods(&attempts, 0))
		r.ConfigCheckTimeout = 30 * time.Second
		go func() {
			defer GinkgoRecover()
			reportCheckPod(ns, unstartable)
		}()

		result, err := reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(result).To(BeZero())
		got := statusOf(vp)
		Expect(got.GetConfigCheckResult()).To(HaveValue(BeFalse()))
		Expect(got.GetReason()).To(HaveValue(ContainSubstring("simulated missing secret")))
		Expect(got.GetLastAppliedPipeline()).NotTo(BeNil(), "the spec was checked")

		_, err = reconcileOnce(r, vp)
		Expect(err).NotTo(HaveOccurred())
		Expect(attempts.Load()).To(Equal(int32(1)), "an unchanged spec is not checked again")
	})

	It("keeps a verdict from one workload when another could not run its check", func() {
		nsDown, nsVerdict := "cc-priority-down", "cc-priority-verdict"
		for _, ns := range []string{nsDown, nsVerdict} {
			createNamespace(ns)
			create(&v1alpha1.ClusterVectorAggregator{
				ObjectMeta: metav1.ObjectMeta{Name: ns},
				Spec:       v1alpha1.ClusterVectorAggregatorSpec{ResourceNamespace: ns},
			})
		}
		cvp := &v1alpha1.ClusterVectorPipeline{
			ObjectMeta: metav1.ObjectMeta{Name: "cc-priority"},
			Spec:       spec(`{"in": {"type": "vector", "address": "0.0.0.0:6000"}}`),
		}
		create(cvp)
		down := make(chan struct{})
		var once sync.Once
		r := newReconciler(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, ok := obj.(*corev1.Namespace); ok && key.Name == nsDown {
					once.Do(func() { close(down) })
					return apierrors.NewServiceUnavailable("simulated API outage")
				}
				return c.Get(ctx, key, obj, opts...)
			},
		})
		r.ConfigCheckTimeout = 30 * time.Second
		// The verdict arrives after the other check has failed, so the failure comes first.
		go func() {
			defer GinkgoRecover()
			<-down
			reportCheckPod(nsVerdict, unstartable)
		}()

		_, err := reconcileOnce(r, cvp)
		Expect(err).NotTo(HaveOccurred(), "retrying cannot change a verdict on the same spec")
		got := statusOf(cvp)
		Expect(got.GetReason()).To(HaveValue(ContainSubstring("simulated missing secret")))
		Expect(got.GetLastAppliedPipeline()).NotTo(BeNil())
	})

	// A nil error ends the retries, and the event is lost: a deleted pipeline would stay in
	// the config of every workload, as only this reconcile tells them to rebuild it.
	DescribeTable("returns the error when the workloads cannot be listed",
		func(failing client.ObjectList) {
			r := newReconciler(interceptor.Funcs{
				List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if fmt.Sprintf("%T", list) == fmt.Sprintf("%T", failing) {
						return errors.New("simulated list failure")
					}
					return c.List(ctx, list, opts...)
				},
			})
			_, err := r.Reconcile(context.Background(), reconcile.Request{NamespacedName: types.NamespacedName{Name: "cc-deleted"}})
			Expect(err).To(MatchError(ContainSubstring("simulated list failure")))
		},
		Entry("agents", &v1alpha1.VectorList{}),
		Entry("aggregators", &v1alpha1.VectorAggregatorList{}),
		Entry("cluster aggregators", &v1alpha1.ClusterVectorAggregatorList{}),
	)
})

// pipelineReads counts the pipelines read through it.
type pipelineReads struct {
	client.Reader
	n atomic.Int32
}

func (r *pipelineReads) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if _, ok := obj.(pipeline.Pipeline); ok {
		r.n.Add(1)
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

func TestPipelineForgetsDeletedVersion(t *testing.T) {
	g := NewWithT(t)
	vp := &v1alpha1.VectorPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", ResourceVersion: "20"},
		Spec:       v1alpha1.VectorPipelineSpec{Sources: &runtime.RawExtension{Raw: []byte(`{"in":{"type":"unknown"}}`)}},
	}
	agg := &v1alpha1.VectorAggregator{ObjectMeta: metav1.ObjectMeta{Name: "agg", Namespace: vp.Namespace}}
	server := newFakeClient(vp, agg)
	reads := &pipelineReads{Reader: server}
	r := &PipelineReconciler{Client: server, APIReader: reads}
	req := reconcile.Request{NamespacedName: client.ObjectKeyFromObject(vp)}
	_, err := r.Reconcile(t.Context(), req)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(reads.n.Load()).To(BeZero())

	// The cache still has the copy from before the status patch and deletion.
	g.Expect(server.Delete(t.Context(), vp)).To(Succeed())
	r.Client = newFakeClient(vp)
	_, err = r.Reconcile(t.Context(), req)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(reads.n.Load()).To(Equal(int32(1)))

	_, err = r.Reconcile(t.Context(), req)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(reads.n.Load()).To(Equal(int32(1)), "the deleted pipeline's version must no longer force an API read")
}

func TestPipelineUsesCacheForIncomparableVersions(t *testing.T) {
	g := NewWithT(t)
	vp := &v1alpha1.VectorPipeline{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", ResourceVersion: "20"}}
	server := newFakeClient(vp)
	reads := &pipelineReads{Reader: server}
	r := &PipelineReconciler{Client: server, APIReader: reads}
	req := reconcile.Request{NamespacedName: client.ObjectKeyFromObject(vp)}
	_, err := r.Reconcile(t.Context(), req)
	g.Expect(err).NotTo(HaveOccurred())

	cached := vp.DeepCopy()
	cached.ResourceVersion = "opaque"
	r.Client = newFakeClient(cached)
	got, err := r.readPipeline(t.Context(), req)
	g.Expect(err).NotTo(HaveOccurred())
	g.Expect(reads.n.Load()).To(BeZero(), "incomparable versions must not trigger an API read")
	g.Expect(got).NotTo(BeNil())
	g.Expect(got.GetResourceVersion()).To(Equal(cached.ResourceVersion))
}

// Only a verdict and the timeout waiting for the pod are kept; any other failure of the
// check is retried, a call that hung until the check ran out of time included.
func TestCheckNotRun(t *testing.T) {
	cleanupFailed := apierrors.NewTooManyRequests("simulated API overload", 1)
	for _, tc := range []struct {
		name  string
		err   error
		retry bool
	}{
		{"verdict without pod logs", configcheck.ErrValidation, false},
		{"verdict, then a failed cleanup", errors.Join(configcheck.ErrValidation, cleanupFailed), false},
		{"timeout waiting for the pod", configcheck.ErrConfigcheckTimeout, false},
		{"timeout, then a failed cleanup", errors.Join(configcheck.ErrConfigcheckTimeout, cleanupFailed), false},
		{"API error", apierrors.NewTooManyRequests("simulated API overload", 1), true},
		{"call that hung until the check ran out of time", fmt.Errorf("create pod: %w", context.DeadlineExceeded), true},
		{"API error, then a failed cleanup", errors.Join(apierrors.NewTooManyRequests("simulated API overload", 1), cleanupFailed), true},
		{"any other failure", errors.New("simulated watch failure"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := checkNotRun(tc.err)
			if retry := errors.Is(err, errCheckNotRun); retry != tc.retry {
				t.Fatalf("retried = %v, want %v (%v)", retry, tc.retry, err)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("%v lost the error it marks", err)
			}
		})
	}
}

// A check that could not run is retried by returning its error. Pipelines failing together,
// say on an overloaded API server, must not all be retried within milliseconds.
func TestPipelineRetriesArePacedOverall(t *testing.T) {
	limiter := pipelineControllerOptions().RateLimiter
	if limiter == nil {
		t.Fatal("no rate limiter: the default one only backs off each pipeline on its own")
	}
	request := func(name string) reconcile.Request {
		return reconcile.Request{NamespacedName: types.NamespacedName{Name: name}}
	}
	// A pipeline failing alone is retried soon, and later each time it fails again.
	var first, last time.Duration
	for i := range 3 {
		d := limiter.When(request("alone"))
		if i == 0 {
			first = d
			if d > 50*time.Millisecond {
				t.Fatalf("a pipeline failing alone waits %v for its first retry", d)
			}
		}
		if d <= last {
			t.Fatalf("failure %d of a pipeline is retried after %v, the one before after %v", i+1, d, last)
		}
		last = d
	}
	// That backoff is the pipeline's own: another pipeline's first retry does not wait longer.
	if d := limiter.When(request("another")); d != first {
		t.Fatalf("the first retry of another pipeline waits %v, not %v", d, first)
	}
	// All pipelines share a burst of 100 retries, followed by 10 retries per second.
	synctest.Test(t, func(t *testing.T) {
		burst := pipelineControllerOptions().RateLimiter
		start := time.Now()
		for i := 1; i <= 100; i++ {
			if d := burst.When(request(fmt.Sprint(i))); d != first {
				t.Fatalf("retry %d waits %v within the burst, want %v", i, d, first)
			}
		}
		// Advance the clock by a fraction of a token to exercise delay rounding.
		time.Sleep(time.Millisecond)
		for i := 101; i <= 121; i++ {
			d := burst.When(request(fmt.Sprint(i)))
			want := time.Duration(i-100) * 100 * time.Millisecond
			minDelay := want - time.Since(start) - time.Millisecond
			if d < minDelay || d > want {
				t.Fatalf("retry %d waits %v, want between %v and %v", i, d, minDelay, want)
			}
		}
	})
}
