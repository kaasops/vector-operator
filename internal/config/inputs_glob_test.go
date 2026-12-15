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

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	vectorv1alpha1 "github.com/kaasops/vector-operator/api/v1alpha1"
)

func testClusterPipeline(name, sources, transforms, sinks string) *vectorv1alpha1.ClusterVectorPipeline {
	cvp := &vectorv1alpha1.ClusterVectorPipeline{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		Spec: vectorv1alpha1.VectorPipelineSpec{
			Sources: &runtime.RawExtension{Raw: []byte(sources)},
			Sinks:   &runtime.RawExtension{Raw: []byte(sinks)},
		},
	}
	if transforms != "" {
		cvp.Spec.Transforms = &runtime.RawExtension{Raw: []byte(transforms)}
	}
	return cvp
}

func TestPrefixInputs(t *testing.T) {
	own := []string{"in", "otel", "parse"}
	cases := []struct {
		name   string
		inputs []string
		want   []string
	}{
		{"plain", []string{"in"}, []string{"ns-p-in"}},
		{"plain output", []string{"otel.logs"}, []string{"ns-p-otel.logs"}},
		{"star", []string{"*"}, []string{"ns-p-in", "ns-p-otel"}},
		{"prefix glob", []string{"o*"}, []string{"ns-p-otel"}},
		{"glob with output", []string{"ot*.*"}, []string{"ns-p-otel.*"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := prefixInputs("ns", "p", "parse", c.inputs, own)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	_, err := prefixInputs("ns", "p", "parse", []string{"x*"}, own)
	assert.ErrorContains(t, err, `input "x*" of parse matches no source or transform of the pipeline`)
}

// A glob expands only over the components of its own pipeline.
func TestGlobInputExpandsOverOwnComponents(t *testing.T) {
	a := testClusterPipeline("shared-in",
		`{"demo": {"type": "demo_logs", "format": "json"}}`, "",
		`{"out": {"type": "blackhole", "inputs": ["*"]}}`)
	b := testClusterPipeline("shared-in-b",
		`{"otel_in": {"type": "demo_logs", "format": "json"}}`, "",
		`{"out": {"type": "blackhole", "inputs": ["otel_in"]}}`)

	cfg, err := BuildAggregatorConfig(VectorConfigParams{}, a, b)
	require.NoError(t, err)
	assert.Equal(t, []string{"shared-in-demo"}, cfg.Sinks["shared-in-out"].Inputs)

	agentCfg, _, err := BuildAgentConfig(VectorConfigParams{},
		testPipeline("team", "logs", `{"app": {"type": "kubernetes_logs"}}`, `{"out": {"type": "blackhole", "inputs": ["*"]}}`),
		testPipeline("team", "logs-b", `{"src": {"type": "kubernetes_logs"}}`, `{"out": {"type": "blackhole", "inputs": ["src"]}}`))
	require.NoError(t, err)
	assert.Equal(t, []string{"team-logs-app"}, agentCfg.Sinks["team-logs-out"].Inputs)
}

// Expanded inputs name the sources explicitly, so source optimization rewires them like
// any plain input.
func TestGlobInputFollowsOptimizedSource(t *testing.T) {
	cfg, _, err := BuildAgentConfig(VectorConfigParams{OptimizeSources: true},
		testLogPipeline("ns-a"),
		testPipeline("ns-b", "pipe", `{"logs": {"type": "kubernetes_logs"}}`, `{"out": {"type": "blackhole", "inputs": ["*"]}}`))
	require.NoError(t, err)
	plain, _, err := BuildAgentConfig(VectorConfigParams{OptimizeSources: true},
		testLogPipeline("ns-a"),
		testPipeline("ns-b", "pipe", `{"logs": {"type": "kubernetes_logs"}}`, `{"out": {"type": "blackhole", "inputs": ["logs"]}}`))
	require.NoError(t, err)
	require.Len(t, cfg.Sources, 1)
	assert.Equal(t, plain.Sinks["ns-b-pipe-out"].Inputs, cfg.Sinks["ns-b-pipe-out"].Inputs)
}
