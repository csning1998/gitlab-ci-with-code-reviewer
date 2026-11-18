#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"

# Execution PATH MUST include ~/.local/bin to discover user-installed toolchains.
export PATH="${HOME}/.local/bin:${PATH}"

# Analysis secrets and repository identifiers SHALL adhere to parent-group-governance schemas.
readonly cli_module="ci"
readonly -a cli_binaries=(
    auto-tag
    fmt-commit-pusher
    mr-gate
    mr-labeler
    review
    verify-tag-token
)
readonly sonar_project_key="csning1998-lab-gitlab-ci-with-code-reviewer"
readonly sonar_token_path="parent-group-governance/sonarqube/ci-analysis-bot"
readonly sonar_token_field="sonarqube_ci_token"
readonly scanner_image="docker.io/sonarsource/sonar-scanner-cli:12.1.0.3225_8.0.1"

# Exported environment variables SHALL override default workstation analysis endpoints.
readonly sonar_host_url="${SONAR_HOST_URL:-http://127.0.0.1:9000}"

# Static analysis and formatting MUST execute within the target Go module directory.
gofmt -w tools
(cd tools/"${cli_module}" && golangci-lint run -c ../../.gitlab/golangci.yml ./...)

go test -C tools/"${cli_module}" -race -count=1 -coverprofile=coverage.out ./...

# Skip SonarQube when the server is down, sources are uncommitted, or Vault credentials are unavailable.
if ! curl -fsS --max-time 5 "${sonar_host_url}/api/system/status" 2>/dev/null | grep -q '"status":"UP"'; then
    echo "skipped: SonarQube at ${sonar_host_url} is not UP" >&2
elif [[ -n "$(git status --porcelain -- tools terraform templates)" ]]; then
    echo "skipped: tools, terraform, or templates contains uncommitted changes, commit them before the SonarQube analysis" >&2
elif ! command -v vault-proxy-env >/dev/null; then
    echo "skipped: vault-proxy-env is missing, run the first menu item of ./governance in parent-group-governance" >&2
elif ! sonar_token=$(proxy_env=$(vault-proxy-env credential-distributor-gitlab-ci-with-code-reviewer) && eval "${proxy_env}" &&
    vault kv get -mount=secret -field="${sonar_token_field}" "${sonar_token_path}"); then
    echo "skipped: the Bastion Vault returned no ${sonar_token_field} at secret/${sonar_token_path}" >&2
else
    # Copy unignored files, git history, and coverage reports via podman cp without a bind mount.
    # The traps remove the scanner, whose stored configuration contains SONAR_TOKEN, on every exit path.
    scanner=""
    remove_scanner() { if [ -n "${scanner}" ]; then podman rm -f "${scanner}" >/dev/null 2>&1 || true; scanner=""; fi; }
    trap 'remove_scanner' EXIT
    trap 'remove_scanner; exit 130' INT TERM
    scanner=$(SONAR_TOKEN="${sonar_token}" podman create --network host \
        -e SONAR_HOST_URL="${sonar_host_url}" \
        -e SONAR_TOKEN \
        -e SONAR_SCANNER_OPTS="-Dsonar.projectKey=${sonar_project_key} -Dsonar.projectBaseDir=/usr/src -Dsonar.qualitygate.wait=true -Dsonar.sources=tools,terraform,templates -Dsonar.exclusions=**/testdata/**,**/.terraform/**,**/*_test.go -Dsonar.tests=tools -Dsonar.test.inclusions=**/*_test.go -Dsonar.go.coverage.reportPaths=tools/${cli_module}/coverage.out" \
        "${scanner_image}")
    # podman cp stops at the end-of-archive marker and fails on trailing padding of the default blocking factor.
    {
        git ls-files -z --cached --others --exclude-standard -- tools terraform templates sonar-project.properties .gitignore
        printf '%s\0' .git
        for report in tools/${cli_module}/coverage.out; do
            if [ -e "${report}" ]; then printf '%s\0' "${report}"; fi
        done
    } | tar -c -b 1 --null --ignore-failed-read -T - | podman cp - "${scanner}:/usr/src"
    podman start --attach "${scanner}"
    remove_scanner
fi

# Binary compilation MUST produce statically linked, path-independent executables matching deployment images.
mkdir -p bin
for binary in "${cli_binaries[@]}"; do
    CGO_ENABLED=0 go build -C tools/"${cli_module}" -trimpath -ldflags='-s -w' -o ../../bin/"${binary}" ./cmd/"${binary}"
    echo "built: $(pwd)/bin/${binary}"
done
