package pipeline

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	crfake "sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/kaasops/vector-operator/api/v1alpha1"
)

func statusReason(p Pipeline) *string {
	switch v := p.(type) {
	case *v1alpha1.VectorPipeline:
		return v.Status.Reason
	case *v1alpha1.ClusterVectorPipeline:
		return v.Status.Reason
	}
	return nil
}

// The reconcile sets the role on the pipeline before running configcheck, so the status
// write has to carry it even though the base was read before that, and it has to land on
// a pipeline someone else edited while configcheck ran. Both kinds go through the same
// reconcile, so both are covered.
func TestSetSuccessStatusStalePipeline(t *testing.T) {
	failedStatus := func() v1alpha1.VectorPipelineStatus {
		reason := "config check failed"
		failed := false
		return v1alpha1.VectorPipelineStatus{ConfigCheckResult: &failed, Reason: &reason}
	}

	type testCase struct {
		name  string
		seed  Pipeline
		empty func() Pipeline
	}

	testCases := []testCase{
		{
			name: "VectorPipeline",
			seed: &v1alpha1.VectorPipeline{
				ObjectMeta: metav1.ObjectMeta{Name: "pipeline", Namespace: "vector"},
				Status:     failedStatus(),
			},
			empty: func() Pipeline { return &v1alpha1.VectorPipeline{} },
		},
		{
			name: "ClusterVectorPipeline",
			seed: &v1alpha1.ClusterVectorPipeline{
				ObjectMeta: metav1.ObjectMeta{Name: "cluster-pipeline"},
				Status:     failedStatus(),
			},
			empty: func() Pipeline { return &v1alpha1.ClusterVectorPipeline{} },
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := require.New(t)
			ctx := context.Background()

			s := runtime.NewScheme()
			req.NoError(clientgoscheme.AddToScheme(s))
			req.NoError(v1alpha1.AddToScheme(s))

			cl := crfake.NewClientBuilder().
				WithScheme(s).
				WithStatusSubresource(&v1alpha1.VectorPipeline{}, &v1alpha1.ClusterVectorPipeline{}).
				WithObjects(tc.seed).
				Build()
			key := client.ObjectKeyFromObject(tc.seed)

			stale := tc.empty()
			req.NoError(cl.Get(ctx, key, stale))
			base := stale.DeepCopyObject().(Pipeline)

			edited := tc.empty()
			req.NoError(cl.Get(ctx, key, edited))
			edited.SetAnnotations(map[string]string{"edited": "by-someone-else"})
			req.NoError(cl.Update(ctx, edited))

			role := v1alpha1.VectorPipelineRoleAgent
			stale.SetRole(&role)
			req.NoError(SetSuccessStatus(ctx, cl, stale, base))

			result := tc.empty()
			req.NoError(cl.Get(ctx, key, result))
			req.Equal(role, result.GetRole())
			req.True(result.IsValid())
			req.Nil(statusReason(result), "the previous failure reason must be cleared")
			req.NotNil(result.GetLastAppliedPipeline())
			req.Equal("by-someone-else", result.GetAnnotations()["edited"])
		})

		t.Run(tc.name+"/unobserved reason", func(t *testing.T) {
			req := require.New(t)
			ctx := context.Background()

			s := runtime.NewScheme()
			req.NoError(clientgoscheme.AddToScheme(s))
			req.NoError(v1alpha1.AddToScheme(s))

			seed := tc.seed.DeepCopyObject().(Pipeline)
			seed.SetReason(nil)
			seed.SetConfigCheck(false)
			cl := crfake.NewClientBuilder().
				WithScheme(s).
				WithStatusSubresource(&v1alpha1.VectorPipeline{}, &v1alpha1.ClusterVectorPipeline{}).
				WithObjects(seed).
				Build()
			key := client.ObjectKeyFromObject(seed)

			stale := tc.empty()
			req.NoError(cl.Get(ctx, key, stale))
			req.Nil(statusReason(stale), "the read must predate the failure")
			base := stale.DeepCopyObject().(Pipeline)

			failing := stale.DeepCopyObject().(Pipeline)
			req.NoError(SetFailedStatus(ctx, cl, failing, "config check failed", failing.DeepCopyObject().(Pipeline)))

			req.NoError(SetSuccessStatus(ctx, cl, stale, base))

			result := tc.empty()
			req.NoError(cl.Get(ctx, key, result))
			req.True(result.IsValid())
			req.Nil(statusReason(result), "a success must not keep a failure reason")
		})
	}
}

// The pipeline controller's setters patch from base, which already holds the outcome here.
// Another write changed the status after the read, so patching only the differences from
// base would leave the other write's result, reason and hashes in place.
func TestStatusSettersOverwriteAnUnseenWrite(t *testing.T) {
	kinds := []struct {
		name  string
		seed  func() Pipeline
		empty func() Pipeline
	}{
		{"VectorPipeline", func() Pipeline {
			return &v1alpha1.VectorPipeline{ObjectMeta: metav1.ObjectMeta{Name: "pipeline", Namespace: "vector"}}
		}, func() Pipeline { return &v1alpha1.VectorPipeline{} }},
		{"ClusterVectorPipeline", func() Pipeline {
			return &v1alpha1.ClusterVectorPipeline{ObjectMeta: metav1.ObjectMeta{Name: "cluster-pipeline"}}
		}, func() Pipeline { return &v1alpha1.ClusterVectorPipeline{} }},
	}
	setters := []struct {
		name    string
		valid   bool
		reason  *string
		checked bool // whether the setter records the spec as checked
		write   func(ctx context.Context, c client.Client, p, base Pipeline) error
	}{
		{"passed", true, nil, true, SetCheckPassed},
		{"failed", false, ptr.To("config check failed"), true, func(ctx context.Context, c client.Client, p, base Pipeline) error {
			return SetCheckFailed(ctx, c, p, "config check failed", base)
		}},
		{"not run", false, ptr.To("config check did not complete"), false, func(ctx context.Context, c client.Client, p, base Pipeline) error {
			return SetUncheckedStatus(ctx, c, p, "config check did not complete", base)
		}},
	}

	for _, k := range kinds {
		for _, s := range setters {
			check := func(t *testing.T, secretHash *int64) {
				req := require.New(t)
				ctx := context.Background()

				sc := runtime.NewScheme()
				req.NoError(clientgoscheme.AddToScheme(sc))
				req.NoError(v1alpha1.AddToScheme(sc))

				seed := k.seed()
				specHash, err := GetPipelineHash(seed)
				req.NoError(err)
				seed.SetConfigCheck(s.valid)
				seed.SetReason(s.reason)
				seed.SetRelatedSecretsHash(secretHash)
				if s.checked {
					seed.SetLastAppliedPipeline(specHash)
				}
				cl := crfake.NewClientBuilder().
					WithScheme(sc).
					WithStatusSubresource(&v1alpha1.VectorPipeline{}, &v1alpha1.ClusterVectorPipeline{}).
					WithObjects(seed).
					Build()
				key := client.ObjectKeyFromObject(seed)

				read := k.empty()
				req.NoError(cl.Get(ctx, key, read))
				base := read.DeepCopyObject().(Pipeline)

				other := k.empty()
				req.NoError(cl.Get(ctx, key, other))
				other.SetConfigCheck(!s.valid)
				other.SetReason(ptr.To("written by another reconcile"))
				other.SetLastAppliedPipeline(ptr.To[int64](1))
				other.SetRelatedSecretsHash(ptr.To[int64](1))
				req.NoError(cl.Status().Update(ctx, other))

				req.NoError(s.write(ctx, cl, read, base))

				got := k.empty()
				req.NoError(cl.Get(ctx, key, got))
				req.Equal(ptr.To(s.valid), got.GetConfigCheckResult(), "result")
				req.Equal(s.reason, statusReason(got), "reason")
				req.Equal(secretHash, got.GetRelatedSecretsHash(), "hash of the related Secrets")
				if s.checked {
					req.Equal(specHash, got.GetLastAppliedPipeline(), "the hash of the spec the check ran on")
				} else {
					req.Nil(got.GetLastAppliedPipeline(), "no spec recorded as checked")
				}
			}
			name := k.name + "/" + s.name
			t.Run(name+"/without Secrets", func(t *testing.T) { check(t, nil) })
			t.Run(name+"/with Secrets", func(t *testing.T) { check(t, ptr.To[int64](2)) })
		}
	}
}

// A workload controller can read a pipeline before its spec hash is cleared for a retry.
// Its status patch must leave that hash cleared and preserve the newer role and Secret hash.
func TestWorkloadStatusSettersPreserveAnUnseenRetry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reason *string
	}{
		{"success", nil},
		{"failure", ptr.To("excluded by workload")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := require.New(t)
			ctx := t.Context()
			sc := runtime.NewScheme()
			req.NoError(v1alpha1.AddToScheme(sc))

			p := &v1alpha1.VectorPipeline{ObjectMeta: metav1.ObjectMeta{Name: "logs", Namespace: "vector"}}
			hash, err := GetPipelineHash(p)
			req.NoError(err)
			success := tc.reason == nil
			p.SetConfigCheck(!success)
			p.SetRole(ptr.To(v1alpha1.VectorPipelineRoleAgent))
			p.SetRelatedSecretsHash(ptr.To[int64](1))
			p.SetLastAppliedPipeline(hash)
			cl := crfake.NewClientBuilder().WithScheme(sc).WithStatusSubresource(p).WithObjects(p).Build()
			key := client.ObjectKeyFromObject(p)
			req.NoError(cl.Get(ctx, key, p))
			base := p.DeepCopy()

			other := p.DeepCopy()
			other.SetConfigCheck(false)
			other.SetReason(ptr.To("check pod creation refused"))
			other.SetRole(ptr.To(v1alpha1.VectorPipelineRoleAggregator))
			other.SetRelatedSecretsHash(ptr.To[int64](2))
			other.SetLastAppliedPipeline(nil)
			req.NoError(cl.Status().Update(ctx, other))

			if success {
				req.NoError(SetSuccessStatus(ctx, cl, p, base))
			} else {
				req.NoError(SetFailedStatus(ctx, cl, p, *tc.reason, base))
			}
			got := &v1alpha1.VectorPipeline{}
			req.NoError(cl.Get(ctx, key, got))
			req.Equal(ptr.To(success), got.GetConfigCheckResult())
			req.Equal(tc.reason, got.GetReason())
			req.Equal(v1alpha1.VectorPipelineRoleAggregator, got.GetRole())
			req.Equal(ptr.To[int64](2), got.GetRelatedSecretsHash())
			req.Nil(got.GetLastAppliedPipeline(), "the spec is still waiting for a check")
		})
	}
}
