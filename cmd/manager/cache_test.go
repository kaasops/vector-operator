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

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/wait"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	"github.com/kaasops/vector-operator/internal/config/configcheck"
	"github.com/kaasops/vector-operator/internal/utils/k8s"
)

func TestSetupCustomCacheDefaultModeOnlyStripsManagedFields(t *testing.T) {
	opts, err := setupCustomCache(&ctrl.Options{}, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Cache.DefaultTransform == nil {
		t.Error("default mode must strip managedFields")
	}
	if opts.Cache.ByObject != nil || opts.Client.Cache != nil {
		t.Error("default mode must not scope the cache")
	}
}

func TestSetupCustomCacheRejectsOtherWatchNames(t *testing.T) {
	if _, err := setupCustomCache(&ctrl.Options{}, "", "vector-operator", false); err == nil {
		t.Error("a -watch-name other than vector must fail at startup")
	}
}

func TestSetupCustomCacheNamespaceOnlyKeepsNamespacesCached(t *testing.T) {
	opts, err := setupCustomCache(&ctrl.Options{}, "vector", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if opts.Client.Cache != nil {
		t.Error("-watch-namespace alone must keep the Namespace cache")
	}
}

func TestSetupCustomCacheWatchNameSelector(t *testing.T) {
	opts, err := setupCustomCache(&ctrl.Options{}, "", "vector", false)
	if err != nil {
		t.Fatal(err)
	}

	var secret cache.ByObject
	for obj, by := range opts.Cache.ByObject {
		if _, ok := obj.(*corev1.Secret); ok {
			secret = by
		}
	}
	selector := secret.Namespaces[cache.AllNamespaces].LabelSelector
	if selector == nil {
		t.Fatal("Secrets must be scoped")
	}

	cases := map[string]struct {
		labels map[string]string
		match  bool
	}{
		"agent or aggregator": {map[string]string{k8s.ManagedByLabelKey: "vector-operator", k8s.NameLabelKey: "vector"}, true},
		"configcheck":         {map[string]string{k8s.ManagedByLabelKey: "vector-operator", k8s.NameLabelKey: configcheck.NameLabelValue}, true},
		"other name":          {map[string]string{k8s.ManagedByLabelKey: "vector-operator", k8s.NameLabelKey: "other"}, false},
		"not managed":         {map[string]string{k8s.NameLabelKey: "vector"}, false},
		"unlabeled":           {nil, false},
	}
	for name, tc := range cases {
		if got := selector.Matches(labels.Set(tc.labels)); got != tc.match {
			t.Errorf("%s: match = %v, want %v", name, got, tc.match)
		}
	}
}

func TestSetupCustomCacheScopesEveryOwnedType(t *testing.T) {
	opts, err := setupCustomCache(&ctrl.Options{}, "", "vector", true)
	if err != nil {
		t.Fatal(err)
	}

	scoped := map[string]bool{}
	for obj, by := range opts.Cache.ByObject {
		key := fmt.Sprintf("%T", obj)
		switch obj.(type) {
		case *rbacv1.ClusterRole, *rbacv1.ClusterRoleBinding:
			scoped[key] = by.Namespaces == nil && by.Label != nil
		default:
			scoped[key] = by.Namespaces[cache.AllNamespaces].LabelSelector != nil
		}
	}
	if opts.Client.Cache == nil || len(opts.Client.Cache.DisableFor) != 1 {
		t.Fatal("Namespaces must bypass the cache")
	}
	if _, ok := opts.Client.Cache.DisableFor[0].(*corev1.Namespace); !ok {
		t.Errorf("DisableFor = %T, want *v1.Namespace", opts.Client.Cache.DisableFor[0])
	}

	for _, want := range []string{
		"*v1.Secret", "*v1.ConfigMap", "*v1.ServiceAccount", "*v1.Service", "*v1.Pod",
		"*v1.DaemonSet", "*v1.Deployment", "*v1.StatefulSet",
		"*v2.HorizontalPodAutoscaler", "*v1.PodDisruptionBudget",
		"*v1.ClusterRole", "*v1.ClusterRoleBinding", "*v1.PodMonitor",
	} {
		if !scoped[want] {
			t.Errorf("%s is not scoped", want)
		}
	}
}

// Runs the scoped cache against a real API server: operator objects round trip through
// the cached client and unrelated objects stay out of the cache.
func TestSetupCustomCacheWatchNameEnvtest(t *testing.T) {
	testEnv := &envtest.Environment{
		BinaryAssetsDirectory: filepath.Join("..", "..", "bin", "k8s",
			fmt.Sprintf("1.37.0-%s-%s", runtime.GOOS, runtime.GOARCH)),
	}
	cfg, err := testEnv.Start()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = testEnv.Stop() }()

	opts, err := setupCustomCache(&ctrl.Options{
		Scheme:  scheme,
		Metrics: metricsserver.Options{BindAddress: "0"},
	}, "", "vector", false)
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := ctrl.NewManager(cfg, *opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = mgr.Start(ctx) }()
	if !mgr.GetCache().WaitForCacheSync(ctx) {
		t.Fatal("cache did not sync")
	}

	c := mgr.GetClient()
	direct, err := client.New(cfg, client.Options{Scheme: scheme})
	if err != nil {
		t.Fatal(err)
	}
	const ns = "default"

	// The configcheck ServiceAccount has a fixed name, so every check after the first
	// must find it in the cache and update it instead of failing on create.
	sa := func() *corev1.ServiceAccount {
		return &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{
			Namespace: ns,
			Name:      "vector-configcheck",
			Labels:    map[string]string{k8s.ManagedByLabelKey: "vector-operator", k8s.NameLabelKey: configcheck.NameLabelValue},
		}}
	}
	if err := k8s.CreateOrUpdateResource(ctx, sa(), c); err != nil {
		t.Fatal(err)
	}
	cached := &corev1.ServiceAccount{}
	if err := waitForCached(ctx, c, client.ObjectKeyFromObject(sa()), cached); err != nil {
		t.Fatalf("configcheck ServiceAccount never reached the cache: %v", err)
	}
	if len(cached.ManagedFields) != 0 {
		t.Error("cached objects must not hold managedFields")
	}
	if err := k8s.CreateOrUpdateResource(ctx, sa(), c); err != nil {
		t.Fatalf("second configcheck ServiceAccount update: %v", err)
	}

	user := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "user"}}
	if err := direct.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	// Give the Secret informer time to see the user Secret if the selector let it through.
	if err := waitForCached(ctx, c, client.ObjectKeyFromObject(user), &corev1.Secret{}); !wait.Interrupted(err) {
		t.Errorf("an unlabeled user Secret must stay out of the cache, got %v", err)
	}
}

func waitForCached(ctx context.Context, c client.Client, key client.ObjectKey, obj client.Object) error {
	return wait.PollUntilContextTimeout(ctx, 100*time.Millisecond, 3*time.Second, true, func(ctx context.Context) (bool, error) {
		err := c.Get(ctx, key, obj)
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return err == nil, err
	})
}
