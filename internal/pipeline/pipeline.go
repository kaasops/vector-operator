/*
Copyright 2022.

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

package pipeline

import (
	"context"
	"fmt"

	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kaasops/vector-operator/api/v1alpha1"
	"github.com/kaasops/vector-operator/internal/utils/k8s"
)

type Pipeline interface {
	client.Object
	GetSpec() v1alpha1.VectorPipelineSpec
	SetConfigCheck(bool)
	SetReason(*string)
	GetReason() *string
	GetLastAppliedPipeline() *int64
	SetLastAppliedPipeline(*int64)
	GetRelatedSecretsHash() *int64
	SetRelatedSecretsHash(*int64)
	GetConfigCheckResult() *bool
	IsValid() bool
	IsDeleted() bool
	GetRole() v1alpha1.VectorPipelineRole
	SetRole(*v1alpha1.VectorPipelineRole)
	GetTypeMeta() v1.TypeMeta
}

type FilterPipelines struct {
	Scope     FilterScope
	Selector  *v1alpha1.VectorSelectorSpec
	Role      v1alpha1.VectorPipelineRole
	Namespace string
}

type FilterScope int

const (
	AllPipelines       FilterScope = iota
	NamespacedPipeline FilterScope = iota
	ClusterPipelines   FilterScope = iota
)

func GetValidPipelines(ctx context.Context, client client.Client, filter FilterPipelines) ([]Pipeline, error) {
	return listPipelines(ctx, client, filter, true)
}

// GetAllPipelines returns every non-deleted pipeline matching filter's role/scope/
// selector, regardless of IsValid(). A workload reconciler uses it to find pipelines
// it previously excluded from its build and marked failed due to a secret flat-key
// collision (see config.DetectSecretCollisions): those pipelines are individually
// spec-valid but globally IsValid()==false, so GetValidPipelines alone can never
// surface them again for the reconsideration that resolves the collision.
func GetAllPipelines(ctx context.Context, client client.Client, filter FilterPipelines) ([]Pipeline, error) {
	return listPipelines(ctx, client, filter, false)
}

func listPipelines(ctx context.Context, client client.Client, filter FilterPipelines, requireValid bool) ([]Pipeline, error) {
	var result []Pipeline

	matchLabels := map[string]string{}
	if filter.Selector != nil && filter.Selector.MatchLabels != nil {
		matchLabels = filter.Selector.MatchLabels
	}

	if filter.Scope == AllPipelines || filter.Scope == NamespacedPipeline {

		if filter.Scope == NamespacedPipeline && filter.Namespace == "" {
			return nil, fmt.Errorf("namespace not specified")
		}

		vps, err := GetVectorPipelines(ctx, client)
		if err != nil {
			return nil, err
		}
		if len(vps) != 0 {
			for _, vp := range vps {
				if !vp.IsDeleted() &&
					(!requireValid || vp.IsValid()) &&
					vp.GetRole() == filter.Role &&
					(filter.Scope == AllPipelines || vp.Namespace == filter.Namespace) &&
					k8s.MatchLabels(matchLabels, vp.Labels) {
					result = append(result, vp.DeepCopy())
				}
			}
		}
	}

	if filter.Scope == AllPipelines || filter.Scope == ClusterPipelines {
		cvps, err := GetClusterVectorPipelines(ctx, client)
		if err != nil {
			return nil, err
		}
		if len(cvps) != 0 {
			for _, cvp := range cvps {
				if !cvp.IsDeleted() &&
					(!requireValid || cvp.IsValid()) &&
					cvp.GetRole() == filter.Role &&
					k8s.MatchLabels(matchLabels, cvp.Labels) {
					result = append(result, cvp.DeepCopy())
				}
			}
		}
	}
	return result, nil
}

// base is the pipeline as it was read at the start of the reconcile, so the patch carries
// every status field the reconcile has touched since, the role included. A merge patch only
// clears the keys it mentions, and base can predate the reason it has to clear, so the base
// carries a reason whatever it was read with.
func SetSuccessStatus(ctx context.Context, c client.Client, p Pipeline, base Pipeline) error {
	base.SetReason(ptr.To(""))
	p.SetConfigCheck(true)
	p.SetReason(nil)
	hash, err := GetPipelineHash(p)
	if err != nil {
		return err
	}
	p.SetLastAppliedPipeline(hash)

	return k8s.PatchStatus(ctx, p, base, c)
}

func SetFailedStatus(ctx context.Context, c client.Client, p Pipeline, reason string, base Pipeline) error {

	p.SetConfigCheck(false)
	p.SetReason(&reason)
	hash, err := GetPipelineHash(p)
	if err != nil {
		return err
	}
	p.SetLastAppliedPipeline(hash)

	return k8s.PatchStatus(ctx, p, base, c)
}

// SetCheckPassed records the pipeline controller's successful check. Its patch includes the
// result, reason and both hashes regardless of base, since another write may have changed them
// on the server. Workload controllers use SetSuccessStatus, which omits an unchanged spec hash
// so it cannot restore one the pipeline controller cleared for a retry.
func SetCheckPassed(ctx context.Context, c client.Client, p, base Pipeline) error {
	p.SetConfigCheck(true)
	p.SetReason(nil)
	return patchChecked(ctx, c, p, base)
}

// SetCheckFailed records a failed check with the same status fields as [SetCheckPassed].
func SetCheckFailed(ctx context.Context, c client.Client, p Pipeline, reason string, base Pipeline) error {
	p.SetConfigCheck(false)
	p.SetReason(&reason)
	return patchChecked(ctx, c, p, base)
}

// SetUncheckedStatus fails p without recording its spec as checked, so the next reconcile
// runs the check again instead of skipping an unchanged spec. It clears the hash an earlier
// check recorded too: a Secret change alone leaves that hash matching the spec.
func SetUncheckedStatus(ctx context.Context, c client.Client, p Pipeline, reason string, base Pipeline) error {
	p.SetConfigCheck(false)
	p.SetReason(&reason)
	p.SetLastAppliedPipeline(nil)

	return patchOutcome(ctx, c, p, base)
}

func patchChecked(ctx context.Context, c client.Client, p, base Pipeline) error {
	hash, err := GetPipelineHash(p)
	if err != nil {
		return err
	}
	p.SetLastAppliedPipeline(hash)
	return patchOutcome(ctx, c, p, base)
}

// patchOutcome includes the result, reason and both hashes in the merge patch even if they
// match the original read, since another status write may have changed them on the server.
func patchOutcome(ctx context.Context, c client.Client, p, base Pipeline) error {
	base.SetConfigCheck(!*p.GetConfigCheckResult())
	if p.GetReason() == nil {
		base.SetReason(ptr.To(""))
	} else {
		base.SetReason(nil)
	}
	if p.GetLastAppliedPipeline() == nil {
		base.SetLastAppliedPipeline(ptr.To[int64](0))
	} else {
		base.SetLastAppliedPipeline(nil)
	}
	if p.GetRelatedSecretsHash() == nil {
		base.SetRelatedSecretsHash(ptr.To[int64](0))
	} else {
		base.SetRelatedSecretsHash(nil)
	}

	return k8s.PatchStatus(ctx, p, base, c)
}

func GetVectorPipelines(ctx context.Context, client client.Client) ([]v1alpha1.VectorPipeline, error) {
	vps := v1alpha1.VectorPipelineList{}
	if err := client.List(ctx, &vps); err != nil {
		return nil, err
	}
	return vps.Items, nil
}

func GetClusterVectorPipelines(ctx context.Context, client client.Client) ([]v1alpha1.ClusterVectorPipeline, error) {
	cvps := v1alpha1.ClusterVectorPipelineList{}
	if err := client.List(ctx, &cvps); err != nil {
		return nil, err
	}
	return cvps.Items, nil
}
