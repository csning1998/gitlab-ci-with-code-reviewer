# GitLab CI with Code Reviewer

> [!CAUTION]
> **CRITICAL**: Any GitLab token with legacy scopes, including `api` and `read_api`, is prohibited in this repository.

## Section 1. Overview and Architecture

`gitlab-ci-with-code-reviewer` provides automated, multi-model LLM code reviews directly within GitLab Merge Requests (MRs). The architecture is published as a modular GitLab CI/CD Catalog component, operating through a single consolidated Go CLI binary (`tools/ci/cmd/review`) installed in a hardened container image.

### Task A. Key Architectural Capabilities

1. **Single Entrypoint and Matrix Review Jobs**:
    - Automated reviews execute via the `review:code` job defined in `templates/core.yml`.
    - The job dynamically expands the `review_models` input array using GitLab CI `parallel: matrix`. Each matrix item represents a standalone, manual review job in the MR pipeline.
    - Code reviews publish actionable inline comments directly to the GitLab MR discussion timeline.

2. **Multi-Provider and Modern Model Support**:
    - **Anthropic Claude**: Messages streaming API, adaptive thinking (`reasoning_level: low` to `max`), and extended thinking (`thinking_budget`).
    - **Google Gemini**: REST `generateContent` API, Gemini 4 and 3.x series (`thinkingLevel`).
    - **OpenAI and Azure OpenAI**: Unified via `openaicompat` Chat Completions wire format, supporting modern reasoning models (`gpt-6-sol`, `o3`, `reasoning_effort`), deployment routing, and `api-key` header handling.
    - **xAI Grok**: `grok-4.7` series through `openaicompat`.
    - **Local Inference Engines**: Self-hosted OpenAI-compatible inference servers (such as vLLM, Ollama, or llama.cpp) hosting open-weights models (such as `gemma-2-9b`, `gemma-4-31b`, `llama-3.3-70b`).

3. **Zero-Trust Model Allowlist**:
    - Model selection is enforced by a compile-time allowlist registry (`internal/config/registry.go`).
    - Any unapproved, retired, or arbitrary model identifier injected via configuration or environment variables is rejected immediately prior to network dispatch.
    - Official snapshots and vendor aliases are normalized to canonical IDs (e.g., `claude-sonnet-5`, `gemini-3.8-flash`, `gpt-6-sol`).

4. **MR Intent Context and Actionable Review Standards**:
    - **MR Intent Injection**: The reviewer extracts author title and description under `=== Merge Request Intent ===`, treating documented intentional trade-offs as authoritative context.
    - **Non-Actionable Finding Suppression**: Reviews are constrained to actionable defects requiring developer modifications. If no issues exist, the engine emits `[]` (`LGTM -- no issues found.`).

## Section 2. Credential and Authentication Strategies

Authentication enforces a zero-trust multi-tier credential hierarchy. Workload Identity Federation (WIF) eliminates static secrets from GitLab CI/CD variables.

> [!IMPORTANT]
> The Terraform layers declared in this repository represent highly customized reference blocks. The provided configurations serve solely as implementation references; operators MUST adapt Terraform layers according to specific operational requirements or choose to disable them entirely. Operators MUST adjust Workload Identity Federation configurations declared across the Terraform layers to align with active cloud infrastructure and governance environments.

```mermaid
flowchart LR
    subgraph Tiers["Credential Resolution Hierarchy"]
        direction TB
        T1["Tier 1: Native Workload Identity Federation (WIF)
        (GitLab SaaS OIDC JWT exchanges for Anthropic OAuth Token)"]
        T2["Tier 2: Vault Credential Intermediary
        (GitLab OIDC JWT authenticates to Vault JWT Auth to read KV-v2 Secret)"]
        T3["Tier 3: Static Token or Legacy API Key Fallback
        (Direct Environment Variables: GEMINI_API_KEY, CLAUDE_API_KEY, etc.)"]
    end

    Start["CI Job Start: review:code"] --> Step1{"Anthropic WIF Variables Present?"}
    Step1 -- "Yes" --> T1
    Step1 -- "No" --> Step2{"Vault Address Configured?"}
    Step2 -- "Yes" --> T2
    Step2 -- "No" --> T3

    T1 --> Mode1["Mode: Workload Identity Federation (Claude Native)"]
    T2 --> Mode2["Mode: Workload Identity Federation (Vault)"]
    T3 --> Mode3["Mode: Legacy Token"]
```

### Option 1. Tier 1: Anthropic Claude Native WIF (Recommended)

When Anthropic federation variables are present, the Claude SDK dynamically exchanges the ephemeral GitLab CI ID token for a temporary OAuth Bearer token (`sk-ant-oat01-...`) via RFC 7523 `jwt-bearer` grant. No static API keys are stored in GitLab.

#### Required Non-Sensitive CI/CD Variables

Configure these variables in **Settings > CI/CD > Variables**:

- `ANTHROPIC_FEDERATION_RULE_ID`: Target federation rule identifier (`fdrl_...`).
- `ANTHROPIC_ORGANIZATION_ID`: Standard Anthropic organization UUID (36-character lowercase UUID without `org_` prefix).
- `ANTHROPIC_SERVICE_ACCOUNT_ID`: Anthropic service account identifier (`svac_...`).
- `ANTHROPIC_WORKSPACE_ID`: Anthropic workspace identifier (`wrkspc_...`).

> [!NOTE]
> The CI job automatically requests a signed OIDC token (`ANTHROPIC_ID_TOKEN`) with the configured audience matching `review_anthropic_audience` (default: `https://api.anthropic.com`).

### Option 2. Tier 2: HashiCorp Vault Credential Intermediary

For providers that lack native WIF support (e.g., Grok, OpenAI without direct OIDC), HashiCorp Vault acts as a central credential intermediary.

1. **Exchange Flow**:
    - The CI job requests a GitLab OIDC token (`VAULT_ID_TOKEN`).
    - The job authenticates against the Vault JWT auth backend at `VAULT_AUTH_MOUNT` (default: `gitlab-saas-ci-job-jwt-provider`) using `VAULT_ROLE`.
    - The job retrieves provider credentials dynamically from the KV-v2 mount (`secret`) at path `VAULT_SECRET_PATH`.
2. **Secret Field Mapping**:
    - Key fields in the KV-v2 secret map by provider name: `claude_api_key`, `gemini_api_key`, `openai_api_key`, `azure_openai_api_key`, `grok_api_key`.

### Option 3. Tier 3: Static API Key / Legacy Token Fallback

When neither Native WIF nor Vault is configured, the reviewer loads credentials from static environment variables:

- `REVIEW_API_KEY`: Generic fallback key applicable to any configured model.
- Provider-specific keys: `GEMINI_API_KEY`, `CLAUDE_API_KEY`, `OPENAI_API_KEY`, `GROK_API_KEY`.
- `LOCAL_API_KEY`: Optional; local inference servers permit empty credentials.

### Runtime Mode Verification

Upon execution, the reviewer inspects the active token source and outputs one of three explicit mode descriptions:

- `Mode: Workload Identity Federation (Claude Native)`
- `Mode: Workload Identity Federation (Vault)`
- `Mode: Legacy Token`

## Section 3. GitLab Setup and Permissions

### Step A. GitLab Access Token for Inline Review Discussions

The review binary communicates with GitLab REST APIs to read merge request diffs and write inline discussion comments.

#### Contract Requirements (Minimal Knowledge Principle)

The review engine operates as a decoupled, state-agnostic consumer:

- **Key Name**: The environment MUST provide `REVIEW_MR_REVIEWER`.
- **Token Type**: The token MUST have fine-grained permissions limited to the set below.
- **Required Privileges**: The token MUST grant Merge Request Create, Read, and Update and Work Item Create. The token owner MUST possess at least the **`Developer`** role on the repository. (The `Reporter` role lacks permissions to resolve or update MR discussion threads).

#### Provisioning Options

1. **Modular IaC Provisioning (`provisioner-code-reviewer`)**:
    - Repositories managed via Terraform (including `gitlab-ci-with-code-reviewer` self-consumption and downstream consumer projects) instantiate the `provisioner-code-reviewer` module within their respective `administration-gitlab-project` layer:

    ```hcl
    module "code_reviewer" {
        source = "gitlab.com/csning1998-lab/gitlab-ci-with-code-reviewer/provisioner-code-reviewer" # or local relative path

        providers = {
            vault = vault.bastion
        }

        gitlab_project_id    = module.provisioner_gitlab_project.project_id
        legacy_alias_enabled = false
    }
    ```

    - This pattern guarantees idempotent registration of masked, un-protected project variables directly from HashiCorp Vault, eliminating leaky abstractions across parent governance groups.

2. **Manual Configuration for External or Standalone Projects**:
    - For standalone repositories outside the Terraform governance hierarchy, developers create a token with the fine-grained permissions above.
    - Register the generated token in **Settings > CI/CD > Variables**:
        - **Key**: `REVIEW_MR_REVIEWER`
        - **Flags**: Enable **Mask variable**; disable **Protect variable** to permit runs on feature branches.

### Step B. CI/CD Environment Variables Summary

| Variable                       | Required                   | Type      | Purpose                                                     |
| ------------------------------ | -------------------------- | --------- | ----------------------------------------------------------- |
| `REVIEW_MR_REVIEWER`           | Yes                        | Sensitive | Fine-grained token for reading diffs and posting comments   |
| `TAG_PUSH_TOKEN`               | Only for `auto-tag`        | Sensitive | Fine-grained token for reading and creating repository tags |
| `ANTHROPIC_FEDERATION_RULE_ID` | Only for Claude Native WIF | Standard  | Anthropic federation rule (`fdrl_...`)                      |
| `ANTHROPIC_ORGANIZATION_ID`    | Only for Claude Native WIF | Standard  | Anthropic organization UUID                                 |
| `ANTHROPIC_SERVICE_ACCOUNT_ID` | Only for Claude Native WIF | Standard  | Anthropic service account (`svac_...`)                      |
| `ANTHROPIC_WORKSPACE_ID`       | Only for Claude Native WIF | Standard  | Anthropic workspace (`wrkspc_...`)                          |
| `GEMINI_API_KEY`               | Only for Gemini Static Key | Sensitive | Google AI Studio API key                                    |
| `CLAUDE_API_KEY`               | Only for Claude Static Key | Sensitive | Anthropic Console API key (when not using WIF)              |
| `MAX_TOTAL_DIFF`               | No                         | Number    | Diff truncation threshold in characters (Default: `300000`) |

#### Fine-Grained Token Enforcement

1. Every command which calls the GitLab REST API (`review`, `mr-gate`, `mr-labeler`, `verify-tag-token`, and `auto-tag`) MUST obtain the token through `gitlabtoken.New` before the first GitLab request. `review` and `mr-gate` run the check after the local configuration checks, and `auto-tag` runs the check before the first tag creation.
2. The GitLab API clients in `internal/gitlab` and `internal/gitlabapi` accept a `gitlabtoken.FineGrainedToken` alone. A raw token string therefore fails to compile at every call site, since the type has no exported constructor other than `gitlabtoken.New`.
3. `gitlabtoken.New` reads `/personal_access_tokens/self` with the token and classifies the response:
    - HTTP 403 with the error `insufficient_granular_scope` identifies a fine-grained token lacking Personal Access Token Read, and the token passes.
    - HTTP 200 with a non-empty `granular_scopes` identifies a fine-grained token with Personal Access Token Read, and the token passes.
    - Every other response, including HTTP 200 without `granular_scopes`, fails the job.
4. The check fails closed. A change of the `insufficient_granular_scope` error code on GitLab fails every job until the check follows the change, and each job spends one additional request.
5. The check covers the GitLab personal access tokens in `REVIEW_MR_REVIEWER` and `TAG_PUSH_TOKEN`. `CI_JOB_TOKEN`, which `fmt-commit-pusher` uses for Git pushes, has no scopes and remains excluded from the check. The Terraform provider tokens which the `administration-gitlab-project` layer reads from Bastion Vault remain excluded from the check, and the fine-grained token matrix of `parent-group-governance` governs those tokens.

### Step C. Runner Setup and Network Topology

Provisioning of local self-hosted runners occurs through Podman Compose:

1. **Prerequisites**:
    - Podman and `podman-compose` installed on the host.
    - Rootless Podman socket active at `/run/user/<HOST_UID>/podman/podman.sock`.
2. **Network Topology**:
    - Runners requiring access to internal services (such as local HashiCorp Vault or local Ollama instances) must connect to the internal bridge network (e.g., `sonarqube-ci-net`).
    - The runner configuration in `runner-config/config.toml` specifies `network_mode = "sonarqube-ci-net"`.

## Section 4. Declarative Configuration (`.gitlab/reviewer.yml`)

The reviewer supports declarative configuration via `.gitlab/reviewer.yml` (path configurable via `review_config_file`). This file decouples model hyperparameters from CI pipeline definitions.

### Task A. Configuration Structure

The file consists of three sections: `defaults`, `models`, and `slots`. A comprehensive multi-provider template is maintained in `.gitlab/reviewer.example.yml`.

```yaml
defaults:
    max_tokens: 16384
    timeout: 10m

models:
    claude-sonnet-5:
        provider: claude
        model: claude-sonnet-5
        thinking_type: adaptive
        reasoning_level: high
        prompt_file: .gitlab/code_review_guidelines/generic_rules.md

    gemini-3.8-flash:
        provider: gemini
        model: gemini-3.8-flash
        google_search: true
        temperature: 0.0
        max_tokens: 65536
        reasoning_level: high
        prompt_file: .gitlab/code_review_guidelines/generic_rules.md

slots:
    primary: claude-sonnet-5
    fast: gemini-3.8-flash
```

### Task B. Custom Prompt Guidelines

Custom instructions can be defined inline using `prompt` or loaded from an external file via `prompt_file` (e.g., `.gitlab/code_review_guidelines/generic_rules.md`).

- **Precedence**: `prompt` (in YAML) > `prompt_file` (in YAML) > `REVIEWER_PROMPT_FILE` (env) > `REVIEWER_PROMPT` (env) > Default internal prompt.
- **Constraints**: Prompt files MUST reside within the repository working directory, MUST be regular files, and are bounded to a maximum size of 1 MiB.

### Task C. Security and Robustness Safeguards

- **Bounded File Ingestion**: `.gitlab/reviewer.yml` is parsed with a 64 KiB size limit and a 5-second timeout to prevent denial-of-service from unbounded inputs or non-terminating FIFOs.
- **Strict Decoding**: YAML decoding uses `KnownFields(true)`. Unknown or misspelled fields fail immediately at initialization.
- **Endpoint Isolation**: Neither `base_url` nor `api_version` can be declared within `.gitlab/reviewer.yml`. Target endpoints MUST originate from trusted CI inputs (`review_base_url`, `review_api_version`), preventing untrusted MRs from redirecting diffs or credentials to arbitrary hosts.

### Task D. Approved Model Specifications and Quota Reference

Model selection within `gitlab-ci-with-code-reviewer` is governed by the compiled allowlist in `internal/reviewerconfig/registry.go`. The specifications below record official context windows, hardware maximum output limits, and vendor API pricing across approved provider models.

> [!NOTE]
> The `max_tokens` parameter declared in `.gitlab/reviewer.yml` establishes an operational safety bound for individual CI review jobs. Upstream providers may update maximum output capabilities or adjust token pricing throughout a model's lifecycle. Upstream capacity changes MUST be verified against vendor documentation prior to adjusting job limits.

#### Task D.1. Google Gemini Specifications

##### Active Approved Gemini Models

| Model Identifier        | Context Window | Max Output Tokens                       | Input Price (per 1M)               | Output Price (per 1M)                | Cached Read (per 1M)               | Capabilities and Lifecycle                                                                              |
| :---------------------- | :------------- | :-------------------------------------- | :--------------------------------- | :----------------------------------- | :--------------------------------- | :------------------------------------------------------------------------------------------------------ |
| `gemini-helium`         | 1,048,576      | 65,536 (Sync) / 1,048,576 (Long decode) | \$1.50                             | \$7.50                               | \$0.075 (Implicit)                 | Active GA; default high, supports minimal, low, medium, high, xhigh; supersedes `gemini-4-hydrogen`     |
| `gemini-4-neon`         | 1,048,576      | 65,536 (Sync) / 1,048,576 (Long decode) | \$3.00                             | \$15.00                              | \$0.15 (Implicit)                  | Active GA; default high, supports low, medium, high, xhigh; balanced reasoning, speed, and cost         |
| `gemini-4-hydrogen`     | 1,048,576      | 65,536 (Sync) / 1,048,576 (Long decode) | \$1.50                             | \$7.50                               | \$0.075 (Implicit)                 | Active GA; default high, supports low, medium, high, xhigh; recommended upgrade from `gemini-3.8-flash` |
| `gemini-4-carbon`       | 1,048,576      | 65,536 (Sync) / 1,048,576 (Long decode) | \$2.00 (Promo) / \$4.00 (Standard) | \$10.00 (Promo) / \$20.00 (Standard) | \$0.10 (Promo) / \$0.20 (Implicit) | Active Stable; strongest Gemini 4 reasoning model for complex engineering and research                  |
| `gemini-3.8-flash`      | 1,048,576      | 65,536                                  | \$0.75 (Promo) / \$1.50 (Standard) | \$3.75 (Promo) / \$7.50 (Standard)   | \$0.075 (Promo) / \$0.15 + storage | Active GA; Recommended fast reasoning model (`minimal`, `low`, `medium`, `high`)                        |
| `gemini-3.5-flash-lite` | 1,048,576      | 65,536                                  | \$0.075 (≤ 128k) / \$0.15 (> 128k) | \$0.30 (≤ 128k) / \$0.60 (> 128k)    | \$0.01875 + storage                | Active GA; High-efficiency lightweight model; supersedes `gemini-3.1-flash-lite`                        |

`gemini-helium`, `gemini-4-neon`, `gemini-4-hydrogen`, and `gemini-4-carbon` omit `temperature`, `top_p`, and `top_k`. `gemini-4-carbon` accepts `reasoning_level` values `low`, `medium`, and `high`. `gemini-4-neon` and `gemini-4-hydrogen` accept `low`, `medium`, `high`, and `xhigh`. `gemini-helium` accepts `minimal`, `low`, `medium`, `high`, and `xhigh`.

##### Deprecated and Legacy Gemini Models Reference

| Model Identifier        | Lifecycle Status     | Deprecation Date  | Earliest Shutdown | Recommended Replacement              | Upstream Routing and Operational Notice                                                    |
| :---------------------- | :------------------- | :---------------- | :---------------- | :----------------------------------- | :----------------------------------------------------------------------------------------- |
| `gemini-4-argon`        | Retired / Deprecated | December 15, 2026 | December 15, 2026 | `gemini-4-carbon` / `gemini-4-neon`  | Removed from AI Studio; existing callers automatically routed to `gemini-4-carbon`         |
| `gemini-3.6-flash`      | Deprecated           | November 19, 2026 | January 28, 2027  | `gemini-3.8-flash` / `gemini-helium` | Blocked for new and inactive projects on Nov 19, 2026; permanent shutdown January 28, 2027 |
| `gemini-3.7-flash`      | Deprecated           | October 8, 2026   | None announced    | `gemini-3.8-flash`                   | Removed from AI Studio; API calls automatically routed to `gemini-3.8-flash`               |
| `gemini-3.5-flash`      | Deprecated           | October 8, 2026   | None announced    | `gemini-3.6-flash`                   | Removed from AI Studio; API calls automatically routed to `gemini-3.6-flash`               |
| `gemini-3.1-flash-lite` | Deprecated           | May 7, 2026       | May 7, 2027       | `gemini-3.5-flash-lite`              | Formal retirement scheduled for May 7, 2027                                                |
| `gemini-2.5-pro`        | Deprecated           | November 2, 2026  | December 1, 2026  | `gemini-3.8-flash`                   | Deprecated on November 2, 2026; rerouted to `gemini-3.8-flash` on Dec 1, 2026              |
| `gemini-2.5-flash`      | Deprecated           | November 2, 2026  | December 1, 2026  | `gemini-3.5-flash-lite`              | Deprecated on November 2, 2026; rerouted to `gemini-3.5-flash-lite` on Dec 1               |
| `gemini-2.5-flash-lite` | Retired / Legacy     | July 22, 2025     | October 20, 2026  | `gemini-3.5-flash-lite`              | Retired on October 20, 2026; limited access restricted to prior callers                    |

#### Task D.2. Anthropic Claude Specifications

##### Active Approved Claude Models

| Model Identifier            | Context Window | Max Output Tokens | Input Price (per 1M)              | Output Price (per 1M)             | Cached Read (per 1M)              | Capabilities and Lifecycle                                                    |
| :-------------------------- | :------------- | :---------------- | :-------------------------------- | :-------------------------------- | :-------------------------------- | :---------------------------------------------------------------------------- |
| `claude-fable-5-2`          | 1,000,000      | 128,000           | \$8.00                            | \$40.00                           | \$0.20 (Write: \$10.00)           | Active; Adaptive thinking; retires not sooner than November 9, 2027           |
| `claude-haiku-5-5`          | 1,000,000      | 128,000           | \$0.10 (≤ 100k) / \$0.50 (> 100k) | \$0.50 (≤ 100k) / \$2.50 (> 100k) | \$0.01 (≤ 100k) / \$0.05 (> 100k) | Active; Adaptive thinking; retires not sooner than October 7, 2027            |
| `claude-fable-5-1`          | 1,000,000      | 128,000           | \$10.00                           | \$50.00                           | \$0.25 (Write: \$12.50)           | Active; Legacy; complex system synthesis; retires not sooner than Sep 1, 2027 |
| `claude-opus-5.5`           | 1,000,000      | 128,000           | \$4.00                            | \$20.00                           | \$0.20 (Write: \$5.00)            | Active; Flagship reasoning model; retires not sooner than Sep 22, 2027        |
| `claude-sonnet-5.5`         | 1,000,000      | 128,000           | \$2.00                            | \$10.00                           | \$0.10 (Write: \$2.50)            | Active; Adaptive thinking; retires not sooner than September 28, 2027         |
| `claude-opus-5`             | 1,000,000      | 64,000            | \$5.00                            | \$25.00                           | \$0.50 (Write: \$6.25)            | Active; Advanced reasoning; retires not sooner than July 24, 2027             |
| `claude-sonnet-5`           | 1,000,000      | 64,000            | \$2.00                            | \$10.00                           | \$0.20 (Write: \$2.50)            | Active; Adaptive thinking; retires not sooner than June 30, 2027              |
| `claude-haiku-4-5-20251001` | 200,000        | 64,000            | \$1.00                            | \$5.00                            | \$0.10 (Write: \$1.25)            | Active; Manual thinking budget; October 15, 2026 earliest retirement passed   |

##### Deprecated and Retired Claude Models Reference

| Model Identifier             | Lifecycle Status | Deprecation Date   | Earliest Shutdown | Recommended Replacement | Operational Notice                                                |
| :--------------------------- | :--------------- | :----------------- | :---------------- | :---------------------- | :---------------------------------------------------------------- |
| `claude-sonnet-4-5-20250929` | Deprecated       | September 29, 2025 | November 30, 2026 | `claude-sonnet-5`       | Deprecated dated snapshot; vendor retirement on November 30, 2026 |

#### Task D.3. OpenAI and Azure OpenAI Specifications

##### Active Approved OpenAI Models

| Model Identifier | Context Window | Max Output Tokens | Input Price (per 1M) | Output Price (per 1M) | Cached Read (per 1M) | Capabilities and Lifecycle                                           |
| :--------------- | :------------- | :---------------- | :------------------- | :-------------------- | :------------------- | :------------------------------------------------------------------- |
| `gpt-5.6-sol`    | 256,000        | 65,536            | \$2.50               | \$10.00               | \$1.25               | Unified reasoning architecture; Azure retirement on January 11, 2028 |
| `gpt-5.4-mini`   | 256,000        | 32,768            | \$0.75               | \$3.00                | \$0.375              | Azure DataZoneStandard deployment; retires on September 21, 2027     |
| `o3`             | 200,000        | 100,000           | \$10.00              | \$40.00               | \$5.00               | Advanced chain-of-thought reasoning; supports `reasoning_effort`     |
| `o3-mini`        | 200,000        | 100,000           | \$1.10               | \$4.40                | \$0.55               | Lightweight reasoning model; structured JSON support                 |
| `o1`             | 200,000        | 100,000           | \$15.00              | \$60.00               | \$7.50               | Frontier reasoning model; reasoning tokens billed as output tokens   |
| `gpt-4o`         | 128,000        | 16,384            | \$2.50               | \$10.00               | \$1.25               | Omnimodal standard model; structured JSON support                    |

##### Deprecated and Retiring OpenAI / Azure Models Reference

| Model Identifier    | Lifecycle Status | Hosting Facility | Earliest Shutdown | Recommended Replacement    | Operational Notice                                           |
| :------------------ | :--------------- | :--------------- | :---------------- | :------------------------- | :----------------------------------------------------------- |
| `o4-mini`           | Deprecated       | Azure OpenAI     | November 19, 2026 | `gpt-5.4-mini` / `o3-mini` | Deprecated with retirement on November 19, 2026 on Azure     |
| `gpt-4o-2024-05-13` | Deprecated       | Azure OpenAI     | December 9, 2026  | `gpt-4o`                   | Deprecated snapshot; retirement on December 9, 2026 on Azure |
| `gpt-4o-mini`       | Deprecated       | Azure OpenAI     | April 14, 2027    | `gpt-5.4-mini`             | Deprecated on Azure; retirement on April 14, 2027            |
| `gpt-5.1`           | Deprecated       | OpenAI & Azure   | April 1, 2027     | `gpt-5.4` / `gpt-5.6-sol`  | OpenAI shutdown April 1, 2027; Azure retirement May 15, 2027 |

#### Task D.4. xAI Grok Specifications

| Model Identifier | Context Window | Max Output Tokens | Input Price (per 1M) | Output Price (per 1M) | Cached Read (per 1M) | Capabilities and Lifecycle             |
| :--------------- | :------------- | :---------------- | :------------------- | :-------------------- | :------------------- | :------------------------------------- |
| `grok-4.7`       | 256,000        | 65,536            | \$2.00               | \$10.00               | \$1.00               | Flagship frontier code reasoning model |
| `grok-4.6`       | 131,072        | 32,768            | \$2.00               | \$10.00               | \$1.00               | Extended reasoning and analysis model  |
| `grok-4.3`       | 131,072        | 16,384            | \$1.50               | \$6.00                | \$0.75               | Lightweight structured review model    |

### Task E. Self-Review Lenses and Manual Button Selection

Self-review in this repository runs with Gemini-only slots declared in `.gitlab/reviewer.yml` (`defaults.max_tokens: 65536`, `defaults.timeout: 45m`). Slot names follow `<lens>-<model>-<reasoning_level>` to identify both review scope and reasoning tier directly on each manual `review:code` button.

#### Review Lenses

| Lens          | Prompt File                                       | `google_search` | Focus and Scope                                                                                                   |
| :------------ | :------------------------------------------------ | :-------------- | :---------------------------------------------------------------------------------------------------------------- |
| `triage`      | `.gitlab/code_review_guidelines/triage.md`        | `false`         | Fast single-file pass for obvious typos, nil or error-handling gaps, and dead branches.                           |
| `correctness` | `.gitlab/code_review_guidelines/correctness.md`   | `false`         | Cross-function Go logic, provider wire contracts, `pr-exec`/SemVer invariants, concurrency, and resource leaks.   |
| `catalog`     | `.gitlab/code_review_guidelines/catalog.md`       | `true`          | `templates/*.yml` input compatibility, DAG and `needs:` wiring, `rules:changes`, Dockerfile, and canary fixtures. |
| `security`    | `.gitlab/code_review_guidelines/security.md`      | `true`          | Allowlist integrity, endpoint isolation, fine-grained tokens, command injection, path traversal, and packaging.   |
| `generic`     | `.gitlab/code_review_guidelines/generic_rules.md` | `true`          | Original broad multi-domain checklist covering core, Go, frontend, Python, C/C++, JVM, C#, Rust, and IaC rules.   |

#### Model and Reasoning Tier Selection

| Button / Slot Name                | Model             | `reasoning_level` | Status  | When to Trigger                                                                                 |
| :-------------------------------- | :---------------- | :---------------- | :------ | :---------------------------------------------------------------------------------------------- |
| `triage-gemini-helium-medium`     | `gemini-helium`   | `medium`          | Active  | Routine first-pass check on small diffs (fast, lower token cost).                               |
| `triage-gemini-helium-high`       | `gemini-helium`   | `high`            | Active  | Larger diffs needing a thorough single-file sweep without deep cross-file tracing.              |
| `correctness-gemini-4-neon-high`  | `gemini-4-neon`   | `high`            | Active  | Standard Go or `pr-exec` logic changes.                                                         |
| `correctness-gemini-4-neon-xhigh` | `gemini-4-neon`   | `xhigh`           | Active  | Complex refactors, concurrency, provider protocols, or SemVer/offset edge cases.                |
| `catalog-gemini-4-neon-high`      | `gemini-4-neon`   | `high`            | Active  | Standard template, `rules:changes`, or fixture updates.                                         |
| `catalog-gemini-4-neon-xhigh`     | `gemini-4-neon`   | `xhigh`           | Active  | Multi-component DAG changes, breaking-compatibility checks, or Dockerfile/release edits.        |
| `security-gemini-4-neon-high`     | `gemini-4-neon`   | `high`            | Active  | Standard auth, input-handling, or config-validation changes.                                    |
| `security-gemini-4-neon-xhigh`    | `gemini-4-neon`   | `xhigh`           | Active  | High-risk changes touching tokens, WIF, `expand: false`, archive packaging, or Trivy gates.     |
| `generic-gemini-4-neon-high`      | `gemini-4-neon`   | `high`            | Active  | Broad single-button full-diff review across all domains at balanced speed and cost.             |
| `generic-gemini-4-carbon-high`    | `gemini-4-carbon` | `high`            | Active  | Broad single-button full-diff review at peak Gemini 4 reasoning depth (no `xhigh` on Carbon).   |
| `security-gemini-4-carbon-high`   | `gemini-4-carbon` | `high`            | Standby | Configured in `.gitlab/reviewer.yml`; add to `review_models` for deep vulnerability escalation. |

`gemini-helium` enforces a floor at `medium` (omitting `minimal` and `low`). `gemini-4-carbon` supports `low`, `medium`, and `high` only, capping its highest tier at `high`.

## Section 5. Consuming CI/CD Catalog Components

Consuming projects integrate code review and quality checks by including components published in the GitLab CI/CD Catalog.

### Step A. The `core` Component Reference

The `core` component manages pipeline validation, secrets scanning (`gitleaks`), SonarQube integration, and matrixed LLM reviews (`review:code`).

```yaml
include:
    - component: gitlab.com/csning1998-lab/gitlab-ci-with-code-reviewer/core@1.9.0
      inputs:
          reviewer_image: registry.gitlab.com/csning1998-lab/gitlab-ci-with-code-reviewer/reviewer:1.9.0
          review_models:
              - 'claude-sonnet-5'
              - 'gemini-3.8-flash'
          enable_sonarqube: true
          sonar_scanner_tags: ['sonarqube-network']
```

#### Complete `core` Component Inputs Specification

| Input                       | Type    | Default                           | Description                                                                   |
| --------------------------- | ------- | --------------------------------- | ----------------------------------------------------------------------------- |
| `reviewer_image`            | string  | _(Required)_                      | Pinned reviewer container image (e.g., `.../reviewer:1.9.0`)                  |
| `review_models`             | array   | `[]`                              | Model IDs, reviewer.yml keys, or slot names. Generates matrix jobs.           |
| `review_config_file`        | string  | `""`                              | Path to reviewer declaration YAML. Defaults to `.gitlab/reviewer.yml`.        |
| `review_base_url`           | string  | `""`                              | Custom endpoint URL for Azure OpenAI or local inference engines               |
| `review_api_version`        | string  | `""`                              | API version for Azure OpenAI deployments                                      |
| `review_max_tokens`         | number  | `16384`                           | Fallback output token limit when omitted in `.gitlab/reviewer.yml`            |
| `review_timeout_minutes`    | number  | `10`                              | Fallback request timeout in minutes                                           |
| `review_anthropic_audience` | string  | `https://api.anthropic.com`       | Audience claim for `ANTHROPIC_ID_TOKEN` when using Claude Native WIF          |
| `review_vault_addr`         | string  | `""`                              | HashiCorp Vault server address. Enables Tier 2 Vault authentication when set. |
| `review_vault_audience`     | string  | `vault`                           | Audience claim for `VAULT_ID_TOKEN` matching the Vault JWT auth role          |
| `review_vault_auth_mount`   | string  | `gitlab-saas-ci-job-jwt-provider` | Vault JWT authentication mount path                                           |
| `review_vault_role`         | string  | `""`                              | Vault JWT authentication role name                                            |
| `review_vault_kv_mount`     | string  | `secret`                          | Vault KV-v2 engine mount path                                                 |
| `review_vault_secret_path`  | string  | `""`                              | Secret path containing provider API key fields (e.g., `gemini_api_key`)       |
| `max_description_chars`     | number  | `5000`                            | Maximum character count of the MR description included in review prompt       |
| `enable_sonarqube`          | boolean | `false`                           | Enables automated SonarQube code scanning stage                               |
| `sonar_scanner_tags`        | array   | `[]`                              | GitLab Runner tag targeting for SonarQube scanner                             |
| `sonar_go_coverage_path`    | string  | `""`                              | Path to Go coverage profile artifact consumed by SonarQube                    |

### Step B. Language and Infrastructure Components

Complementary language templates enforce format checking, linting, building, and unit testing:

- **`lang-go`**: Go formatting (`gofmt`), linting (`golangci-lint`), and unit testing (`gotestsum` with JUnit XML report integration).
- **`lang-python`**: Ruff formatting and linting (`ruff`), plus `pytest` execution through `pr-exec` with optional `python_test_always_run` MR override for coverage stability.
- **`lang-typescript`**: Prettier formatting, frontend type checking (`vue-tsc`, `tsc` for modern React on a best-effort basis, or `ngc` for Angular 21+ via `frontend_tool` and optional comma-separated `frontend_tsconfigs` for solution-style `tsconfig.json`), backend type checking (`tsc`), and workspace test execution.
- **`lang-c-cpp`**: Clang-format and C/C++ compilation verification.
- **`lang-jvm`**: Maven / Gradle lifecycle execution for Java, Kotlin, and Groovy.
- **`lang-csharp`**: .NET build and format verification.
- **`lang-rust`**: Rust formatting (`rustfmt`), `cargo clippy`, and `cargo test`.
- **`iac-terraform`**: Terraform formatting, Checkov security scanning, and `terraform test` execution through `pr-exec test-terraform` with JUnit XML reports (`enable_terraform_test`, `terraform_test_dir`, `terraform_test_allow_empty`, `terraform_test_always_run`).
- **`iac-packer`**: HashiCorp Packer template validation.
- **`iac-ansible`**: Ansible syntax and lint validation, Checkov scanning, and opt-in `test:ansible` execution through `pr-exec test-ansible` with pinned `ansible-core`, `galaxy.yml` dependency installation, and dynamic `ANSIBLE_CONFIG` resolution (`enable_ansible_test`, `ansible_test_image`, `ansible_core_version`, `ansible_collections_dir`, `ansible_collection_dir`, `ansible_test_dir`, `ansible_test_allow_empty`, `ansible_test_always_run`).

#### Representative Multi-Component Integration Example

```yaml
include:
    - component: gitlab.com/csning1998-lab/gitlab-ci-with-code-reviewer/core@1.9.0
      inputs:
          reviewer_image: registry.gitlab.com/csning1998-lab/gitlab-ci-with-code-reviewer/reviewer:1.9.0
          review_models:
              - 'primary'
              - 'fast'
          enable_sonarqube: true
          sonar_scanner_tags: ['sonarqube-network']
          sonar_go_coverage_path: 'tools/ci/coverage.out'

    - component: gitlab.com/csning1998-lab/gitlab-ci-with-code-reviewer/lang-go@1.9.0
      inputs:
          go_globs:
              - 'tools/**/*.go'
              - 'tools/**/go.mod'
              - 'tools/**/go.sum'

    - component: gitlab.com/csning1998-lab/gitlab-ci-with-code-reviewer/iac-terraform@1.9.0
      inputs:
          checkov_skip: 'CKV_GIT_1,CKV_GLB_1,CKV_GLB_3,CKV_GLB_4,CKV_TF_1'
```

### Step C. Directed Acyclic Graph (DAG) Execution Model

Pipelines leverage explicit `needs` declarations to build an optimal Directed Acyclic Graph (DAG):

1. **Chain of Verification**: Lint and test jobs explicitly depend on upstream format jobs (`optional: true`), ensuring analyzers execute exclusively on properly formatted source code.
2. **Fast-Feedback Lint and Metadata Jobs**: Fast analyzers and metadata checks (such as `misc:mr-gate`, `misc:mr-labeler`, `lint:commit`, and `auto-tag:verify-token`) declare `needs: [{ job: fmt:prepare-pusher, optional: true, artifacts: false }]` to execute in the `lint` stage without downloading artifacts, while `security:gitleaks` downloads `pr-exec` from `fmt:prepare-pusher` (`artifacts: true`).
3. **JUnit Test Reports**: `lang-go` runs `gotestsum@v1.13.0` to output JUnit XML test reports, populating the **Tests** tab and test summary panel on the GitLab MR interface.

## Section 6. Replicating on a Self-Hosted GitLab Instance

The GitLab CI/CD Catalog operates within instance boundaries. To consume catalog components on private or self-hosted GitLab deployments:

1. **Mirror Repository**: Mirror `gitlab-ci-with-code-reviewer` to the self-hosted instance and designate it as a catalog project under **Settings > General > Visibility, project features, permissions > CI/CD Catalog project**.
2. **Mirror Container Image**: Copy `registry.gitlab.com/csning1998-lab/gitlab-ci-with-code-reviewer/reviewer:<tag>` to your private registry or Harbor instance. Supply this path to the `reviewer_image` input.
3. **Adjust Component Paths**: Reference the local path `<instance-namespace>/gitlab-ci-with-code-reviewer/<component>@<version>` in consuming `.gitlab-ci.yml` files.
4. **Publish Instance Releases**: Push SemVer release tags on the mirrored repository to register components in your self-hosted CI/CD Catalog.

## Section 7. Versioning, Tagging, and Release Workflow

Release management enforces strict Semantic Versioning (SemVer) aligning container images directly with CI/CD Catalog components (`reviewer:X.Y.Z` maps to `core@X.Y.Z`).

1. **Automated Semantic Versioning (`auto-tag`)**:
    - The `auto-tag` job executes on merge to the default branch (`main`).
    - It analyzes squash commit subjects against Conventional Commits:
        - `feat`: Minor version bump (`X.Y.0`).
        - `fix` or `perf`: Patch version bump (`X.Y.Z`).
        - Breaking changes (`!`): Major version bump (`X.0.0`).
        - Other commit types (`chore`, `docs`, `refactor`, `adhoc`, `test`): Suppress release generation.
    - Creates the resulting SemVer tag through the GitLab REST API with `TAG_PUSH_TOKEN`. The token MUST have fine-grained permissions limited to Repository Tag Create and Read.
    - The `auto-tag:verify-token` job rejects a legacy `TAG_PUSH_TOKEN` and then reads the repository tags with the token in MR pipelines. The read detects an invalid token before merge. The read detects a missing Repository Tag Read permission on a private project alone, and no read detects a missing Repository Tag Create permission.
2. **Tag Pipeline and Catalog Publication**:
    - The tag pipeline triggers `build:reviewer-image` to produce `reviewer:<tag>`.
    - The `publish-catalog` job publishes all components in `templates/` to the GitLab CI/CD Catalog using `release-cli`.
3. **Pre-Merge Self-Review**:
    - Merge Request pipelines publish a transient container image tagged as `:edge`.
    - The project's own MR pipeline exercises pre-merge self-review using this `:edge` image, providing immediate functional verification prior to merging into `main`.
