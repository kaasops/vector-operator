# CI/CD Documentation

## GitHub Actions Workflows

### E2E Tests Workflow

The E2E tests workflow runs end-to-end tests on pushes and pull requests to `main` or `master`, and on demand.

**Workflow File:** `.github/workflows/e2e-tests.yaml`

#### Triggers

- **Push to main/master**: Runs on every push to the main or master branch
- **Pull Requests**: Runs on PRs targeting main/master
- **Manual**: Can be triggered manually via GitHub Actions UI (workflow_dispatch)

#### Workflow Steps

The workflow runs one job per Kubernetes version listed in its `matrix`. Each job:

1. **Checkout code**: Clones the repository
2. **Set up Go**: Installs Go using version from `go.mod`
3. **Create kind cluster**: Creates a single-node Kubernetes cluster using `scripts/kind-config-ci.yaml`
4. **Verify cluster**: Checks cluster health and connectivity
5. **Run E2E tests**: Executes `make test-e2e` with JUnit reporting. The test suite builds the images, loads the operator and checkpoint-merger images into the kind cluster and installs the operator with the Helm chart
6. **Upload test results**: Saves test results as artifacts (retained for 7 days)
7. **Publish test results**: Publishes the JUnit results to the job summary of the workflow run

#### Configuration

**Kind Cluster (CI):** `scripts/kind-config-ci.yaml`
- Single control-plane node
- Control-plane allows scheduling workloads for faster execution
- Port mappings for ingress (80, 443)

#### Test Reports

Test results are available in multiple formats:

1. **JUnit XML**: `test/e2e/results/run-*/reports/junit-report.xml`
   - Machine-readable format
   - Used to publish the test results to the job summary

2. **JSON Report**: `test/e2e/results/run-*/reports/report.json`
   - Detailed test execution data
   - Suitable for programmatic analysis

3. **Plain text log**: `test/e2e/results/run-*/reports/test-output.log`
   - Human-readable test output
   - Contains the standard output of the Ginkgo run

4. **HTML Report**: Generated via `make test-report`
   - Interactive visualization
   - Requires Python 3.12 or later

#### Artifacts

**Test Results** (7 days retention):
- JUnit XML report
- JSON report
- Plain text test output
- Failure artifacts (pod logs, events, resource states)
- Available for all workflow runs

#### Viewing Results

1. **GitHub UI**:
   - Go to Actions tab → E2E Tests workflow
   - Click on a specific run to view results

2. **PR Checks**:
   - Each E2E job appears as a check on PRs
   - The test results are on the summary page of the workflow run

#### Running E2E Tests Locally

The suite works with the cluster of the current kubectl context and loads the images into the kind cluster named `kind` (set `KIND_CLUSTER` for another name), so point the context at that cluster. It builds the images with Docker, loads the operator and checkpoint-merger images into the cluster with `kind load`, installs the operator with Helm, and installs the Prometheus Operator and cert-manager from their GitHub release manifests, so Go, Make, Docker, kind, Helm and `kubectl` must be installed. Use a disposable cluster: the suite installs cluster-wide resources, and at the end it deletes the Prometheus Operator and cert-manager manifests, even if they were installed before.

```bash
# Run e2e tests with full reporting
make test-e2e

# Run with fail-fast (stop on first failure)
make test-e2e E2E_FAIL_FAST=true

# Run only the specs with a label (Ginkgo directly, without the reports of test-e2e)
make ginkgo
./bin/ginkgo -v --timeout=30m --label-filter=smoke ./test/e2e

# Run with description
make test-e2e E2E_RUN_DESCRIPTION="Testing new feature"

# Generate HTML report from results
make test-report
```

#### Troubleshooting

**Tests fail in CI but pass locally:**
- Check timing issues (CI may be slower)
- Verify kind-config-ci.yaml configuration
- Check resource limits in CI environment

**Cluster creation timeout:**
- Increase `wait` timeout in workflow
- Check Docker daemon health in CI
- Verify kind version compatibility

**Image loading fails:**
- Ensure Docker build succeeds
- Verify kind cluster name is correct (`kind`, or the value of `KIND_CLUSTER`)

**Tests timeout:**
- The job timeout (`timeout-minutes` in the workflow) and the Ginkgo timeout (`-timeout=30m` in the `test-e2e` Makefile target) are both 30 minutes
- Raise both if needed, and keep the job timeout above the Ginkgo one, since the job also sets up the cluster and uploads the results
- Check for hanging pods or resources

#### Manual Trigger

To manually trigger the E2E tests workflow:

1. Go to Actions tab in GitHub
2. Select "E2E Tests" workflow
3. Click "Run workflow" button
4. Select branch and click "Run workflow"

### Unit Tests Workflow

**Workflow File:** `.github/workflows/unit-tests.yaml`

Runs on pushes and PRs to main/master and manually. It runs `make test` (it regenerates the manifests and DeepCopy code and runs `go fmt` and `go vet` before the unit tests with envtest), fails if the CRDs in `config/crd` or `helm/charts/vector-operator/crds` differ from what `make manifests` generates (run it and commit the result), and uploads `cover.out` as an artifact for 7 days.

### Vulnerability Check Workflow

**Workflow File:** `.github/workflows/govulncheck.yaml`

Runs `govulncheck ./...` on pushes and PRs to main/master, every Monday at 06:00 UTC, and manually.

### Image Build Workflow

**Workflow File:** `.github/workflows/build-image.yaml` (shown as "Build and Test" in the Actions tab)

Runs when a `v*` or `pre-v*` tag is pushed. It builds the `vector-operator`, `event-collector` and `checkpoint-merger` images for `linux/amd64` and `linux/arm64` and pushes them to Docker Hub, tagged with the git tag. For a `v*` tag it also moves the `latest` tag to these images; a `pre-v*` tag leaves `latest` unchanged.

### Lint Workflow

**Workflow File:** `.github/workflows/lint.yaml`

Runs on pushes and pull requests to `main`.

#### Jobs

1. **golangci-lint**: Runs golangci-lint with project configuration
2. **go fmt**: Checks code formatting
3. **go vet**: Runs Go static analysis

#### Configuration

Linter configuration is defined in `.golangci.yml` (golangci-lint v2 format). It keeps the default linters (`errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`), skips `errcheck` in `_test.go` files, and enables the `gofmt` and `goimports` formatters with `github.com/kaasops/vector-operator` as the local import prefix.

#### Running Locally

```bash
# Run linter
make lint

# Run linter with auto-fix
make lint-fix
```
