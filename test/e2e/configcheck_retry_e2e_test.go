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

package e2e

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/kaasops/vector-operator/test/e2e/framework"
	"github.com/kaasops/vector-operator/test/e2e/framework/config"
	"github.com/kaasops/vector-operator/test/utils"
)

const (
	ccRetryAggregator = "cc-retry"
	ccRetryPipeline   = "cc-retry-pipeline"
	ccRetryQuota      = "cc-retry-no-pods"
)

// A config check the API refused says nothing about the pipeline, so it is retried: once
// the API admits the check pod, the pipeline becomes valid with no change to it. A quota
// that admits no pods makes the API refuse the check pod.
var _ = Describe("ConfigCheck Retry", Label(config.LabelRegression), Ordered, func() {
	f := framework.NewUniqueFramework("test-cc-retry")

	BeforeAll(func() {
		f.Setup()

		By("deploying a VectorAggregator before the quota keeps its pods out")
		f.ApplyTestData("configcheck-retry/aggregator.yaml")
		f.WaitForDeploymentReady(ccRetryAggregator + "-aggregator")
	})

	AfterAll(func() {
		f.Teardown()
		f.PrintMetrics()
	})

	It("validates the pipeline once the API admits the check pod", func() {
		// A server-side dry run passes the same quota admission as the check pod.
		probePod := func() error {
			cmd := exec.Command("kubectl", "run", "quota-probe", "--image=timberio/vector:0.40.0-alpine",
				"--restart=Never", "--dry-run=server", "-n", f.Namespace())
			_, err := utils.Run(cmd)
			return err
		}

		By("admitting no new pods in the namespace")
		f.ApplyTestData("configcheck-retry/quota.yaml")
		Eventually(func() error {
			err := probePod()
			if err == nil {
				return fmt.Errorf("the quota does not refuse pods yet")
			}
			if !strings.Contains(err.Error(), "exceeded quota") {
				return err
			}
			return nil
		}, config.ServiceCreateTimeout, config.DefaultPollInterval).Should(Succeed())

		// statusField reads a field of the pipeline status. Only stdout is read, so a kubectl
		// warning is never taken for a value.
		statusField := func(field string) (string, error) {
			out, err := exec.Command("kubectl", "get", "vectorpipeline", ccRetryPipeline, "-n", f.Namespace(),
				"-o", "jsonpath={.status."+field+"}").Output()
			return string(out), err
		}
		// refusedPod is the check pod the quota refused last, as the pipeline status names it:
		// every attempt names its pod anew.
		refused := regexp.MustCompile(`pods "([^"]+)" is forbidden: exceeded quota: ` + regexp.QuoteMeta(ccRetryQuota) + `,`)
		refusedPod := func() (string, error) {
			reason, err := statusField("reason")
			if err != nil {
				return "", err
			}
			m := refused.FindStringSubmatch(reason)
			if m == nil {
				return "", fmt.Errorf("the reason names no pod the quota refused: %q", reason)
			}
			return m[1], nil
		}

		By("creating a pipeline whose check pod the API refuses")
		f.ApplyTestData("configcheck-retry/pipeline.yaml")
		f.WaitForPipelineInvalid(ccRetryPipeline)
		var firstPod string
		Eventually(func() (err error) {
			firstPod, err = refusedPod()
			return err
		}, config.PipelineValidTimeout, config.DefaultPollInterval).Should(Succeed())
		Expect(statusField("LastAppliedPipelineHash")).To(BeEmpty(),
			"a check that could not run must not record the spec as checked")

		By("retrying the check while the quota is in place")
		Eventually(refusedPod, config.PipelineValidTimeout, config.DefaultPollInterval).ShouldNot(Equal(firstPod))

		By("removing the quota")
		f.DeleteResource("resourcequota", ccRetryQuota)
		Eventually(probePod, config.ServiceCreateTimeout, config.DefaultPollInterval).Should(Succeed())

		f.WaitForPipelineValid(ccRetryPipeline)
		Expect(statusField("LastAppliedPipelineHash")).NotTo(BeEmpty())
		Eventually(func() error {
			return f.VerifyAggregatorHasPipeline(ccRetryAggregator, ccRetryPipeline)
		}, config.ServiceCreateTimeout, config.DefaultPollInterval).Should(Succeed())
	})
})
